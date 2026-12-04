package jellyfin

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/library"
)

// The Xtream API for IPTV apps: a user gives an app an Xtream sign-in, an
// app link of kind accounts.AppLinkXtream, whose user name and password
// the app sends with each request, in its query or in its path, as the
// API has it. They open these routes only, and every other route refuses
// them; they never reach the log, which names a route by its pattern.
//
//	/player_api.php                    the account, then with action the
//	                                   lists and descriptions below;
//	GET /get.php                       the channels as an M3U playlist;
//	GET /xmltv.php                     their guide, as XMLTV;
//	GET /live/{user}/{password}/{n}.ts a channel's stream, as MPEG-TS;
//	GET /movie/{user}/{password}/{n}.* a movie's stream;
//	GET /series/{user}/{password}/{n}.* an episode's stream.
//
// The actions of player_api.php are get_live_categories, get_live_streams,
// get_vod_categories, get_vod_streams, get_vod_info,
// get_series_categories, get_series, get_series_info, get_short_epg and
// get_simple_data_table. The channels are those of the playlist for IPTV
// apps, grouped as there; the movies and series those of the user's
// libraries of movies and of series, each library a category (see
// library.Service.XtreamTitles). Lists are read from what Polyfin keeps,
// asking no addon nor provider, and written as they are read, a window
// of titles at a time. Describing a movie or a series (get_vod_info,
// get_series_info) does what a title's page does in Jellyfin apps: it may
// ask the title's addon or IPTV provider for its description and its
// episodes when Polyfin keeps none.
//
// Apps name everything by integers: the numbers library.Service.
// XtreamNumbers gives, the same for every user. A number names an item
// only for a user who may reach it.

const (
	// xtreamApp names the app of the streams Xtream apps play in sessions
	// and statistics.
	xtreamApp = "Xtream app"
	// xtreamContainer is the container the lists give movies and episodes:
	// their address ends with it. Polyfin sends the file as it is when the
	// app may take it, whatever the address's extension (see
	// xtreamProfile).
	xtreamContainer = "mkv"
	// xtreamShortGuide is how many programmes get_short_epg lists when the
	// app asks for no number.
	xtreamShortGuide = 4
	// xtreamFormBytes bounds the body of a POST of player_api.php: a form
	// of a few fields.
	xtreamFormBytes = 64 << 10
)

// XtreamAPI serves the routes of the Xtream API, at the server's root. An
// address no route serves answers 404, logged nowhere: its path may hold
// a password.
func (h *Handler) XtreamAPI() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/player_api.php", h.xtreamPlayerAPI)
	mux.HandleFunc("GET /get.php", h.xtreamPlaylist)
	mux.HandleFunc("GET /xmltv.php", h.xtreamGuide)
	mux.HandleFunc("GET /live/{user}/{password}/{file}", h.xtreamLive)
	mux.HandleFunc("GET /movie/{user}/{password}/{file}", h.xtreamVideo(library.KindMovie))
	mux.HandleFunc("GET /series/{user}/{password}/{file}", h.xtreamVideo(library.KindEpisode))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Robots-Tag", "noindex, nofollow")
		header.Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r.WithContext(library.PerRequest(r.Context())))
	})
}

// xtreamSignIn reads the Xtream sign-in of userName and password, with its
// user as they are now. status is 0 when it opens, else the status that
// refuses it (see iptvRefusal): a user name and password that are no
// sign-in's count as a failure of the client, in the app links' count,
// and are refused with 429 once the client is past its failures, as
// tokens that are no link's are. A sign-in that opens counts nothing and
// is never refused for its client's failures.
func (h *Handler) xtreamSignIn(r *http.Request, userName, password string) (accounts.AppLink, accounts.User, int, error) {
	if userName == "" || password == "" {
		return accounts.AppLink{}, accounts.User{}, http.StatusUnauthorized, nil
	}
	link, user, err := h.Accounts.AppLinkByXtream(r.Context(), userName, password)
	status := h.iptvRefusal(r, user, err)
	switch {
	case status == http.StatusUnauthorized:
		if attempt, _ := h.AppLinks.Reserve(forwarded.Client(r)); attempt == nil {
			status = http.StatusTooManyRequests
		} else {
			attempt.Fail()
		}
		return link, user, status, nil
	case status != 0:
		return link, user, status, nil
	case err != nil:
		return link, user, 0, err
	}
	return link, user, 0, nil
}

// openXtream reads the sign-in of a request that holds it in its path,
// or answers the request.
func (h *Handler) openXtream(w http.ResponseWriter, r *http.Request) (accounts.AppLink, accounts.User, bool) {
	link, user, status, err := h.xtreamSignIn(r, r.PathValue("user"), r.PathValue("password"))
	switch {
	case err != nil:
		h.internalError(w, r, err)
		return link, user, false
	case status != 0:
		w.WriteHeader(status)
		return link, user, false
	}
	return link, user, true
}

// reopenXtream reads again the sign-in of r, held in its path.
func (h *Handler) reopenXtream(r *http.Request) func(context.Context) (accounts.AppLink, accounts.User, error) {
	userName, password := r.PathValue("user"), r.PathValue("password")
	return func(ctx context.Context) (accounts.AppLink, accounts.User, error) {
		return h.Accounts.AppLinkByXtream(ctx, userName, password)
	}
}

// xtreamQuery is what a request of player_api.php, get.php or xmltv.php
// names in its query, or in the form xtreamPlayerAPI read for a POST.
func xtreamQuery(r *http.Request, name string) string {
	if r.Method == http.MethodPost {
		return r.Form.Get(name)
	}
	return r.URL.Query().Get(name)
}

// xtreamPlayerAPI answers player_api.php: without an action, the account
// and the server, as apps check a sign-in; with one, a list or a
// description. A refused sign-in answers its status with an account that
// does not open, as apps read it.
func (h *Handler) xtreamPlayerAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost {
		// A form of a few fields: its body is bounded, and a multipart one
		// is left unread, as ParseForm leaves it.
		r.Body = http.MaxBytesReader(w, r.Body, xtreamFormBytes)
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	password := xtreamQuery(r, "password")
	link, user, status, err := h.xtreamSignIn(r, xtreamQuery(r, "username"), password)
	switch {
	case err != nil:
		h.internalError(w, r, err)
		return
	case status != 0:
		writeJSON(w, status, map[string]any{"user_info": map[string]int{"auth": 0}})
		return
	}
	switch action := xtreamQuery(r, "action"); action {
	case "":
		h.xtreamAccount(w, r, link, user, password)
	case "get_live_categories":
		h.xtreamLiveCategories(w, r, user)
	case "get_live_streams":
		h.xtreamLiveStreams(w, r, user)
	case "get_vod_categories":
		h.xtreamCategories(w, r, user, library.KindMovie)
	case "get_series_categories":
		h.xtreamCategories(w, r, user, library.KindSeries)
	case "get_vod_streams":
		h.xtreamTitles(w, r, user, library.KindMovie)
	case "get_series":
		h.xtreamTitles(w, r, user, library.KindSeries)
	case "get_vod_info":
		h.xtreamMovieInfo(w, r, user)
	case "get_series_info":
		h.xtreamSeriesInfo(w, r, user)
	case "get_short_epg":
		h.xtreamListings(w, r, user, false)
	case "get_simple_data_table":
		h.xtreamListings(w, r, user, true)
	default:
		writeJSON(w, http.StatusOK, []any{})
	}
}

// xtreamUserInfo is the account an app signed in with: the sign-in's user
// name, the password it sent, the user's end as exp_date, their limit of
// playbacks at once as max_connections (0, none), and the formats of the
// live streams.
type xtreamUserInfo struct {
	Username             string   `json:"username"`
	Password             string   `json:"password"`
	Message              string   `json:"message"`
	Auth                 int      `json:"auth"`
	Status               string   `json:"status"`
	ExpDate              *string  `json:"exp_date"`
	IsTrial              string   `json:"is_trial"`
	ActiveCons           string   `json:"active_cons"`
	CreatedAt            string   `json:"created_at"`
	MaxConnections       string   `json:"max_connections"`
	AllowedOutputFormats []string `json:"allowed_output_formats"`
}

// xtreamServerInfo is where the app reaches the server, as it signed in,
// and the server's time, in UTC as the guide's times are.
type xtreamServerInfo struct {
	URL          string `json:"url"`
	Port         string `json:"port"`
	HTTPSPort    string `json:"https_port"`
	Protocol     string `json:"server_protocol"`
	RTMPPort     string `json:"rtmp_port"`
	Timezone     string `json:"timezone"`
	TimestampNow int64  `json:"timestamp_now"`
	TimeNow      string `json:"time_now"`
	Process      bool   `json:"process"`
}

// xtreamTimeLayout is how the API writes a time.
const xtreamTimeLayout = time.DateTime

// xtreamAccount answers the account of the sign-in and the server.
func (h *Handler) xtreamAccount(w http.ResponseWriter, r *http.Request, link accounts.AppLink, user accounts.User, password string) {
	playing, err := h.devicesPlaying(r.Context(), user, accounts.ID{})
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	info := xtreamUserInfo{Username: link.UserName, Password: password, Auth: 1, Status: "Active", IsTrial: "0",
		ActiveCons: strconv.Itoa(playing), CreatedAt: strconv.FormatInt(link.CreatedAt.Unix(), 10),
		MaxConnections: strconv.Itoa(max(user.MaxPlaybacks, 0)), AllowedOutputFormats: []string{"ts"}}
	switch {
	case user.EndsAt != nil:
		info.ExpDate = new(strconv.FormatInt(user.EndsAt.Unix(), 10))
	case user.EndsOn != nil:
		year, month, day := user.EndsOn.Date()
		info.ExpDate = new(strconv.FormatInt(time.Date(year, month, day, 0, 0, 0, 0, time.Local).Unix(), 10))
	}
	scheme := requestScheme(r)
	host, port := xtreamHost(r, scheme)
	server := xtreamServerInfo{URL: host, Port: port, Protocol: scheme, RTMPPort: "0", Timezone: "UTC", Process: true}
	if scheme == "https" {
		server.HTTPSPort = port
	}
	now := h.now().UTC()
	server.TimestampNow, server.TimeNow = now.Unix(), now.Format(xtreamTimeLayout)
	writeJSON(w, http.StatusOK, map[string]any{"user_info": info, "server_info": server})
}

// xtreamHost is the host and the port the app reached the server at (see
// baseURL), the scheme's own port when the address names none.
func xtreamHost(r *http.Request, scheme string) (string, string) {
	address := strings.TrimPrefix(baseURL(r), scheme+"://")
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		host, port = strings.Trim(address, "[]"), "80"
		if scheme == "https" {
			port = "443"
		}
	}
	return host, port
}

// xtreamList writes a JSON array an element at a time: a list holds one
// element at once, however long. An error writing ends the list.
type xtreamList struct {
	w   *bufio.Writer
	n   int
	err error
}

func newXtreamList(w http.ResponseWriter) *xtreamList {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	l := &xtreamList{w: bufio.NewWriterSize(w, 32<<10)}
	l.err = l.w.WriteByte('[')
	return l
}

func (l *xtreamList) add(element any) error {
	if l.err != nil {
		return l.err
	}
	data, err := json.Marshal(element)
	if err != nil {
		l.err = err
		return err
	}
	if l.n > 0 {
		_ = l.w.WriteByte(',')
	}
	l.n++
	_, l.err = l.w.Write(data)
	return l.err
}

func (l *xtreamList) close() error {
	if l.err != nil {
		return l.err
	}
	_ = l.w.WriteByte(']')
	return l.w.Flush()
}

// xtreamCategory is a category of channels, movies or series.
type xtreamCategory struct {
	ID       string `json:"category_id"`
	Name     string `json:"category_name"`
	ParentID int    `json:"parent_id"`
}

// xtreamNumber writes an Xtream number as apps read it in text.
func xtreamNumber(n int64) string { return strconv.FormatInt(n, 10) }

// xtreamNumbered parses the number an app names in text, false for text
// that is none: numbers are those of xtream_ids, 32-bit, and a larger one
// names nothing.
func xtreamNumbered(text string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
	return n, err == nil && n > 0
}

// liveGroup is the identifier of the group of channels named group, a
// category of get_live_categories: a UUID made of its name, the same for
// every user.
func liveGroup(group string) accounts.ID {
	sum := sha256.Sum256([]byte("polyfin:xtream:live:" + group))
	var id accounts.ID
	copy(id[:], sum[:])
	return id
}

// otherChannels names the category of the channels of no group.
var otherChannels = i18n.Text{"Other channels", "Autres chaînes", "Weitere Sender", "Otros canales", "Altri canali", "Outros canais"}

// liveGroups are the user's channels and their groups, in order, with
// their numbers and their groups'.
type liveGroups struct {
	channels []library.Item
	groups   []string
	numbers  map[accounts.ID]int64
}

// xtreamChannels reads the user's channels as the playlist for IPTV apps
// lists them (see library.Service.KeptChannels), with their groups, and
// gives them and their groups their numbers.
func (h *Handler) xtreamChannels(ctx context.Context, user accounts.User) (liveGroups, error) {
	channels, err := h.Library.KeptChannels(ctx, user)
	if err != nil {
		return liveGroups{}, err
	}
	l := liveGroups{channels: channels}
	ids := make([]accounts.ID, 0, len(channels)+16)
	seen := map[string]bool{}
	for _, channel := range channels {
		ids = append(ids, channel.ID)
		if group := channelGroupName(channel); !seen[group] {
			seen[group] = true
			l.groups = append(l.groups, group)
		}
	}
	for _, group := range l.groups {
		ids = append(ids, liveGroup(group))
	}
	l.numbers, err = h.Library.XtreamNumbers(ctx, ids)
	return l, err
}

// xtreamLiveCategories answers the groups of the user's channels.
func (h *Handler) xtreamLiveCategories(w http.ResponseWriter, r *http.Request, user accounts.User) {
	l, err := h.xtreamChannels(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	list := newXtreamList(w)
	for _, group := range l.groups {
		name := group
		if name == "" {
			name = otherChannels.In(h.Accounts.Settings().Language)
		}
		_ = list.add(xtreamCategory{ID: xtreamNumber(l.numbers[liveGroup(group)]), Name: name})
	}
	_ = list.close()
}

// xtreamLive is a channel of get_live_streams.
type xtreamLiveStream struct {
	Num               int     `json:"num"`
	Name              string  `json:"name"`
	StreamType        string  `json:"stream_type"`
	StreamID          int64   `json:"stream_id"`
	StreamIcon        string  `json:"stream_icon"`
	EPGChannelID      string  `json:"epg_channel_id"`
	Added             string  `json:"added"`
	IsAdult           string  `json:"is_adult"`
	CategoryID        string  `json:"category_id"`
	CategoryIDs       []int64 `json:"category_ids"`
	CustomSID         string  `json:"custom_sid"`
	TVArchive         int     `json:"tv_archive"`
	DirectSource      string  `json:"direct_source"`
	TVArchiveDuration int     `json:"tv_archive_duration"`
}

// xtreamLiveStreams answers the user's channels, those of the group
// category_id names when it names one; their guide identifiers are the
// guide's (see xmltv.php).
func (h *Handler) xtreamLiveStreams(w http.ResponseWriter, r *http.Request, user accounts.User) {
	l, err := h.xtreamChannels(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	category, filtered := xtreamNumbered(xtreamQuery(r, "category_id"))
	base := baseURL(r)
	list := newXtreamList(w)
	for i, channel := range l.channels {
		group := l.numbers[liveGroup(channelGroupName(channel))]
		if filtered && group != category {
			continue
		}
		num := i + 1
		if n, err := strconv.Atoi(channel.Number); err == nil && n > 0 {
			num = n
		}
		if list.add(xtreamLiveStream{Num: num, Name: channel.Name, StreamType: "live", StreamID: l.numbers[channel.ID],
			StreamIcon: iptvImage(base, channel), EPGChannelID: channel.ID.String(), Added: "0", IsAdult: "0",
			CategoryID: xtreamNumber(group), CategoryIDs: []int64{group}}) != nil {
			return
		}
	}
	_ = list.close()
}

// xtreamLibraries lists the user's libraries of kind, with their numbers.
func (h *Handler) xtreamLibraries(ctx context.Context, user accounts.User, kind library.Kind) ([]library.XtreamLibrary, map[accounts.ID]int64, error) {
	all, err := h.Library.XtreamLibraries(ctx, user)
	if err != nil {
		return nil, nil, err
	}
	libraries := slices.DeleteFunc(all, func(l library.XtreamLibrary) bool { return l.Kind != kind })
	ids := make([]accounts.ID, len(libraries))
	for i, l := range libraries {
		ids[i] = l.ID
	}
	numbers, err := h.Library.XtreamNumbers(ctx, ids)
	return libraries, numbers, err
}

// xtreamCategories answers the user's libraries of movies, or of series.
func (h *Handler) xtreamCategories(w http.ResponseWriter, r *http.Request, user accounts.User, kind library.Kind) {
	libraries, numbers, err := h.xtreamLibraries(r.Context(), user, kind)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	list := newXtreamList(w)
	for _, l := range libraries {
		_ = list.add(xtreamCategory{ID: xtreamNumber(numbers[l.ID]), Name: l.Name})
	}
	_ = list.close()
}

// xtreamMovie is a movie of get_vod_streams.
type xtreamMovie struct {
	Num                int     `json:"num"`
	Name               string  `json:"name"`
	StreamType         string  `json:"stream_type"`
	StreamID           int64   `json:"stream_id"`
	StreamIcon         string  `json:"stream_icon"`
	Rating             string  `json:"rating"`
	Rating5Based       float64 `json:"rating_5based"`
	Added              string  `json:"added"`
	IsAdult            string  `json:"is_adult"`
	CategoryID         string  `json:"category_id"`
	CategoryIDs        []int64 `json:"category_ids"`
	ContainerExtension string  `json:"container_extension"`
	CustomSID          string  `json:"custom_sid"`
	DirectSource       string  `json:"direct_source"`
}

// xtreamSeries is a series of get_series, and the description of one in
// get_series_info.
type xtreamSeries struct {
	Num            int      `json:"num,omitempty"`
	Name           string   `json:"name"`
	SeriesID       int64    `json:"series_id,omitempty"`
	Cover          string   `json:"cover"`
	Plot           string   `json:"plot"`
	Cast           string   `json:"cast"`
	Director       string   `json:"director"`
	Genre          string   `json:"genre"`
	ReleaseDate    string   `json:"releaseDate"`
	ReleaseDate2   string   `json:"release_date"`
	LastModified   string   `json:"last_modified"`
	Rating         string   `json:"rating"`
	Rating5Based   float64  `json:"rating_5based"`
	BackdropPath   []string `json:"backdrop_path"`
	YoutubeTrailer string   `json:"youtube_trailer"`
	EpisodeRunTime string   `json:"episode_run_time"`
	CategoryID     string   `json:"category_id"`
	CategoryIDs    []int64  `json:"category_ids"`
}

// xtreamRating is a title's community rating, out of 10 then out of 5,
// "" and 0 without one.
func xtreamRating(item library.Item) (string, float64) {
	if item.CommunityRating <= 0 {
		return "", 0
	}
	return strconv.FormatFloat(item.CommunityRating, 'f', 1, 64), float64(int(item.CommunityRating*5+0.5)) / 10
}

// xtreamAdded is when Polyfin found a title, as Unix time in text, "" when
// it does not know.
func xtreamAdded(item library.Item) string {
	if item.Added == nil {
		return ""
	}
	return strconv.FormatInt(item.Added.Unix(), 10)
}

// xtreamDate is a title's premiere date, "" without one.
func xtreamDate(item library.Item) string {
	if item.PremiereDate == nil {
		return ""
	}
	return item.PremiereDate.Format(time.DateOnly)
}

// xtreamBackdrop is Polyfin's address of an item's backdrop, "" without
// one.
func xtreamBackdrop(base string, item library.Item) string {
	tag := library.ImageTag(item.Images.Backdrop)
	if tag == "" {
		return ""
	}
	return base + "/Items/" + item.ID.String() + "/Images/Backdrop/0?tag=" + tag
}

// xtreamTitles answers the user's movies, or series, those of the library
// category_id names when it names one: each library is read a window at
// a time, and each window written as it is read.
func (h *Handler) xtreamTitles(w http.ResponseWriter, r *http.Request, user accounts.User, kind library.Kind) {
	ctx := r.Context()
	libraries, numbers, err := h.xtreamLibraries(ctx, user, kind)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if category, ok := xtreamNumbered(xtreamQuery(r, "category_id")); ok {
		libraries = slices.DeleteFunc(libraries, func(l library.XtreamLibrary) bool { return numbers[l.ID] != category })
	}
	base := baseURL(r)
	list := newXtreamList(w)
	num := 0
	for _, l := range libraries {
		category := numbers[l.ID]
		err := h.Library.XtreamTitles(ctx, user, l.ID, func(items []library.Item) error {
			ids := make([]accounts.ID, len(items))
			for i, item := range items {
				ids[i] = item.ID
			}
			titles, err := h.Library.XtreamNumbers(ctx, ids)
			if err != nil {
				return err
			}
			for _, item := range items {
				num++
				rating, five := xtreamRating(item)
				var element any
				if kind == library.KindMovie {
					element = xtreamMovie{Num: num, Name: item.Name, StreamType: "movie", StreamID: titles[item.ID], StreamIcon: iptvImage(base, item),
						Rating: rating, Rating5Based: five, Added: xtreamAdded(item), IsAdult: "0", CategoryID: xtreamNumber(category),
						CategoryIDs: []int64{category}, ContainerExtension: xtreamContainer}
				} else {
					element = h.xtreamSeriesOf(base, item, titles[item.ID], category, num)
				}
				if err := list.add(element); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			// The answer started: it ends cut short, which the app reads
			// as a failure.
			if ctx.Err() == nil && list.err == nil {
				h.Logger.Warn("A list for an Xtream app could not be written whole", "error", err)
			}
			return
		}
	}
	_ = list.close()
}

// xtreamSeriesOf describes a series as get_series lists it.
func (h *Handler) xtreamSeriesOf(base string, item library.Item, number, category int64, num int) xtreamSeries {
	rating, five := xtreamRating(item)
	series := xtreamSeries{Num: num, Name: item.Name, SeriesID: number, Cover: iptvImage(base, item), Plot: item.Overview,
		Cast: xtreamPeople(item, "Actor"), Director: xtreamPeople(item, "Director"), Genre: strings.Join(item.Genres, ", "),
		ReleaseDate: xtreamDate(item), ReleaseDate2: xtreamDate(item), LastModified: xtreamAdded(item), Rating: rating, Rating5Based: five,
		BackdropPath: []string{}, YoutubeTrailer: xtreamTrailer(item), CategoryID: xtreamNumber(category), CategoryIDs: []int64{category}}
	if backdrop := xtreamBackdrop(base, item); backdrop != "" {
		series.BackdropPath = []string{backdrop}
	}
	if item.Runtime > 0 {
		series.EpisodeRunTime = strconv.Itoa(int(item.Runtime.Minutes()))
	}
	return series
}

// xtreamPeople names the people of kind of a title, comma-separated.
func xtreamPeople(item library.Item, kind string) string {
	var names []string
	for _, person := range item.People {
		if person.Type == kind {
			names = append(names, person.Name)
		}
	}
	return strings.Join(names, ", ")
}

// xtreamTrailer is the YouTube video of a title's first trailer there,
// "" without one.
func xtreamTrailer(item library.Item) string {
	for _, trailer := range item.Trailers {
		address, err := url.Parse(trailer.URL)
		if err != nil {
			continue
		}
		switch strings.TrimPrefix(address.Hostname(), "www.") {
		case "youtube.com", "m.youtube.com":
			if v := address.Query().Get("v"); v != "" {
				return v
			}
		case "youtu.be":
			return strings.TrimPrefix(address.Path, "/")
		}
	}
	return ""
}

// xtreamTitle reads the movie or series an action names by its number in
// the query's name, for the user, or answers the request: 404 for a
// number never given, one of another kind, or one the user may not reach
// (see library.Service.XtreamItem).
func (h *Handler) xtreamTitle(w http.ResponseWriter, r *http.Request, user accounts.User, name string, kind library.Kind) (library.Item, int64, bool) {
	number, ok := xtreamNumbered(xtreamQuery(r, name))
	if !ok {
		writeJSON(w, http.StatusNotFound, []any{})
		return library.Item{}, 0, false
	}
	item, err := h.xtreamItem(r.Context(), user, number)
	if errors.Is(err, library.ErrNotFound) || err == nil && item.Kind != kind {
		writeJSON(w, http.StatusNotFound, []any{})
		return library.Item{}, 0, false
	}
	if err != nil {
		h.internalError(w, r, err)
		return library.Item{}, 0, false
	}
	return item, number, true
}

// xtreamItem describes the movie, series or episode of number for the
// user (see library.Service.XtreamItem).
func (h *Handler) xtreamItem(ctx context.Context, user accounts.User, number int64) (library.Item, error) {
	id, err := h.Library.XtreamItemID(ctx, number)
	if err != nil {
		return library.Item{}, err
	}
	return h.Library.XtreamItem(ctx, user, id)
}

// xtreamCategoryOf is the number of the library a title is listed in, 0
// when it is in none of the user's.
func (h *Handler) xtreamCategoryOf(ctx context.Context, item library.Item) int64 {
	if item.ParentID == (accounts.ID{}) {
		return 0
	}
	numbers, err := h.Library.XtreamNumbers(ctx, []accounts.ID{item.ParentID})
	if err != nil {
		return 0
	}
	return numbers[item.ParentID]
}

// xtreamFileInfo is what get_vod_info and get_series_info tell of a movie or
// an episode.
type xtreamFileInfo struct {
	MovieImage   string   `json:"movie_image"`
	CoverBig     string   `json:"cover_big,omitempty"`
	TMDBID       string   `json:"tmdb_id"`
	Name         string   `json:"name"`
	OName        string   `json:"o_name,omitempty"`
	ReleaseDate  string   `json:"releasedate"`
	Plot         string   `json:"plot"`
	Description  string   `json:"description,omitempty"`
	Cast         string   `json:"cast,omitempty"`
	Actors       string   `json:"actors,omitempty"`
	Director     string   `json:"director,omitempty"`
	Genre        string   `json:"genre,omitempty"`
	Country      string   `json:"country,omitempty"`
	Age          string   `json:"age,omitempty"`
	Trailer      string   `json:"youtube_trailer,omitempty"`
	BackdropPath []string `json:"backdrop_path,omitempty"`
	DurationSecs int      `json:"duration_secs"`
	Duration     string   `json:"duration"`
	Rating       string   `json:"rating"`
	Season       int      `json:"season,omitempty"`
}

// xtreamFileInfoOf describes a movie or an episode, the series' image
// standing for an episode's it lacks.
func xtreamFileInfoOf(base string, item library.Item) xtreamFileInfo {
	rating, _ := xtreamRating(item)
	seconds := int(item.Runtime.Seconds())
	info := xtreamFileInfo{MovieImage: iptvImage(base, item), TMDBID: item.ProviderIDs["Tmdb"], Name: item.Name, ReleaseDate: xtreamDate(item),
		Plot: item.Overview, DurationSecs: seconds, Rating: rating}
	if seconds > 0 {
		info.Duration = time.Unix(int64(seconds), 0).UTC().Format(time.TimeOnly)
	}
	if info.MovieImage == "" && item.SeriesID != (accounts.ID{}) && item.SeriesPoster != "" {
		info.MovieImage = base + "/Items/" + item.SeriesID.String() + "/Images/Primary?tag=" + library.ImageTag(item.SeriesPoster)
	}
	return info
}

// xtreamMovieInfo answers get_vod_info: the movie vod_id names, and how to
// play it.
func (h *Handler) xtreamMovieInfo(w http.ResponseWriter, r *http.Request, user accounts.User) {
	item, number, ok := h.xtreamTitle(w, r, user, "vod_id", library.KindMovie)
	if !ok {
		return
	}
	base := baseURL(r)
	info := xtreamFileInfoOf(base, item)
	info.CoverBig, info.Description, info.OName = info.MovieImage, item.Overview, item.OriginalTitle
	info.Cast, info.Director, info.Genre = xtreamPeople(item, "Actor"), xtreamPeople(item, "Director"), strings.Join(item.Genres, ", ")
	info.Actors, info.Country, info.Age, info.Trailer = info.Cast, strings.Join(item.ProductionLocations, ", "), item.OfficialRating, xtreamTrailer(item)
	if backdrop := xtreamBackdrop(base, item); backdrop != "" {
		info.BackdropPath = []string{backdrop}
	}
	category := h.xtreamCategoryOf(r.Context(), item)
	writeJSON(w, http.StatusOK, map[string]any{"info": info, "movie_data": map[string]any{"stream_id": number, "name": item.Name,
		"added": xtreamAdded(item), "category_id": xtreamNumber(category), "category_ids": []int64{category},
		"container_extension": xtreamContainer, "custom_sid": "", "direct_source": ""}})
}

// xtreamSeason is a season of get_series_info.
type xtreamSeason struct {
	AirDate      string `json:"air_date"`
	EpisodeCount int    `json:"episode_count"`
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Overview     string `json:"overview"`
	SeasonNumber int    `json:"season_number"`
	Cover        string `json:"cover"`
	CoverBig     string `json:"cover_big"`
}

// xtreamEpisode is an episode of get_series_info.
type xtreamEpisode struct {
	ID                 string         `json:"id"`
	EpisodeNum         int            `json:"episode_num"`
	Title              string         `json:"title"`
	ContainerExtension string         `json:"container_extension"`
	Info               xtreamFileInfo `json:"info"`
	CustomSID          string         `json:"custom_sid"`
	Added              string         `json:"added"`
	Season             int            `json:"season"`
	DirectSource       string         `json:"direct_source"`
}

// xtreamSeriesInfo answers get_series_info: the series series_id names, its
// seasons, and its episodes by season, as aired. Its episodes are listed
// as its page lists them in Jellyfin apps (see
// library.Service.XtreamEpisodes).
func (h *Handler) xtreamSeriesInfo(w http.ResponseWriter, r *http.Request, user accounts.User) {
	ctx := r.Context()
	item, number, ok := h.xtreamTitle(w, r, user, "series_id", library.KindSeries)
	if !ok {
		return
	}
	episodes, err := h.Library.XtreamEpisodes(ctx, user, item.ID)
	if err != nil && !errors.Is(err, library.ErrNotFound) {
		h.internalError(w, r, err)
		return
	}
	ids := make([]accounts.ID, len(episodes))
	for i, episode := range episodes {
		ids[i] = episode.ID
	}
	numbers, err := h.Library.XtreamNumbers(ctx, ids)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	base := baseURL(r)
	bySeason := map[string][]xtreamEpisode{}
	var seasons []xtreamSeason
	for _, episode := range episodes {
		season := episode.ParentIndexNumber
		key := strconv.Itoa(season)
		if _, ok := bySeason[key]; !ok {
			name := episode.SeasonName
			if name == "" {
				name = key
			}
			cover := ""
			if episode.SeasonID != (accounts.ID{}) && episode.SeasonPoster != "" {
				cover = base + "/Items/" + episode.SeasonID.String() + "/Images/Primary?tag=" + library.ImageTag(episode.SeasonPoster)
			}
			seasons = append(seasons, xtreamSeason{ID: season, Name: name, SeasonNumber: season, Cover: cover, CoverBig: cover})
		}
		info := xtreamFileInfoOf(base, episode)
		info.Season = season
		bySeason[key] = append(bySeason[key], xtreamEpisode{ID: xtreamNumber(numbers[episode.ID]), EpisodeNum: episode.IndexNumber,
			Title: episode.Name, ContainerExtension: xtreamContainer, Info: info, Added: xtreamAdded(episode), Season: season})
	}
	for i := range seasons {
		seasons[i].EpisodeCount = len(bySeason[strconv.Itoa(seasons[i].SeasonNumber)])
		if first := bySeason[strconv.Itoa(seasons[i].SeasonNumber)]; len(first) > 0 {
			seasons[i].AirDate = first[0].Info.ReleaseDate
		}
	}
	if seasons == nil {
		seasons = []xtreamSeason{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"seasons": seasons, "info": h.xtreamSeriesOf(base, item, number, h.xtreamCategoryOf(ctx, item), 0),
		"episodes": bySeason})
}

// xtreamListing is a programme of get_short_epg and get_simple_data_table,
// its title and description in base64, as the API has them.
type xtreamListing struct {
	ID             string `json:"id"`
	EPGID          string `json:"epg_id"`
	Title          string `json:"title"`
	Lang           string `json:"lang"`
	Start          string `json:"start"`
	End            string `json:"end"`
	Description    string `json:"description"`
	ChannelID      string `json:"channel_id"`
	StartTimestamp string `json:"start_timestamp"`
	StopTimestamp  string `json:"stop_timestamp"`
	NowPlaying     *int   `json:"now_playing,omitempty"`
	HasArchive     *int   `json:"has_archive,omitempty"`
}

// xtreamListings answers the programmes of the channel stream_id names:
// for get_short_epg, the next ones from what airs now, limit of them
// (xtreamShortGuide when the app names none); for get_simple_data_table,
// all of them over the guide's days, what airs now marked. Parental
// control hides programmes as in the user's guide.
func (h *Handler) xtreamListings(w http.ResponseWriter, r *http.Request, user accounts.User, table bool) {
	ctx := r.Context()
	empty := map[string]any{"epg_listings": []any{}}
	number, ok := xtreamNumbered(xtreamQuery(r, "stream_id"))
	if !ok {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	id, err := h.Library.XtreamItemID(ctx, number)
	if errors.Is(err, library.ErrNotFound) {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	channel, err := h.Library.Item(ctx, user, id)
	if err != nil || channel.Kind != library.KindChannel {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	now := h.now()
	from, to := guideSpan(now)
	query := library.GuideQuery{From: from, To: to, Channels: []accounts.ID{id}, Kept: true}
	if !table {
		query.From = now
		query.Limit = xtreamShortGuide
		if limit, ok := xtreamNumbered(xtreamQuery(r, "limit")); ok {
			query.Limit = int(min(limit, 100))
		}
	}
	programmes, err := h.Library.Guide(ctx, user, query)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	encode := base64.StdEncoding.EncodeToString
	listings := make([]xtreamListing, 0, len(programmes))
	for _, p := range programmes {
		if p.StartDate == nil || p.EndDate == nil {
			continue
		}
		listing := xtreamListing{ID: p.ID.String(), EPGID: channel.ID.String(), Title: encode([]byte(p.Name)), Start: p.StartDate.UTC().Format(xtreamTimeLayout),
			End: p.EndDate.UTC().Format(xtreamTimeLayout), Description: encode([]byte(p.Overview)), ChannelID: channel.ID.String(),
			StartTimestamp: strconv.FormatInt(p.StartDate.Unix(), 10), StopTimestamp: strconv.FormatInt(p.EndDate.Unix(), 10)}
		if table {
			playing := 0
			if !p.StartDate.After(now) && p.EndDate.After(now) {
				playing = 1
			}
			listing.NowPlaying, listing.HasArchive = &playing, new(0)
		}
		listings = append(listings, listing)
	}
	writeJSON(w, http.StatusOK, map[string]any{"epg_listings": listings})
}

// xtreamPlaylist answers get.php: the user's channels as an M3U playlist,
// each at its stream's address for the app's sign-in, the guide at
// xmltv.php's. It is the playlist of the links for IPTV apps (see
// serveAppPlaylist), and answers 304 as it does.
func (h *Handler) xtreamPlaylist(w http.ResponseWriter, r *http.Request) {
	userName, password := xtreamQuery(r, "username"), xtreamQuery(r, "password")
	link, user, status, err := h.xtreamSignIn(r, userName, password)
	switch {
	case err != nil:
		h.internalError(w, r, err)
		return
	case status != 0:
		w.WriteHeader(status)
		return
	}
	l, err := h.xtreamChannels(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	base := baseURL(r)
	credentials := url.Values{"username": {userName}, "password": {password}}.Encode()
	live := base + "/live/" + url.PathEscape(userName) + "/" + url.PathEscape(password) + "/"
	h.serveAppPlaylist(w, r, link, l.channels, base+"/xmltv.php?"+credentials, func(channel library.Item) string {
		return live + xtreamNumber(l.numbers[channel.ID]) + ".ts"
	})
}

// xtreamGuide answers xmltv.php: the guide of the links for IPTV apps
// (see serveGuide), whose channel identifiers get_live_streams gives as
// their guide's.
func (h *Handler) xtreamGuide(w http.ResponseWriter, r *http.Request) {
	link, user, status, err := h.xtreamSignIn(r, xtreamQuery(r, "username"), xtreamQuery(r, "password"))
	switch {
	case err != nil:
		h.internalError(w, r, err)
		return
	case status != 0:
		w.WriteHeader(status)
		return
	}
	h.serveGuide(w, r, link, user, false)
}

// xtreamFileNumber is the number a stream's file names, before its
// extension.
func xtreamFileNumber(file string) (int64, bool) {
	name, _, _ := strings.Cut(file, ".")
	return xtreamNumbered(name)
}
