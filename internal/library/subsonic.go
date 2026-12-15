package library

import (
	"cmp"
	"context"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/eclipse"
)

// The Subsonic API reads the music the user reaches from what Polyfin
// keeps, and never asks an addon for a list: the albums, artists and songs
// of the local music folders, read from their scans, and those of the
// music addons Polyfin kept as Jellyfin apps and Subsonic apps opened
// them, read from the items table. A remote catalog cannot be listed whole,
// so its lists hold what Polyfin holds of it. Its music folders are the
// addons of the user's music libraries, audiobooks and podcasts left out.
// Each list reads a window of an index: the local folders' songs by album
// name, or by album artist and name, and the items kept by kind and name;
// the lists of every album, artist or genre read their index whole.

// Orders of the albums KeptAlbums lists, as the Subsonic API names its
// album lists: by name, by album artist then name, the latest added first,
// by year, and at random.
const (
	KeptByName   = "alphabeticalByName"
	KeptByArtist = "alphabeticalByArtist"
	KeptNewest   = "newest"
	KeptByYear   = "byYear"
	KeptRandom   = "random"
)

// MusicWindow asks for a window of a music folder's albums or songs, in
// an Order (see KeptByName and the others): its Sources are the folders,
// Genre narrows to the albums or songs of a genre, as it is written,
// FromYear and ToYear to those of the years between, from the latest when
// FromYear is the later; Start and Count are the window's.
type MusicWindow struct {
	Sources          []accounts.ID
	Order            string
	Genre            string
	FromYear, ToYear int
	Start, Count     int
}

// LocalAlbum is an album of a music folder, Source, with how long its
// songs last.
type LocalAlbum struct {
	Source   accounts.ID
	Album    eclipse.Album
	Duration time.Duration
}

// LocalTrack is a song of a music folder, Source.
type LocalTrack struct {
	Source accounts.ID
	Track  eclipse.Track
}

// LocalArtist is an album artist of a music folder, with how many albums
// they are an album artist of.
type LocalArtist struct {
	Artist eclipse.Artist
	Albums int
}

// MusicGenre is a genre, as its songs first write it, with how many songs
// and albums of the user's music folders are of it.
type MusicGenre struct {
	Name          string
	Songs, Albums int
}

// KeptArtist is an artist of the user's music, with how many of their
// albums Polyfin knows, 0 when it does not count them.
type KeptArtist struct {
	Item
	Albums int
}

// MusicSource is a music folder of the Subsonic API: a music addon of the
// user's libraries, a local music folder or a music addon.
type MusicSource struct {
	ID    accounts.ID
	Name  string
	Local bool
}

// musicSources are the music addons of the user's libraries, each once,
// in the order of their first library: of music, neither of audiobooks
// nor of podcasts.
func (v view) musicSources() []installed {
	var sources []installed
	for _, l := range v.libraries {
		if !l.addon.addon.HasMusic() || l.addon.content() == eclipse.ContentAudiobook || l.addon.content() == eclipse.ContentPodcast ||
			slices.ContainsFunc(sources, func(e installed) bool { return e.addon.ID == l.addon.addon.ID }) {
			continue
		}
		sources = append(sources, l.addon)
	}
	return sources
}

// MusicSources lists the user's music folders for the Subsonic API.
func (s *Service) MusicSources(ctx context.Context, user accounts.User) ([]MusicSource, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var sources []MusicSource
	for _, e := range v.musicSources() {
		sources = append(sources, MusicSource{ID: e.addon.ID, Name: e.addon.Name(), Local: s.localMusic(e)})
	}
	return sources, nil
}

// sourcesOf splits the user's music folders, or the one of them folder
// names when set, into local folders and addons; ErrNotFound for a folder
// the user does not reach.
func (s *Service) sourcesOf(v view, folder accounts.ID) (local, remote []installed, err error) {
	for _, e := range v.musicSources() {
		if folder != (accounts.ID{}) && e.addon.ID != folder {
			continue
		}
		if s.localMusic(e) {
			local = append(local, e)
		} else {
			remote = append(remote, e)
		}
	}
	if folder != (accounts.ID{}) && len(local)+len(remote) == 0 {
		return nil, nil, ErrNotFound
	}
	return local, remote, nil
}

func addonIDs(entries []installed) []accounts.ID {
	ids := make([]accounts.ID, len(entries))
	for i, e := range entries {
		ids[i] = e.addon.ID
	}
	return ids
}

func addonKeys(entries []installed) []string {
	keys := make([]string, len(entries))
	for i, e := range entries {
		keys[i] = e.addon.ID.String()
	}
	return keys
}

func entryOf(entries []installed, id accounts.ID) (installed, bool) {
	i := slices.IndexFunc(entries, func(e installed) bool { return e.addon.ID == id })
	if i < 0 {
		return installed{}, false
	}
	return entries[i], true
}

// keptMusic reads the music records of kind the items table keeps of the
// addons remote, ordered by order, a SQL ordering of the items i, after
// skipping start, at most count of them, those narrowed by where, a SQL
// condition with args from $4 on.
func (s *Service) keptMusic(ctx context.Context, remote []installed, kind Kind, where, order string, start, count int, args ...any) ([]record, error) {
	if len(remote) == 0 || count <= 0 {
		return nil, nil
	}
	query := `SELECT i.id, i.key, i.data FROM items i
		WHERE i.data ? 'music' AND i.kind = $1 AND split_part(i.key, '|', 2) = ANY($2)` + where + `
		ORDER BY ` + order + ` LIMIT $3 OFFSET ` + itoa(max(start, 0))
	return s.loadRows(ctx, query, append([]any{string(kind), addonKeys(remote), count}, args...)...)
}

// keptOrder is the ordering of the kept music records, i, that order
// names.
func keptOrder(order string) string {
	title := "lower(i.data->'music'->>'title')"
	switch order {
	case KeptByArtist:
		return "lower(coalesce(nullif(i.data->'music'->>'albumArtist', ''), i.data->'music'->>'artist', '')), " + title + ", i.id"
	case KeptNewest:
		return "i.updated_at DESC, i.id"
	case KeptRandom:
		return "random()"
	}
	return title + ", i.id"
}

// MusicItems describes the music items of ids the user reaches through
// their music folders, in order; those they do not reach are left out.
func (s *Service) MusicItems(ctx context.Context, user accounts.User, ids []accounts.ID) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	records, err := s.loadAll(ctx, ids)
	if err != nil {
		return nil, err
	}
	sources := v.musicSources()
	byID := make(map[accounts.ID]record, len(records))
	for _, r := range records {
		if r.Music != nil && r.Addon != nil && MusicKind(r.Kind) && r.Kind != KindAudiobook {
			if _, ok := entryOf(sources, *r.Addon); ok {
				byID[r.ID] = r
			}
		}
	}
	ordered := make([]record, 0, len(byID))
	for _, id := range ids {
		if r, ok := byID[id]; ok {
			ordered = append(ordered, r)
			delete(byID, id)
		}
	}
	items, err := s.musicItems(ctx, v, ordered, nil)
	return s.overridden(items), err
}

// KeptArtists lists the artists of the user's music folders, or of the
// one folder names, by name: the album artists of the local folders,
// with how many albums each has, and the artists kept of the addons.
func (s *Service) KeptArtists(ctx context.Context, user accounts.User, folder accounts.ID) ([]KeptArtist, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	local, remote, err := s.sourcesOf(v, folder)
	if err != nil {
		return nil, err
	}
	var records []record
	albums := map[accounts.ID]int{}
	for _, e := range local {
		artists, err := s.local.MusicArtistIndex(ctx, e.addon.ID)
		if err != nil {
			return nil, err
		}
		for _, a := range artists {
			// Named as their albums and songs name them, as the folder's
			// library lists them.
			entry := musicEntry{Type: eclipse.TypeArtist, Title: a.Artist.Name, Resolved: a.Artist.ID, Artwork: a.Artist.ArtworkURL, Content: e.content()}
			r := musicRecord(e, entry, nil)
			records = append(records, r)
			albums[r.ID] += a.Albums
		}
	}
	kept, err := s.keptMusic(ctx, remote, KindArtist, "", keptOrder(KeptByName), 0, maxKeptIndex)
	if err != nil {
		return nil, err
	}
	records = append(records, kept...)
	items, err := s.musicItems(ctx, v, records, nil)
	if err != nil {
		return nil, err
	}
	items = s.overridden(items)
	result := make([]KeptArtist, len(items))
	for i, item := range items {
		result[i] = KeptArtist{Item: item, Albums: albums[item.ID]}
	}
	slices.SortStableFunc(result, func(a, b KeptArtist) int {
		return cmp.Or(strings.Compare(musicName(a.Name), musicName(b.Name)), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return result, nil
}

// maxKeptIndex bounds the artists, albums or genres kept of the addons a
// list reads, past which it stops: an addon's music is kept as it is
// opened, a little at a time.
const maxKeptIndex = 20_000

// MaxMergedOffset bounds where a window of a music list read from its
// start, two sides merged or a list the user's filters narrow, may begin
// (see mergeWindow): a window past it is empty.
const MaxMergedOffset = 200_000

// KeptAlbums lists a window of the albums of the user's music folders, or
// of the one q.Sources names, in q.Order: the local folders' and those
// kept of the addons, each side in its own order, merged. A random window
// draws from both, as many of each as they hold.
func (s *Service) KeptAlbums(ctx context.Context, user accounts.User, q MusicWindow) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	local, remote, err := s.sourcesOf(v, firstOf(q.Sources))
	if err != nil {
		return nil, err
	}
	var sides [2]musicSide
	if len(local) > 0 {
		sides[0] = func(start, count int) ([]Item, bool, error) {
			w := q
			w.Sources, w.Start, w.Count = addonIDs(local), start, count
			albums, err := s.local.MusicAlbumWindow(ctx, w)
			if err != nil {
				return nil, false, err
			}
			var records, named []record
			for _, a := range albums {
				e, _ := entryOf(local, a.Source)
				entry := albumEntry(a.Album, e.content())
				entry.Duration = a.Duration.Seconds()
				r := musicRecord(e, entry, nil)
				records = append(records, r)
				named = append(named, stubs(e, []record{r})...)
			}
			items, err := s.musicItems(ctx, v, records, named)
			return s.overridden(items), len(albums) >= count, err
		}
	}
	if len(remote) > 0 {
		where, args := keptFilter(q, 4)
		sides[1] = s.keptSide(ctx, v, remote, KindAlbum, where, keptOrder(q.Order), args)
	}
	return mergeWindow(q, v.restricted(), sides, albumOrder(q))
}

// KeptSongs lists a window of the songs of the user's music folders, or
// of the one q.Sources names: at random, or by album, disc and number,
// each side in its own order, merged.
func (s *Service) KeptSongs(ctx context.Context, user accounts.User, q MusicWindow) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	local, remote, err := s.sourcesOf(v, firstOf(q.Sources))
	if err != nil {
		return nil, err
	}
	var sides [2]musicSide
	if len(local) > 0 {
		sides[0] = func(start, count int) ([]Item, bool, error) {
			w := q
			w.Sources, w.Start, w.Count = addonIDs(local), start, count
			tracks, err := s.local.MusicTrackWindow(ctx, w)
			if err != nil {
				return nil, false, err
			}
			var records, named []record
			for _, t := range tracks {
				e, _ := entryOf(local, t.Source)
				r := musicRecord(e, trackEntry(t.Track, 0, e.content()), nil)
				records = append(records, r)
				named = append(named, stubs(e, []record{r})...)
			}
			items, err := s.musicItems(ctx, v, records, named)
			return s.overridden(items), len(tracks) >= count, err
		}
	}
	if len(remote) > 0 {
		where, args := keptFilter(q, 4)
		order := "random()"
		if q.Order != KeptRandom {
			order = "lower(i.data->'music'->>'album'), (i.data->'music'->>'disc')::int NULLS FIRST, (i.data->'music'->>'index')::int NULLS FIRST, i.id"
		}
		sides[1] = s.keptSide(ctx, v, remote, KindTrack, where, order, args)
	}
	return mergeWindow(q, v.restricted(), sides, func(a, b Item) int {
		return cmp.Or(strings.Compare(musicName(a.Album), musicName(b.Album)), cmp.Compare(a.ParentIndexNumber, b.ParentIndexNumber),
			cmp.Compare(a.IndexNumber, b.IndexNumber), strings.Compare(a.ID.String(), b.ID.String()))
	})
}

// musicSide lists count items of one side of a music list, the local
// folders' or those kept of the addons, from start in its own order; full
// when it read as many rows as asked, so that more may follow.
type musicSide func(start, count int) (items []Item, full bool, err error)

// keptSide is the side of the music records of kind kept of the addons
// remote, in order, narrowed by where with args.
func (s *Service) keptSide(ctx context.Context, v view, remote []installed, kind Kind, where, order string, args []any) musicSide {
	return func(start, count int) ([]Item, bool, error) {
		kept, err := s.keptMusic(ctx, remote, kind, where, order, start, count, args...)
		if err != nil {
			return nil, false, err
		}
		items, err := s.musicItems(ctx, v, kept, nil)
		return s.overridden(items), len(kept) >= count, err
	}
}

// mergeWindow lists q's window of the merge of two sides, nil when
// absent. The merge compares only the heads of the sides, so that each
// keeps its own order and a window is the same whatever was read past it.
// A side alone, for a user nothing hides from, is read at the window. Each
// side is otherwise read from its start, twice as far each time while the
// user's filters leave too few items, up to maxKeptIndex rows past the window.
func mergeWindow(q MusicWindow, restricted bool, sides [2]musicSide, order func(a, b Item) int) ([]Item, error) {
	start, end := max(q.Start, 0), max(q.Start, 0)+max(q.Count, 0)
	if end == start || sides[0] == nil && sides[1] == nil {
		return nil, nil
	}
	if !restricted && (sides[0] == nil || sides[1] == nil) {
		side := sides[0]
		if side == nil {
			side = sides[1]
		}
		items, _, err := side(start, end-start)
		return items, err
	}
	if start > MaxMergedOffset {
		return nil, nil
	}
	var lists [2][]Item
	if q.Order == KeptRandom {
		for k, side := range sides {
			if side != nil {
				items, _, err := side(0, end)
				if err != nil {
					return nil, err
				}
				lists[k] = items
			}
		}
		items := slices.Concat(lists[0], lists[1])
		rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
		return window(items, start, end), nil
	}
	limit := end + maxKeptIndex
	full := [2]bool{sides[0] != nil, sides[1] != nil}
	for ask := end; ; ask = min(ask*2, limit) {
		for k, side := range sides {
			if full[k] {
				items, more, err := side(0, ask)
				if err != nil {
					return nil, err
				}
				lists[k], full[k] = items, more
			}
		}
		merged := mergeSides(lists, full, order, end)
		if len(merged) >= end || !full[0] && !full[1] || ask >= limit {
			return window(merged, start, end), nil
		}
	}
}

// mergeSides merges the heads of two lists, at most limit items, and stops
// where a list that may hold more, full, has none left.
func mergeSides(lists [2][]Item, full [2]bool, order func(a, b Item) int, limit int) []Item {
	a, b := lists[0], lists[1]
	merged := make([]Item, 0, min(limit, len(a)+len(b)))
	for len(merged) < limit {
		switch {
		case len(a) > 0 && len(b) > 0:
			if order(a[0], b[0]) <= 0 {
				merged, a = append(merged, a[0]), a[1:]
			} else {
				merged, b = append(merged, b[0]), b[1:]
			}
		case len(a) > 0 && !full[1]:
			merged, a = append(merged, a[0]), a[1:]
		case len(b) > 0 && !full[0]:
			merged, b = append(merged, b[0]), b[1:]
		default:
			return merged
		}
	}
	return merged
}

// KeptGenres lists the genres of the user's music folders, by name, with
// how many songs and albums are of each: the local folders' and those of
// what Polyfin keeps of the addons.
func (s *Service) KeptGenres(ctx context.Context, user accounts.User) ([]MusicGenre, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	local, remote, err := s.sourcesOf(v, accounts.ID{})
	if err != nil {
		return nil, err
	}
	byName := map[string]*MusicGenre{}
	var names []string
	add := func(g MusicGenre) {
		key := musicName(g.Name)
		if key == "" || v.blocked([]string{g.Name}) {
			return
		}
		if have, ok := byName[key]; ok {
			have.Songs += g.Songs
			have.Albums += g.Albums
			return
		}
		byName[key] = &g
		names = append(names, key)
	}
	if len(local) > 0 {
		genres, err := s.local.MusicGenres(ctx, addonIDs(local))
		if err != nil {
			return nil, err
		}
		for _, g := range genres {
			add(g)
		}
	}
	if len(remote) > 0 {
		rows, err := s.db.Query(ctx, `SELECT min(g), count(*) FILTER (WHERE i.kind = 'track'), count(*) FILTER (WHERE i.kind = 'album')
			FROM items i CROSS JOIN LATERAL jsonb_array_elements_text(coalesce(i.data->'music'->'genres', '[]')) AS g
			WHERE i.data ? 'music' AND i.kind IN ('track', 'album') AND split_part(i.key, '|', 2) = ANY($1)
			GROUP BY lower(g) LIMIT $2`, addonKeys(remote), maxKeptIndex)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var g MusicGenre
			if err := rows.Scan(&g.Name, &g.Songs, &g.Albums); err != nil {
				return nil, err
			}
			add(g)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	slices.Sort(names)
	genres := make([]MusicGenre, len(names))
	for i, name := range names {
		genres[i] = *byName[name]
	}
	return genres, nil
}

// keptFilter is the SQL condition narrowing the kept music records, i,
// as q asks, with its arguments numbered from n on.
func keptFilter(q MusicWindow, n int) (string, []any) {
	var where string
	var args []any
	if q.Genre != "" {
		where += " AND i.data->'music'->'genres' @> jsonb_build_array($" + itoa(n) + "::text)"
		args = append(args, q.Genre)
		n++
	}
	if q.Order == KeptByYear || q.FromYear != 0 || q.ToYear != 0 {
		low, high := min(q.FromYear, q.ToYear), max(q.FromYear, q.ToYear)
		if high == 0 {
			high = 9999
		}
		where += " AND coalesce((i.data->'music'->>'year')::int, 0) BETWEEN $" + itoa(n) + " AND $" + itoa(n+1)
		args = append(args, low, high)
	}
	return where, args
}

// albumOrder compares albums in q's order.
func albumOrder(q MusicWindow) func(a, b Item) int {
	byName := func(a, b Item) int {
		return cmp.Or(strings.Compare(musicName(a.Name), musicName(b.Name)), strings.Compare(a.ID.String(), b.ID.String()))
	}
	switch q.Order {
	case KeptByArtist:
		return func(a, b Item) int {
			return cmp.Or(strings.Compare(albumArtistName(a), albumArtistName(b)), byName(a, b))
		}
	case KeptByYear:
		return func(a, b Item) int {
			c := cmp.Compare(a.ProductionYear, b.ProductionYear)
			if q.FromYear > q.ToYear {
				c = -c
			}
			return cmp.Or(c, byName(a, b))
		}
	case KeptNewest:
		// Kept in the order each side listed them, the local folders first.
		return func(a, b Item) int { return 0 }
	}
	return byName
}

func albumArtistName(item Item) string {
	if len(item.AlbumArtists) > 0 {
		return musicName(item.AlbumArtists[0].Name)
	}
	return ""
}

// ItemSources tells the addon of each item of ids Polyfin keeps: its music
// folder for the Subsonic API.
func (s *Service) ItemSources(ctx context.Context, ids []accounts.ID) (map[accounts.ID]accounts.ID, error) {
	records, err := s.loadAll(ctx, ids)
	if err != nil {
		return nil, err
	}
	sources := make(map[accounts.ID]accounts.ID, len(records))
	for _, r := range records {
		sources[r.ID] = deref(r.Addon)
	}
	return sources, nil
}

// KeptSince tells, of each item of ids Polyfin keeps, when it last kept
// it as it is: when it was first listed, or last changed.
func (s *Service) KeptSince(ctx context.Context, ids []accounts.ID) (map[accounts.ID]time.Time, error) {
	since := make(map[accounts.ID]time.Time, len(ids))
	if len(ids) == 0 {
		return since, nil
	}
	rows, err := s.db.Query(ctx, "SELECT id, updated_at FROM items WHERE "+itemsWithIDs, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id accounts.ID
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		since[id] = at
	}
	return since, rows.Err()
}

func firstOf(ids []accounts.ID) accounts.ID {
	if len(ids) == 0 {
		return accounts.ID{}
	}
	return ids[0]
}

func itoa(n int) string { return strconv.Itoa(n) }
