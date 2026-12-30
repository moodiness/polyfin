// Package userexport writes everything Polyfin keeps about one user as a
// single JSON object, for the user to download: their account, their own
// preferences, what they watched and chose, their lists, their devices and
// what they connected. It reads the tables the deletion of an account
// clears (see accounts.Store.DeleteUser), each by a list of the columns it
// may give: never a password, a token, a key, a secret, the address of a
// notification target, an addon's full address, nor anything about
// another user.
//
// The object is written as it is read, row by row, so that a history of
// years never sits whole in memory.
package userexport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
)

// Format is the version of the object's layout, its "format" key.
const Format = 1

// ErrNotFound reports a user that does not exist.
var ErrNotFound = errors.New("user not found")

// bufferBytes is the size of the writes to the destination: the rows are
// gathered that much at a time.
const bufferBytes = 32 << 10

// Server names the server the data comes from.
type Server struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Exporter writes users' data from the database.
type Exporter struct {
	db *pgxpool.Pool
	// openAddress opens an addon's address as the database stores it (see
	// addons.Store.OpenAddress), empty when it cannot.
	openAddress func(string) string
}

// New returns an exporter reading db; openAddress opens the addresses of
// addons as the database stores them (see addons.Store.OpenAddress).
func New(db *pgxpool.Pool, openAddress func(string) string) *Exporter {
	return &Exporter{db: db, openAddress: openAddress}
}

// Write writes the data of user to w as one JSON object, at now, from
// server. Everything is read in one snapshot of the database. It is
// ErrNotFound, with nothing written, when user does not exist. An error
// after the first bytes leaves the object unfinished.
func (e *Exporter) Write(ctx context.Context, w io.Writer, user accounts.ID, server Server, now time.Time) error {
	return pgx.BeginTxFunc(ctx, e.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		account, err := readAccount(ctx, tx, user)
		if err != nil {
			return err
		}
		out := &writer{w: bufio.NewWriterSize(w, bufferBytes)}
		out.raw(`{"format":`)
		out.value(Format)
		out.key("exportedAt")
		out.value(now.UTC())
		out.key("server")
		out.value(server)
		out.key("account")
		out.value(account)
		for _, section := range []func(context.Context, pgx.Tx, *writer, accounts.ID) error{
			preferences, watchState, hiddenTitles, playlists, collections, smartLists, playbackHistory, musicHistory,
			contentRequests, devices, trackingServices, notificationTargets, e.addons,
		} {
			if err := section(ctx, tx, out, user); err != nil {
				return err
			}
			if out.err != nil {
				return out.err
			}
		}
		out.raw("}\n")
		if out.err != nil {
			return out.err
		}
		return out.w.Flush()
	})
}

// moment is a time the database keeps, written in UTC whatever the
// server's time zone.
type moment time.Time

func (m *moment) ScanTimestamptz(v pgtype.Timestamptz) error {
	if !v.Valid {
		return errors.New("a time is missing")
	}
	*m = moment(v.Time.UTC())
	return nil
}

func (m moment) MarshalJSON() ([]byte, error) { return time.Time(m).UTC().MarshalJSON() }

// writer writes JSON to w, keeping the first error, after which it writes
// nothing.
type writer struct {
	w   *bufio.Writer
	err error
}

func (o *writer) raw(text string) {
	if o.err == nil {
		_, o.err = o.w.WriteString(text)
	}
}

func (o *writer) value(v any) {
	if o.err != nil {
		return
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		o.err = err
		return
	}
	_, o.err = o.w.Write(encoded)
}

// key starts the member name of the object, after the members before it.
func (o *writer) key(name string) {
	o.raw(",")
	o.value(name)
	o.raw(":")
}

// list writes the member name as an array of the rows of query, each the
// value scan makes of it, as they are read.
func list[T any](ctx context.Context, tx pgx.Tx, o *writer, name string, scan func(pgx.Rows) (T, error), query string, args ...any) error {
	o.key(name)
	return array(ctx, tx, o, scan, query, args...)
}

// array writes the rows of query as an array, each the value scan makes
// of it, as they are read.
func array[T any](ctx context.Context, tx pgx.Tx, o *writer, scan func(pgx.Rows) (T, error), query string, args ...any) error {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	o.raw("[")
	first := true
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return err
		}
		if !first {
			o.raw(",")
		}
		first = false
		o.value(v)
		if o.err != nil {
			return o.err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	o.raw("]")
	return o.err
}

func contentRequests(ctx context.Context, tx pgx.Tx, out *writer, user accounts.ID) error {
	type request struct {
		accounts.RequestTitle
		Check     *accounts.RequestCheck `json:"check,omitempty"`
		CheckedAt *moment                `json:"checkedAt,omitempty"`
		Status    string                 `json:"status"`
		Reply     string                 `json:"reply"`
		CreatedAt moment                 `json:"createdAt"`
		UpdatedAt moment                 `json:"updatedAt"`
	}
	return list(ctx, tx, out, "contentRequests", func(rows pgx.Rows) (request, error) {
		var item request
		err := rows.Scan(&item.Kind, &item.Title, &item.Year, &item.Details, &item.Status, &item.Reply, &item.CreatedAt, &item.UpdatedAt,
			&item.Match, &item.Check, &item.CheckedAt)
		return item, err
	}, `SELECT kind, title, year, details, status, reply, created_at, updated_at, criteria, availability, checked_at
        FROM content_requests WHERE user_id=$1 ORDER BY created_at,id`, user)
}

type account struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Created         moment  `json:"created"`
	Role            string  `json:"role"`
	Group           *string `json:"group"`
	LastActivity    *moment `json:"lastActivity"`
	LastActivityApp string  `json:"lastActivityApp"`
}

func readAccount(ctx context.Context, tx pgx.Tx, user accounts.ID) (account, error) {
	a := account{ID: user.String()}
	var administrator bool
	err := tx.QueryRow(ctx, `SELECT u.name, u.created_at, u.is_administrator, g.name, u.last_activity_at, u.last_activity_app
		FROM users u LEFT JOIN user_groups g ON g.id = u.group_id WHERE u.id = $1`, user).
		Scan(&a.Name, &a.Created, &administrator, &a.Group, &a.LastActivity, &a.LastActivityApp)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	a.Role = "member"
	if administrator {
		a.Role = "administrator"
	}
	return a, err
}

type versionChoice struct {
	Title   title  `json:"title"`
	Version string `json:"versionId"`
	Series  string `json:"seriesId,omitempty"`
	Group   string `json:"releaseGroupId,omitempty"`
}

type preferenceValues struct {
	RememberVersions        bool   `json:"rememberVersions"`
	SeriesGroups            bool   `json:"seriesGroups"`
	MetadataLanguage        string `json:"metadataLanguage"`
	WebTheme                string `json:"webTheme"`
	AudioRegion             string `json:"audioRegion"`
	InterfaceSize           string `json:"interfaceSize"`
	NextUpWithResume        bool   `json:"nextUpWithResume"`
	CombineContinueWatching bool   `json:"combineContinueWatching"`
	WatchingApps            string `json:"watchingApps"`
	OnNowFavoritesOnly      bool   `json:"onNowFavoritesOnly"`
	// AppConfiguration is the configuration Jellyfin apps saved in the
	// account: audio and subtitle languages, subtitle mode, library order.
	AppConfiguration json.RawMessage `json:"appConfiguration"`
	Reminders        *reminders      `json:"reminders"`
}

type reminders struct {
	BeforeMinutes int  `json:"beforeMinutes"`
	OnApps        bool `json:"onApps"`
}

type displayPreference struct {
	ID     string          `json:"id"`
	Client string          `json:"client"`
	Value  json.RawMessage `json:"value"`
}

type trackChoice struct {
	Title                   title  `json:"title"`
	AudioLanguage           string `json:"audioLanguage"`
	Subtitle                string `json:"subtitle"`
	SubtitleLanguage        string `json:"subtitleLanguage"`
	SubtitleForced          bool   `json:"subtitleForced"`
	SubtitleHearingImpaired bool   `json:"subtitleHearingImpaired"`
	Chosen                  moment `json:"chosen"`
}

// preferences writes the user's own choices: those kept with the account,
// those Jellyfin apps saved, the home rows turned off and the tracks
// chosen on titles.
func preferences(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	var p preferenceValues
	var before *int
	var onApps *bool
	err := tx.QueryRow(ctx, `SELECT u.metadata_language, u.web_theme, u.audio_region, u.interface_size, u.next_up_with_resume,
			u.combine_continue_watching, u.watching_apps, u.on_now_favorites_only, c.value, r.before_minutes, r.on_apps,
			v.user_id IS NOT NULL, COALESCE(v.series_groups, false)
		FROM users u LEFT JOIN user_configurations c ON c.user_id = u.id LEFT JOIN reminder_settings r ON r.user_id = u.id
		LEFT JOIN version_choice_users v ON v.user_id = u.id
		WHERE u.id = $1`, user).
		Scan(&p.MetadataLanguage, &p.WebTheme, &p.AudioRegion, &p.InterfaceSize, &p.NextUpWithResume, &p.CombineContinueWatching, &p.WatchingApps, &p.OnNowFavoritesOnly,
			&p.AppConfiguration, &before, &onApps, &p.RememberVersions, &p.SeriesGroups)
	if err != nil {
		return err
	}
	if p.AppConfiguration == nil {
		p.AppConfiguration = json.RawMessage("null")
	}
	if before != nil && onApps != nil {
		p.Reminders = &reminders{BeforeMinutes: *before, OnApps: *onApps}
	}
	// The values are written as an object, then the lists are added to it.
	encoded, err := json.Marshal(p)
	if err != nil {
		return err
	}
	o.key("preferences")
	o.raw(string(encoded[:len(encoded)-1]))
	if err := list(ctx, tx, o, "displayPreferences", func(rows pgx.Rows) (displayPreference, error) {
		var d displayPreference
		return d, rows.Scan(&d.ID, &d.Client, &d.Value)
	}, "SELECT preference_id, client, value FROM display_preferences WHERE user_id = $1 ORDER BY client, preference_id", user); err != nil {
		return err
	}
	if err := list(ctx, tx, o, "homeRowsOff", func(rows pgx.Rows) (string, error) {
		var name string
		return name, rows.Scan(&name)
	}, "SELECT r.name FROM home_rows_off o JOIN home_rows r ON r.id = o.row_id WHERE o.user_id = $1 ORDER BY r.position, r.name", user); err != nil {
		return err
	}
	if err := list(ctx, tx, o, "versionChoices", func(rows pgx.Rows) (versionChoice, error) {
		var t titleRow
		var version accounts.ID
		var series, group *accounts.ID
		err := rows.Scan(append(t.fields(), &version, &series, &group)...)
		c := versionChoice{Title: t.title(), Version: version.String()}
		if group != nil && series != nil {
			c.Series, c.Group = series.String(), group.String()
		}
		return c, err
	}, "SELECT c.item_id, "+titleColumns+", c.version_id, c.series_id, c.group_id FROM version_choices c"+titleJoin("c.item_id")+" WHERE c.user_id = $1 ORDER BY c.item_id", user); err != nil {
		return err
	}
	if err := list(ctx, tx, o, "trackChoices", func(rows pgx.Rows) (trackChoice, error) {
		var c trackChoice
		var t titleRow
		err := rows.Scan(append(t.fields(), &c.AudioLanguage, &c.Subtitle, &c.SubtitleLanguage, &c.SubtitleForced,
			&c.SubtitleHearingImpaired, &c.Chosen)...)
		c.Title = t.title()
		return c, err
	}, "SELECT c.title_id, "+titleColumns+`, c.audio_language, c.subtitle, c.subtitle_language, c.subtitle_forced,
			c.subtitle_hearing_impaired, c.chosen_at
		FROM track_choices c`+titleJoin("c.title_id")+" WHERE c.user_id = $1 ORDER BY c.chosen_at, c.title_id", user); err != nil {
		return err
	}
	o.raw("}")
	return o.err
}

type watched struct {
	Title         title    `json:"title"`
	Played        bool     `json:"played"`
	PlayCount     int      `json:"playCount"`
	LastPlayed    *moment  `json:"lastPlayed"`
	ResumeSeconds int64    `json:"resumeSeconds"`
	Favorite      bool     `json:"favorite"`
	Rating        *float64 `json:"rating"`
}

// ticksPerSecond is the number of Jellyfin ticks, of 100 ns, in a second.
const ticksPerSecond = 10_000_000

func watchState(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "watchState", func(rows pgx.Rows) (watched, error) {
		var w watched
		var t titleRow
		var ticks int64
		err := rows.Scan(append(t.fields(), &w.Played, &w.PlayCount, &w.LastPlayed, &ticks, &w.Favorite, &w.Rating)...)
		w.Title, w.ResumeSeconds = t.title(), ticks/ticksPerSecond
		return w, err
	}, "SELECT d.item_id, "+titleColumns+`, d.played, d.play_count, d.last_played_at, d.position_ticks, d.favorite, d.rating
		FROM user_data d`+titleJoin("d.item_id")+" WHERE d.user_id = $1 ORDER BY d.last_played_at DESC NULLS LAST, d.item_id", user)
}

type hidden struct {
	Title  title  `json:"title"`
	Hidden moment `json:"hidden"`
}

func hiddenTitles(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "hiddenTitles", func(rows pgx.Rows) (hidden, error) {
		var h hidden
		var t titleRow
		err := rows.Scan(append(t.fields(), &h.Hidden)...)
		h.Title = t.title()
		return h, err
	}, "SELECT h.item_id, "+titleColumns+", h.hidden_at FROM hidden_titles h"+titleJoin("h.item_id")+
		" WHERE h.user_id = $1 ORDER BY h.hidden_at, h.item_id", user)
}

// listHead is a playlist or collection, whose titles are written after
// it, in their order.
type listHead struct {
	id        accounts.ID
	Name      string `json:"name"`
	Watchlist bool   `json:"watchlist,omitempty"`
	Created   moment `json:"created"`
}

func scanTitle(rows pgx.Rows) (title, error) {
	var t titleRow
	err := rows.Scan(t.fields()...)
	return t.title(), err
}

// playlists writes the user's playlists, the Watchlist among them, each
// with its titles in their order.
func playlists(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	heads, err := heads(ctx, tx, `SELECT id, coalesce(name, 'Watchlist'), watchlist, created_at FROM playlists
		WHERE owner_id = $1 ORDER BY watchlist DESC, created_at, id`, user)
	if err != nil {
		return err
	}
	return writeLists(ctx, tx, o, "playlists", heads, "SELECT e.item_id, "+titleColumns+" FROM playlist_entries e"+
		titleJoin("e.item_id")+" WHERE e.playlist_id = $1 ORDER BY e.position")
}

// collections writes the collections the user brought from another
// server, each with its titles in their order: Polyfin keeps no maker of
// the others, which are the server's.
func collections(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	heads, err := heads(ctx, tx, `SELECT c.id, c.name, false, c.created_at FROM collections c
		WHERE c.id IN (SELECT collection_id FROM imported_collections WHERE imported_by = $1) ORDER BY c.created_at, c.id`, user)
	if err != nil {
		return err
	}
	return writeLists(ctx, tx, o, "collections", heads, "SELECT e.item_id, "+titleColumns+" FROM collection_items e"+
		titleJoin("e.item_id")+" WHERE e.collection_id = $1 ORDER BY e.ordinal")
}

// heads reads the lists query names, which are few, before their titles
// are read: a transaction reads one query at a time.
func heads(ctx context.Context, tx pgx.Tx, query string, user accounts.ID) ([]listHead, error) {
	rows, err := tx.Query(ctx, query, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (listHead, error) {
		var h listHead
		return h, row.Scan(&h.id, &h.Name, &h.Watchlist, &h.Created)
	})
}

func writeLists(ctx context.Context, tx pgx.Tx, o *writer, name string, heads []listHead, titles string) error {
	o.key(name)
	o.raw("[")
	for i, h := range heads {
		if i > 0 {
			o.raw(",")
		}
		encoded, err := json.Marshal(h)
		if err != nil {
			return err
		}
		o.raw(string(encoded[:len(encoded)-1]))
		o.key("titles")
		if err := array(ctx, tx, o, scanTitle, titles, h.id); err != nil {
			return err
		}
		o.raw("}")
	}
	o.raw("]")
	return o.err
}

type smartList struct {
	Name     string          `json:"name"`
	ShownAs  string          `json:"shownAs"`
	Catalogs json.RawMessage `json:"catalogs"`
	Rules    json.RawMessage `json:"rules"`
	Exclude  json.RawMessage `json:"exclude"`
	Sort     string          `json:"sort"`
	MaxItems *int            `json:"maxItems"`
	Created  moment          `json:"created"`
	Updated  moment          `json:"updated"`
}

func smartLists(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "smartLists", func(rows pgx.Rows) (smartList, error) {
		var l smartList
		return l, rows.Scan(&l.Name, &l.ShownAs, &l.Catalogs, &l.Rules, &l.Exclude, &l.Sort, &l.MaxItems, &l.Created, &l.Updated)
	}, `SELECT name, shown_as, catalogs, rules, exclude, sort, max_items, created_at, updated_at FROM smart_lists
		WHERE owner_id = $1 ORDER BY created_at, id`, user)
}

type playback struct {
	Started         moment `json:"started"`
	Ended           moment `json:"ended"`
	PlayedSeconds   int    `json:"playedSeconds"`
	PositionSeconds int    `json:"positionSeconds"`
	Title           title  `json:"title"`
	Channel         string `json:"channel,omitempty"`
	App             string `json:"app"`
	Device          string `json:"device"`
	Method          string `json:"method"`
	// SharedLink is a playback by a guest, through a link the user shared.
	SharedLink bool `json:"sharedLink"`
}

// playbackHistory writes the videos played, the oldest first, each named
// as it was then.
func playbackHistory(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "playbackHistory", func(rows pgx.Rows) (playback, error) {
		var p playback
		var t titleRow
		var kind, name, series string
		var season, episode *int
		err := rows.Scan(append(t.fields(), &kind, &name, &series, &season, &episode, &p.Channel, &p.App, &p.Device,
			&p.Started, &p.Ended, &p.PlayedSeconds, &p.PositionSeconds, &p.Method, &p.SharedLink)...)
		p.Title = t.title()
		// The row names the title as it was played, whatever it became.
		p.Title.Kind, p.Title.Name, p.Title.Series, p.Title.Season, p.Title.Episode = kind, name, series, nil, nil
		if kind == "episode" {
			p.Title.Season, p.Title.Episode = season, episode
		}
		return p, err
	}, "SELECT h.item_id, "+titleColumns+`, h.kind, h.name, h.series_name, h.season, h.episode, h.channel_name, h.app, h.device,
			h.started_at, h.ended_at, h.played_seconds, h.position_seconds, h.method, h.shared
		FROM playback_history h`+titleJoin("h.item_id")+" WHERE h.user_id = $1 ORDER BY h.started_at, h.id", user)
}

type listen struct {
	Started       moment   `json:"started"`
	Ended         moment   `json:"ended"`
	PlayedSeconds int      `json:"playedSeconds"`
	Song          string   `json:"song"`
	Album         string   `json:"album"`
	Artists       []string `json:"artists"`
	App           string   `json:"app"`
	Device        string   `json:"device"`
}

func musicHistory(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "musicHistory", func(rows pgx.Rows) (listen, error) {
		var l listen
		return l, rows.Scan(&l.Started, &l.Ended, &l.PlayedSeconds, &l.Song, &l.Album, &l.Artists, &l.App, &l.Device)
	}, `SELECT started_at, ended_at, played_seconds, name, album, artists, app, device FROM music_listens
		WHERE user_id = $1 ORDER BY started_at, id`, user)
}

type device struct {
	App      string `json:"app"`
	Device   string `json:"device"`
	LastSeen moment `json:"lastSeen"`
}

func devices(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "devices", func(rows pgx.Rows) (device, error) {
		var d device
		return d, rows.Scan(&d.App, &d.Device, &d.LastSeen)
	}, "SELECT client, device_name, last_activity_at FROM devices WHERE user_id = $1 ORDER BY last_activity_at DESC, id", user)
}

type trackingService struct {
	Service string  `json:"service"`
	Account *string `json:"account"`
}

func trackingServices(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "trackingServices", func(rows pgx.Rows) (trackingService, error) {
		var s trackingService
		return s, rows.Scan(&s.Service, &s.Account)
	}, "SELECT service, account FROM tracking_connections WHERE user_id = $1 ORDER BY service", user)
}

type notificationTarget struct {
	Kind   string   `json:"kind"`
	Events []string `json:"events"`
}

func notificationTargets(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "notificationTargets", func(rows pgx.Rows) (notificationTarget, error) {
		var n notificationTarget
		return n, rows.Scan(&n.Kind, &n.Events)
	}, "SELECT kind, events FROM notification_targets WHERE user_id = $1 ORDER BY created_at, id", user)
}

type addon struct {
	Name string `json:"name"`
	// Address is the scheme and host of the addon's address, empty for a
	// folder: the rest of an address may hold its configuration.
	Address string `json:"address"`
}

func (e *Exporter) addons(ctx context.Context, tx pgx.Tx, o *writer, user accounts.ID) error {
	return list(ctx, tx, o, "addons", func(rows pgx.Rows) (addon, error) {
		var a addon
		var stored string
		err := rows.Scan(&a.Name, &stored)
		a.Address = schemeAndHost(e.openAddress(stored))
		return a, err
	}, "SELECT coalesce(name, manifest->>'name', ''), manifest_url FROM addons WHERE owner_id = $1 ORDER BY position, created_at", user)
}

// schemeAndHost is the scheme and host of address, as "https://host", and
// empty for an address without both.
func schemeAndHost(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return strings.ToLower(parsed.Scheme) + "://" + parsed.Host
}

// title is a movie, a series, an episode or another item, named so that it
// means something outside this server.
type title struct {
	// ID is the item's identifier on this server.
	ID   string `json:"id"`
	Kind string `json:"kind,omitempty"`
	Name string `json:"name,omitempty"`
	// Series, Season and Episode place an episode in its series.
	Series  string `json:"series,omitempty"`
	Season  *int   `json:"season,omitempty"`
	Episode *int   `json:"episode,omitempty"`
	IDs     ids    `json:"ids"`
}

// ids are the identifiers of a title, those of its series for an episode,
// and Addon the identifier its addon gives it, the episode's own for an
// episode.
type ids struct {
	IMDb    string `json:"imdb,omitempty"`
	TMDB    string `json:"tmdb,omitempty"`
	TVDB    string `json:"tvdb,omitempty"`
	Kitsu   string `json:"kitsu,omitempty"`
	MAL     string `json:"mal,omitempty"`
	AniDB   string `json:"anidb,omitempty"`
	AniList string `json:"anilist,omitempty"`
	Addon   string `json:"addon,omitempty"`
}

// titleJoin joins the item of the column item, as i, and the series of an
// episode or season, as s, for titleColumns.
func titleJoin(item string) string {
	return " LEFT JOIN items i ON i.id = " + item + " LEFT JOIN items s ON s.key = 'series|' || (i.data->>'seriesId')"
}

// titleColumns are what titleRow reads of the items titleJoin joins, after
// the item's identifier.
const titleColumns = `i.kind,
	coalesce(i.data->'meta'->>'name', i.data->'video'->>'title', i.data->'video'->>'name', i.data->'music'->>'title'),
	coalesce(i.data->'video'->>'id', i.data->'meta'->>'id', i.data->'music'->>'id'),
	i.data->'meta'->>'id', i.data->'meta'->>'imdb_id', i.data->'meta'->>'_tmdbId', i.data->'meta'->>'_tvdbId',
	coalesce(i.data->'video'->>'season', i.data->>'season'), i.data->'video'->>'episode', i.data->>'seriesId',
	s.data->'meta'->>'name', s.data->'meta'->>'imdb_id', s.data->'meta'->>'_tmdbId', s.data->'meta'->>'_tvdbId'`

// titleRow is a row of the item's identifier and titleColumns.
type titleRow struct {
	id                                             accounts.ID
	kind, name, addonID, metaID                    *string
	imdb, tmdb, tvdb                               *string
	season, episode, seriesID                      *string
	seriesName, seriesIMDb, seriesTMDB, seriesTVDB *string
}

func (r *titleRow) fields() []any {
	return []any{&r.id, &r.kind, &r.name, &r.addonID, &r.metaID, &r.imdb, &r.tmdb, &r.tvdb, &r.season, &r.episode, &r.seriesID,
		&r.seriesName, &r.seriesIMDb, &r.seriesTMDB, &r.seriesTVDB}
}

func (r *titleRow) title() title {
	t := title{ID: r.id.String(), Kind: text(r.kind), Name: text(r.name)}
	t.IDs.Addon = text(r.addonID)
	if r.seriesID != nil {
		// An episode or a season: named by its series.
		t.Series = text(r.seriesName)
		t.Season, t.Episode = number(r.season), number(r.episode)
		t.IDs.fill(*r.seriesID, text(r.seriesIMDb), text(r.seriesTMDB), text(r.seriesTVDB))
		return t
	}
	t.IDs.fill(text(r.metaID), text(r.imdb), text(r.tmdb), text(r.tvdb))
	return t
}

// fill sets the identifiers a title's addon identifier names, as
// "tt0000001", "tmdb:1" or "kitsu:1", then those of its description
// where none was named.
func (i *ids) fill(addonID, imdb, tmdb, tvdb string) {
	if strings.HasPrefix(addonID, "tt") {
		i.IMDb = first(addonID)
	}
	for _, named := range []struct {
		prefix string
		to     *string
	}{
		{"tmdb:", &i.TMDB}, {"tvdb:", &i.TVDB}, {"kitsu:", &i.Kitsu}, {"mal:", &i.MAL}, {"anidb:", &i.AniDB}, {"anilist:", &i.AniList},
	} {
		if rest, ok := strings.CutPrefix(addonID, named.prefix); ok {
			*named.to = first(rest)
		}
	}
	for _, v := range []struct {
		value string
		to    *string
	}{{imdb, &i.IMDb}, {tmdb, &i.TMDB}, {tvdb, &i.TVDB}} {
		if *v.to == "" {
			*v.to = v.value
		}
	}
}

// first is the part of an addon identifier before its first colon.
func first(id string) string {
	before, _, _ := strings.Cut(id, ":")
	return before
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func number(s *string) *int {
	if s == nil {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(*s))
	if err != nil {
		return nil
	}
	return &n
}
