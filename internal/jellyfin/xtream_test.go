package jellyfin

import (
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/stremio"
)

// xtreamMetaAddon describes the movies tt1000, rated PG, and tt1001, rated
// R, both of runtime, and the series tt3000, of two episodes; its catalog
// Picks lists the movies tt1000 and tt2000. catalogs counts the catalog's
// requests.
func xtreamMetaAddon(t *testing.T, runtime string) (string, *atomic.Int32) {
	t.Helper()
	var catalogs atomic.Int32
	var server *httptest.Server
	movie := func(id, name, rating string) stremio.Meta {
		return stremio.Meta{ID: id, Type: "movie", Name: name, Runtime: stremio.Text(runtime), Description: "A tale of " + name + ".", Year: "2008",
			Released: "2008-04-10T00:00:00.000Z", Poster: server.URL + "/poster.png", Background: server.URL + "/backdrop.png",
			Genres: []string{"Drama"}, ImdbRating: "7.4", Extras: &stremio.Extras{Certification: rating}}
	}
	series := stremio.Meta{ID: "tt3000", Type: "series", Name: "Brindle Coast", Description: "Two shores.", Year: "2019-",
		Released: "2019-02-01T00:00:00.000Z", Genres: []string{"Mystery"}, ImdbRating: "8.1", Extras: &stremio.Extras{Certification: "TV-PG"},
		Videos: []stremio.Video{{ID: "tt3000:1:1", Name: "Low Tide", Season: 1, Episode: 1, Released: "2019-02-01T00:00:00.000Z"},
			{ID: "tt3000:1:2", Name: "High Tide", Season: 1, Episode: 2, Released: "2019-02-08T00:00:00.000Z"}}}
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.EscapedPath(); {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "described", Name: "Described", Version: "1",
				Types: []string{"movie", "series"}, IDPrefixes: []string{"tt"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "picks", Name: "Picks"}}})
		case strings.HasPrefix(path, "/catalog/movie/picks"):
			catalogs.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{movie("tt1000", "Zorbel Tide", "PG"),
				movie("tt2000", "Quent Hollow", "PG")}})
		case path == "/meta/movie/tt1000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie("tt1000", "Zorbel Tide", "PG")})
		case path == "/meta/movie/tt1001.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie("tt1001", "Murk Veldt", "R")})
		case path == "/meta/movie/tt2000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie("tt2000", "Quent Hollow", "PG")})
		case path == "/meta/series/tt3000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": series})
		case path == "/poster.png" || path == "/backdrop.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json", &catalogs
}

// xtreamServer is a playlist server (see newPlaylistServer) serving the
// Xtream API too, with the meta addon of xtreamMetaAddon and two local
// folders: Shelf, of the movies tt1000, at moviePath, and tt1001, and
// Shows, of the two episodes of tt3000.
type xtreamServer struct {
	playlistServer
	catalogs  *atomic.Int32
	moviePath string
}

// newXtreamServer starts an xtreamServer whose analyses run ffprobe, its
// movies' files movie, described as lasting runtime, its episodes'
// episode.
func newXtreamServer(t *testing.T, provider *playlistProvider, ffprobe, runtime string, movie, episode []byte,
	configure ...func(*Options, *pgxpool.Pool)) xtreamServer {
	t.Helper()
	var folders *localfiles.Service
	configure = append(configure, func(o *Options, pool *pgxpool.Pool) {
		folders = localfiles.New(pool, addons.New(pool, stremio.NewClient("test")), o.Library, slog.New(slog.NewTextHandler(io.Discard, nil)),
			o.Accounts.Settings, nil)
		t.Cleanup(folders.Close)
		o.Library.UseLocal(folders)
		folders.UseFiles(o.Playback.LocalFiles(folders.Open), o.Playback.LocalInputs(folders))
	})
	s := newProbingServer(t, 3, ffprobe, configure...)
	s.handler.iptvRecheck, s.handler.iptvReport = 100*time.Millisecond, 100*time.Millisecond
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists, settings.PersonalAddons = true, true })
	ctx := t.Context()
	source, err := s.iptv.Add(ctx, addons.Shared(), iptv.NewSource{Name: "Provider", Guide: provider.url + "/epg.xml",
		Account: iptv.Account{Kind: addons.KindM3U, URL: provider.url + "/get.php?username=user&password=secret"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.library.RefreshGuide(ctx, addons.Shared(), addons.LibraryKey{AddonID: source.ID, CatalogType: "tv", CatalogID: "channels"}); err != nil {
		t.Fatal(err)
	}
	manifest, catalogs := xtreamMetaAddon(t, runtime)
	if _, err := s.addons.Install(ctx, addons.Shared(), manifest, false); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	moviePath := filepath.Join(dir, "Movies", "Zorbel Tide (2008).mkv")
	write(moviePath, movie)
	write(filepath.Join(dir, "Movies", "Murk Veldt (2009).mkv"), movie)
	write(filepath.Join(dir, "Shows", "Brindle Coast", "Season 01", "Brindle Coast S01E01.mkv"), episode)
	write(filepath.Join(dir, "Shows", "Brindle Coast", "Season 01", "Brindle Coast S01E02.mkv"), episode)
	shelf, err := folders.Add(ctx, localfiles.NewFolder{Name: "Shelf", Path: filepath.Join(dir, "Movies"), Kind: localfiles.KindMovies})
	if err != nil {
		t.Fatal(err)
	}
	shows, err := folders.Add(ctx, localfiles.NewFolder{Name: "Shows", Path: filepath.Join(dir, "Shows"), Kind: localfiles.KindShows})
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []accounts.ID{shelf.ID, shows.ID} {
		if err := folders.Scan(ctx, folder); err != nil {
			t.Fatal(err)
		}
	}
	for path, id := range map[string]string{"Zorbel Tide (2008).mkv": "tt1000", "Murk Veldt (2009).mkv": "tt1001"} {
		if err := folders.Link(ctx, shelf.ID, path, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := folders.Link(ctx, shows.ID, "Brindle Coast", "tt3000"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/iptv/", s.handler.AppPlaylists())
	xtream := s.handler.XtreamAPI()
	for _, path := range []string{"/player_api.php", "/get.php", "/xmltv.php", "/live/", "/movie/", "/series/"} {
		mux.Handle(path, xtream)
	}
	mux.Handle("/", s.handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return xtreamServer{playlistServer: playlistServer{testServer: s, url: server.URL, source: source.ID}, catalogs: catalogs, moviePath: moviePath}
}

// xtreamViewer is a member allowed IPTV apps, with an Xtream sign-in of
// theirs: its user name and password.
func (s xtreamServer) xtreamViewer(t *testing.T, name string, change func(*accounts.UserChanges)) (accounts.User, string, string) {
	t.Helper()
	user := s.user(name, func(c *accounts.UserChanges) {
		c.IptvPlaylists, c.UseSharedAddons = new(true), new(true)
		if change != nil {
			change(c)
		}
	})
	link, password, err := s.store.CreateAppLink(t.Context(), user.ID, accounts.AppLinkXtream, name+"'s TV")
	if err != nil {
		t.Fatal(err)
	}
	return user, link.UserName, password
}

// api asks player_api.php for action, with more of the query, and decodes
// its answer into into; it returns the status.
func (s xtreamServer) api(t *testing.T, userName, password, action string, more url.Values, into any) int {
	t.Helper()
	query := url.Values{"username": {userName}, "password": {password}}
	if action != "" {
		query.Set("action", action)
	}
	for name, values := range more {
		query[name] = values
	}
	response, body := getIPTV(t, s.url+"/player_api.php?"+query.Encode(), nil)
	if into != nil && response.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("%s: %v %s", action, err, body)
		}
	}
	return response.StatusCode
}

type xtreamTestCategory struct {
	ID   string `json:"category_id"`
	Name string `json:"category_name"`
}

// The API answers an IPTV app's sign-in with the account and the server,
// then lists the user's channels by group, as the playlist does, their
// guide, and the movies and series of their libraries by library, each
// named by an integer: those of local folders whole, those of an addon's
// catalog from the pages Polyfin keeps, asking the addon nothing. The
// playlist and the guide of get.php and xmltv.php are those of the
// playlist links, their streams at the Xtream addresses.
func TestXtreamListsTheUsersChannelsAndTitles(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newXtreamServer(t, provider, "ffprobe-not-installed", "1h30min", []byte("movie"), []byte("episode"))
	s.waitForEveryLookup()
	alice, userName, password := s.xtreamViewer(t, "alice", func(c *accounts.UserChanges) { c.MaxPlaybacks = new(2) })

	var account struct {
		UserInfo struct {
			Username       string   `json:"username"`
			Password       string   `json:"password"`
			Auth           int      `json:"auth"`
			Status         string   `json:"status"`
			ExpDate        *string  `json:"exp_date"`
			MaxConnections string   `json:"max_connections"`
			ActiveCons     string   `json:"active_cons"`
			Formats        []string `json:"allowed_output_formats"`
		} `json:"user_info"`
		ServerInfo struct {
			URL       string `json:"url"`
			Port      string `json:"port"`
			Protocol  string `json:"server_protocol"`
			Timezone  string `json:"timezone"`
			Timestamp int64  `json:"timestamp_now"`
		} `json:"server_info"`
	}
	if status := s.api(t, strings.ToUpper(userName), password, "", nil, &account); status != http.StatusOK {
		t.Fatalf("the account: %d", status)
	}
	host, port, _ := strings.Cut(strings.TrimPrefix(s.url, "http://"), ":")
	info, server := account.UserInfo, account.ServerInfo
	if info.Auth != 1 || info.Username != userName || info.Password != password || info.Status != "Active" || info.ExpDate != nil ||
		info.MaxConnections != "2" || info.ActiveCons != "0" || !slices.Equal(info.Formats, []string{"ts"}) {
		t.Errorf("user info: %+v", info)
	}
	if server.URL != host || server.Port != port || server.Protocol != "http" || server.Timezone != "UTC" || server.Timestamp == 0 {
		t.Errorf("server info: %+v", server)
	}

	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) != 2 {
		t.Fatalf("channels: %+v %v", channels, err)
	}
	var liveGroups []xtreamTestCategory
	s.api(t, userName, password, "get_live_categories", nil, &liveGroups)
	if len(liveGroups) != 2 || liveGroups[0].Name != "News" || liveGroups[1].Name != "Kids" {
		t.Fatalf("live categories: %+v", liveGroups)
	}
	type liveStream struct {
		Num        int     `json:"num"`
		Name       string  `json:"name"`
		Type       string  `json:"stream_type"`
		ID         int64   `json:"stream_id"`
		Icon       string  `json:"stream_icon"`
		EPG        string  `json:"epg_channel_id"`
		Category   string  `json:"category_id"`
		Categories []int64 `json:"category_ids"`
		Direct     string  `json:"direct_source"`
	}
	var live []liveStream
	s.api(t, userName, password, "get_live_streams", nil, &live)
	if len(live) != 2 || live[0].Name != `Zeb "One"` || live[0].Type != "live" || live[0].ID <= 0 || live[0].EPG != channels[0].ID.String() ||
		live[0].Category != liveGroups[0].ID || len(live[0].Categories) != 1 || strconv.FormatInt(live[0].Categories[0], 10) != liveGroups[0].ID ||
		!strings.HasPrefix(live[0].Icon, s.url+"/Items/"+channels[0].ID.String()+"/Images/Primary") || live[0].Direct != "" ||
		live[1].Name != "Orbe Junior" || live[1].Category != liveGroups[1].ID || live[1].Num != 2 || live[1].ID == live[0].ID {
		t.Errorf("live streams: %+v", live)
	}
	var kids []liveStream
	s.api(t, userName, password, "get_live_streams", url.Values{"category_id": {liveGroups[1].ID}}, &kids)
	if len(kids) != 1 || kids[0].ID != live[1].ID {
		t.Errorf("the second group's streams: %+v", kids)
	}
	// The numbers stay the same from one answer to the next.
	var again []liveStream
	if s.api(t, userName, password, "get_live_streams", nil, &again); len(again) != 2 || again[0].ID != live[0].ID || again[1].ID != live[1].ID {
		t.Errorf("live streams again: %+v", again)
	}

	var listings struct {
		Listings []struct {
			Title, Description, Start, End, ChannelID string
			StartTimestamp                            string `json:"start_timestamp"`
			NowPlaying                                *int   `json:"now_playing"`
		} `json:"epg_listings"`
	}
	stream := url.Values{"stream_id": {strconv.FormatInt(live[0].ID, 10)}}
	s.api(t, userName, password, "get_short_epg", stream, &listings)
	if len(listings.Listings) != 2 || listings.Listings[0].Title != base64.StdEncoding.EncodeToString([]byte("Zeb Tonight")) ||
		listings.Listings[0].Description != base64.StdEncoding.EncodeToString([]byte("A <bold> story")) || listings.Listings[0].NowPlaying != nil {
		t.Errorf("short guide: %+v", listings)
	}
	s.api(t, userName, password, "get_short_epg", url.Values{"stream_id": stream["stream_id"], "limit": {"1"}}, &listings)
	if len(listings.Listings) != 1 {
		t.Errorf("short guide of one: %+v", listings)
	}
	s.api(t, userName, password, "get_simple_data_table", stream, &listings)
	if len(listings.Listings) != 2 || listings.Listings[0].NowPlaying == nil || *listings.Listings[0].NowPlaying != 1 ||
		*listings.Listings[1].NowPlaying != 0 {
		t.Errorf("guide table: %+v", listings)
	}

	// Picks, the addon's catalog, lists none of its titles before Polyfin
	// keeps its page: the addon is not asked while the app waits.
	var vodGroups, seriesGroups []xtreamTestCategory
	s.api(t, userName, password, "get_vod_categories", nil, &vodGroups)
	s.api(t, userName, password, "get_series_categories", nil, &seriesGroups)
	names := func(categories []xtreamTestCategory) []string {
		var names []string
		for _, c := range categories {
			names = append(names, c.Name)
		}
		slices.Sort(names)
		return names
	}
	if !slices.Equal(names(vodGroups), []string{"Picks", "Shelf"}) || !slices.Equal(names(seriesGroups), []string{"Shows"}) {
		t.Fatalf("categories: %+v %+v", vodGroups, seriesGroups)
	}
	categoryOf := func(name string) string {
		i := slices.IndexFunc(vodGroups, func(c xtreamTestCategory) bool { return c.Name == name })
		return vodGroups[i].ID
	}
	type movie struct {
		Name      string  `json:"name"`
		Type      string  `json:"stream_type"`
		ID        int64   `json:"stream_id"`
		Icon      string  `json:"stream_icon"`
		Rating    string  `json:"rating"`
		Five      float64 `json:"rating_5based"`
		Category  string  `json:"category_id"`
		Container string  `json:"container_extension"`
	}
	asked := s.catalogs.Load()
	var movies []movie
	s.api(t, userName, password, "get_vod_streams", nil, &movies)
	if s.catalogs.Load() != asked {
		t.Errorf("the addon's catalog was asked while the app waited")
	}
	byName := map[string]movie{}
	for _, m := range movies {
		byName[m.Name+" "+m.Category] = m
	}
	tide, ok := byName["Zorbel Tide "+categoryOf("Shelf")]
	if len(movies) != 2 || !ok || tide.Type != "movie" || tide.ID <= 0 || tide.Container != "mkv" ||
		!strings.HasPrefix(tide.Icon, s.url+"/Items/") {
		t.Fatalf("movies before the catalog is kept: %+v", movies)
	}
	// Once the web player listed Picks, its kept page lists its titles,
	// the same title under the same number.
	token := s.signIn("alice", "web")
	var views QueryResult
	s.get(t, "/UserViews", token, &views)
	for _, view := range views.Items {
		if view.Name == "Picks" {
			var page QueryResult
			s.get(t, "/Items?ParentId="+view.Id, token, &page)
		}
	}
	movies = nil
	s.api(t, userName, password, "get_vod_streams", url.Values{"category_id": {categoryOf("Picks")}}, &movies)
	if len(movies) != 2 || !slices.ContainsFunc(movies, func(m movie) bool { return m.Name == "Quent Hollow" }) ||
		!slices.ContainsFunc(movies, func(m movie) bool { return m.Name == "Zorbel Tide" && m.ID == tide.ID }) {
		t.Errorf("Picks once kept: %+v", movies)
	}

	var details struct {
		Info struct {
			Name, Plot, Genre, Duration, Rating string
			Image                               string   `json:"movie_image"`
			Seconds                             int      `json:"duration_secs"`
			Date                                string   `json:"releasedate"`
			Backdrops                           []string `json:"backdrop_path"`
		} `json:"info"`
		Data struct {
			ID        int64  `json:"stream_id"`
			Container string `json:"container_extension"`
			Category  string `json:"category_id"`
		} `json:"movie_data"`
	}
	if status := s.api(t, userName, password, "get_vod_info", url.Values{"vod_id": {strconv.FormatInt(tide.ID, 10)}}, &details); status != http.StatusOK ||
		details.Info.Name != "Zorbel Tide" || details.Info.Plot != "A tale of Zorbel Tide." || details.Info.Genre != "Drama" ||
		details.Info.Seconds != 5400 || details.Info.Duration != "01:30:00" || details.Info.Date != "2008-04-10" || details.Info.Rating != "7.4" ||
		details.Data.ID != tide.ID || details.Data.Container != "mkv" || details.Info.Image == "" ||
		details.Data.Category != categoryOf("Shelf") && details.Data.Category != categoryOf("Picks") ||
		len(details.Info.Backdrops) != 1 {
		t.Errorf("movie details: %d %+v", status, details)
	}
	if status := s.api(t, userName, password, "get_vod_info", url.Values{"vod_id": {"999999"}}, nil); status != http.StatusNotFound {
		t.Errorf("an unknown movie: %d", status)
	}
	if status := s.api(t, userName, password, "get_vod_info", url.Values{"vod_id": {strconv.FormatInt(live[0].ID, 10)}}, nil); status != http.StatusNotFound {
		t.Errorf("a channel as a movie: %d", status)
	}

	type series struct {
		Name     string `json:"name"`
		ID       int64  `json:"series_id"`
		Plot     string `json:"plot"`
		Genre    string `json:"genre"`
		Rating   string `json:"rating"`
		Category string `json:"category_id"`
	}
	var shows []series
	s.api(t, userName, password, "get_series", nil, &shows)
	if len(shows) != 1 || shows[0].Name != "Brindle Coast" || shows[0].ID <= 0 || shows[0].Category != seriesGroups[0].ID {
		t.Fatalf("series: %+v", shows)
	}
	if status := s.api(t, userName, password, "get_vod_info", url.Values{"vod_id": {strconv.FormatInt(shows[0].ID, 10)}}, nil); status != http.StatusNotFound {
		t.Errorf("a series as a movie: %d", status)
	}
	var seasons struct {
		Seasons []struct {
			Number int `json:"season_number"`
			Count  int `json:"episode_count"`
		} `json:"seasons"`
		Info     series `json:"info"`
		Episodes map[string][]struct {
			ID        string `json:"id"`
			Number    int    `json:"episode_num"`
			Title     string `json:"title"`
			Container string `json:"container_extension"`
			Season    int    `json:"season"`
		} `json:"episodes"`
	}
	s.api(t, userName, password, "get_series_info", url.Values{"series_id": {strconv.FormatInt(shows[0].ID, 10)}}, &seasons)
	first := seasons.Episodes["1"]
	if len(seasons.Seasons) != 1 || seasons.Seasons[0].Number != 1 || seasons.Seasons[0].Count != 2 || seasons.Info.Name != "Brindle Coast" ||
		seasons.Info.Plot != "Two shores." || seasons.Info.Genre != "Mystery" || seasons.Info.Rating != "8.1" ||
		len(first) != 2 || first[0].Number != 1 || first[0].Title != "Low Tide" || first[1].Number != 2 || first[0].Season != 1 ||
		first[0].ID == "" || first[0].ID == first[1].ID || first[0].Container != "mkv" {
		t.Errorf("series details: %+v", seasons)
	}

	// get.php is the playlist, at the Xtream addresses; xmltv.php its
	// guide, by the identifiers get_live_streams gives.
	response, body := getIPTV(t, s.url+"/get.php?"+url.Values{"username": {userName}, "password": {password}, "type": {"m3u_plus"},
		"output": {"ts"}}.Encode(), nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "audio/x-mpegurl") {
		t.Fatalf("get.php: %d %s", response.StatusCode, body)
	}
	head, entries := parseM3U(t, string(body))
	if len(entries) != 2 || entries[0].address != fmt.Sprintf("%s/live/%s/%s/%d.ts", s.url, userName, password, live[0].ID) ||
		entries[0].attributes["tvg-id"] != live[0].EPG || !strings.Contains(head, s.url+"/xmltv.php?") || strings.Contains(string(body), provider.url) {
		t.Errorf("get.php: %s", body)
	}
	response, body = getIPTV(t, s.url+"/xmltv.php?"+url.Values{"username": {userName}, "password": {password}}.Encode(), nil)
	var guide xmltvGuide
	if err := xml.Unmarshal(body, &guide); response.StatusCode != http.StatusOK || err != nil || len(guide.Channels) != 2 ||
		guide.Channels[0].ID != live[0].EPG {
		t.Errorf("xmltv.php: %d %v %s", response.StatusCode, err, body)
	}
}

// Parental control hides a movie from the lists, its description and its
// stream; another user's channel is no channel of the user's; the
// numbers name the same title for every user who may see it.
func TestXtreamKeepsToWhatTheUserMaySee(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newXtreamServer(t, provider, "ffprobe-not-installed", "1h30min", []byte("movie"), []byte("episode"))
	s.waitForEveryLookup()
	_, adultName, adultPassword := s.xtreamViewer(t, "adult", nil)
	_, childName, childPassword := s.xtreamViewer(t, "child", func(c *accounts.UserChanges) {
		c.Parental = &accounts.ParentalControl{MaxRating: new(13)}
	})
	bob, bobName, bobPassword := s.xtreamViewer(t, "bob", func(c *accounts.UserChanges) { c.PersonalAddons = new(true) })
	if _, err := s.iptv.Add(t.Context(), addons.Personal(bob.ID), iptv.NewSource{Name: "Mine",
		Account: iptv.Account{Kind: addons.KindM3U, URL: provider.url + "/get.php?username=own&password=secret"}}, false); err != nil {
		t.Fatal(err)
	}
	type movie struct {
		Name string `json:"name"`
		ID   int64  `json:"stream_id"`
	}
	var adults, children []movie
	s.api(t, adultName, adultPassword, "get_vod_streams", nil, &adults)
	s.api(t, childName, childPassword, "get_vod_streams", nil, &children)
	veldt := slices.IndexFunc(adults, func(m movie) bool { return m.Name == "Murk Veldt" })
	if len(adults) != 2 || veldt < 0 {
		t.Fatalf("an adult's movies: %+v", adults)
	}
	if len(children) != 1 || children[0].Name != "Zorbel Tide" || !slices.Contains(adults, children[0]) {
		t.Errorf("a child's movies: %+v", children)
	}
	hidden := strconv.FormatInt(adults[veldt].ID, 10)
	if status := s.api(t, childName, childPassword, "get_vod_info", url.Values{"vod_id": {hidden}}, nil); status != http.StatusNotFound {
		t.Errorf("a hidden movie's details: %d", status)
	}
	if response, _ := getIPTV(t, s.url+"/movie/"+childName+"/"+childPassword+"/"+hidden+".mkv", nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("a hidden movie's stream: %d", response.StatusCode)
	}

	type liveStream struct {
		Name string `json:"name"`
		ID   int64  `json:"stream_id"`
	}
	var bobs, adultChannels []liveStream
	s.api(t, bobName, bobPassword, "get_live_streams", nil, &bobs)
	s.api(t, adultName, adultPassword, "get_live_streams", nil, &adultChannels)
	own := slices.IndexFunc(bobs, func(l liveStream) bool { return l.Name == "Private Corner" })
	if len(bobs) != 3 || own < 0 || len(adultChannels) != 2 {
		t.Fatalf("channels: bob's %+v, the adult's %+v", bobs, adultChannels)
	}
	if response, _ := getIPTV(t, fmt.Sprintf("%s/live/%s/%s/%d.ts", s.url, adultName, adultPassword, bobs[own].ID), nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("another user's channel: %d", response.StatusCode)
	}
	var listings struct {
		Listings []any `json:"epg_listings"`
	}
	if s.api(t, adultName, adultPassword, "get_short_epg", url.Values{"stream_id": {strconv.FormatInt(bobs[own].ID, 10)}}, &listings); len(listings.Listings) != 0 {
		t.Errorf("another user's channel's guide: %+v", listings)
	}
}

// A sign-in opens the Xtream routes only, of its own user: a wrong
// password, an unknown user name and a revoked sign-in are refused, as
// the setting off is, and counted as the app links' failures are, a
// client past them refused them while its valid sign-ins open. The
// Jellyfin API and the playlist links' routes take none of them, and no
// log line holds a password.
func TestXtreamSignInsAreRefusedAtOnce(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newXtreamServer(t, provider, "ffprobe-not-installed", "1h30min", []byte("movie"), []byte("episode"))
	s.warnings.all.Store(true)
	alice, userName, password := s.xtreamViewer(t, "alice", nil)
	var refusal struct {
		UserInfo struct {
			Auth *int `json:"auth"`
		} `json:"user_info"`
	}
	account := func(userName, password string) int {
		t.Helper()
		response, body := getIPTV(t, s.url+"/player_api.php?"+url.Values{"username": {userName}, "password": {password}}.Encode(), nil)
		if response.StatusCode != http.StatusOK {
			refusal.UserInfo.Auth = nil
			if err := json.Unmarshal(body, &refusal); err != nil || refusal.UserInfo.Auth == nil || *refusal.UserInfo.Auth != 0 {
				t.Errorf("a refusal's body: %s", body)
			}
		}
		return response.StatusCode
	}
	if status := account(userName, password); status != http.StatusOK {
		t.Fatalf("the account: %d", status)
	}
	for _, c := range []struct{ what, path, authorization string }{
		{"the password as an API key", "/Users/Me?api_key=" + password, ""},
		{"the password as a token", "/Users/Me", app("tv", password)},
		{"the user name and password as a token", "/Users/Me", app("tv", userName+password)},
	} {
		if status, _ := s.call(http.MethodGet, c.path, c.authorization, nil); status != http.StatusUnauthorized {
			t.Errorf("%s: %d", c.what, status)
		}
	}
	if status, _ := s.call(http.MethodPost, "/Users/AuthenticateByName", app("tv", ""),
		map[string]string{"Username": userName, "Pw": password}); status != http.StatusUnauthorized {
		t.Errorf("the sign-in through the Jellyfin API: %d", status)
	}
	if response, _ := getIPTV(t, s.url+"/iptv/"+password+"/playlist.m3u", nil); response.StatusCode != http.StatusUnauthorized {
		t.Errorf("the password as a playlist link: %d", response.StatusCode)
	}

	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = false })
	if status := account(userName, password); status != http.StatusForbidden {
		t.Errorf("with the setting off: %d", status)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = true })
	links, err := s.store.AppLinks(t.Context(), alice.ID, accounts.AppLinkXtream)
	if err != nil || len(links) != 1 {
		t.Fatalf("sign-ins: %+v %v", links, err)
	}
	if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkXtream, &alice.ID); err != nil {
		t.Fatal(err)
	}
	// The test server counts 3 failures: the revoked sign-in, a wrong
	// password and an unknown user name; then the client is refused.
	if status := account(userName, password); status != http.StatusUnauthorized {
		t.Errorf("a revoked sign-in: %d", status)
	}
	_, other, otherPassword := s.xtreamViewer(t, "bob", nil)
	if status := account(other, strings.Repeat("x", len(otherPassword))); status != http.StatusUnauthorized {
		t.Errorf("a wrong password: %d", status)
	}
	if status := account("zzzzzzzz", otherPassword); status != http.StatusUnauthorized {
		t.Errorf("an unknown user name: %d", status)
	}
	if status := account(other, "wrong"); status != http.StatusTooManyRequests {
		t.Errorf("a wrong password past the client's failures: %d", status)
	}
	if response, _ := getIPTV(t, s.url+"/live/"+other+"/wrong/1.ts", nil); response.StatusCode != http.StatusTooManyRequests {
		t.Errorf("a stream with a wrong password past the client's failures: %d", response.StatusCode)
	}
	if status := account(other, otherPassword); status != http.StatusOK {
		t.Errorf("a valid sign-in of a client past its failures: %d", status)
	}
	for _, path := range []string{"/live/" + other + "/" + otherPassword + "/999999.ts", "/movie/" + other + "/" + otherPassword + "/999999.mkv"} {
		if response, _ := getIPTV(t, s.url+path, nil); response.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", path, response.StatusCode)
		}
	}
	// The API's short address of a channel, which Polyfin does not serve:
	// the log of what apps ask for that it does not serve keeps its
	// sign-in out.
	getIPTV(t, s.url+"/"+other+"/"+otherPassword+"/123.ts", nil)
	// A multipart POST whose file is past what a form parsed in memory
	// holds leaves no temporary file.
	before, err := filepath.Glob(filepath.Join(os.TempDir(), "multipart-*"))
	if err != nil {
		t.Fatal(err)
	}
	const boundary = "xtreamboundary"
	body := io.MultiReader(strings.NewReader("--"+boundary+"\r\nContent-Disposition: form-data; name=\"file\"; filename=\"f\"\r\n\r\n"),
		io.LimitReader(zeros{}, 40<<20), strings.NewReader("\r\n--"+boundary+"--\r\n"))
	if response, err := http.Post(s.url+"/player_api.php", "multipart/form-data; boundary="+boundary, body); err == nil {
		_ = response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Errorf("a multipart POST without a sign-in: %d", response.StatusCode)
		}
	}
	after, err := filepath.Glob(filepath.Join(os.TempDir(), "multipart-*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range after {
		if !slices.Contains(before, file) {
			t.Errorf("a multipart POST left %s", file)
		}
	}
	s.warnings.mu.Lock()
	defer s.warnings.mu.Unlock()
	for i, message := range s.warnings.messages {
		line := message + fmt.Sprint(s.warnings.attrs[i])
		if strings.Contains(line, password) || strings.Contains(line, otherPassword) {
			t.Errorf("a log line with a password: %s", line)
		}
	}
}

// zeros reads as an endless run of zero bytes.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// ffprobeNextToFFmpeg is the ffprobe beside the FFmpeg of the tests, or
// skips the test without one.
func ffprobeNextToFFmpeg(t *testing.T) string {
	t.Helper()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set POLYFIN_TEST_FFMPEG to play files")
	}
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	if _, err := os.Stat(ffprobe); err != nil {
		t.Skip("no ffprobe next to POLYFIN_TEST_FFMPEG")
	}
	return ffprobe
}

// testVideo makes seconds of H.264 and AAC in Matroska at height lines
// with the FFmpeg of the tests.
func testVideo(t *testing.T, seconds, height int, bitrate string) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "video.mkv")
	if out, err := exec.CommandContext(t.Context(), os.Getenv("POLYFIN_TEST_FFMPEG"), "-loglevel", "error",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc=size=%dx%d:rate=25", height*16/9, height), "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", strconv.Itoa(seconds), "-c:v", "libx264", "-preset", "ultrafast", "-b:v", bitrate, "-g", "25", "-pix_fmt", "yuv420p",
		"-c:a", "aac", file).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// probeStreams is what ffprobe tells of the streams of data: their kinds
// and codecs, and the format's name.
func probeStreams(t *testing.T, ffprobe string, data []byte) (string, []string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "probed")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), ffprobe, "-v", "error", "-show_entries", "format=format_name:stream=codec_type,codec_name",
		"-of", "json", file).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	analysis, err := media.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	var streams []string
	for _, stream := range analysis.Streams {
		streams = append(streams, stream.Type+" "+stream.Codec)
	}
	return analysis.Format, streams
}

// A local movie plays through Polyfin as it is, with byte ranges, shown
// in sessions as the sign-in's device, and marked played once read
// through; past the user's quality group it is converted to MPEG-TS. An
// episode plays from its address. A channel plays as the playlist's
// does. All through FFmpeg and ffprobe of the tests.
func TestXtreamStreamsPlayThroughPolyfin(t *testing.T) {
	t.Parallel()
	ffprobe := ffprobeNextToFFmpeg(t)
	needsEncoders(t)
	provider := newPlaylistProvider(t, tsStream(t))
	movie := testVideo(t, 4, 720, "2M")
	s := newXtreamServer(t, provider, ffprobe, "", movie, movie)
	s.waitForEveryLookup()
	alice, userName, password := s.xtreamViewer(t, "alice", nil)
	type title struct {
		Name string `json:"name"`
		ID   int64  `json:"stream_id"`
	}
	var movies []title
	s.api(t, userName, password, "get_vod_streams", nil, &movies)
	i := slices.IndexFunc(movies, func(m title) bool { return m.Name == "Zorbel Tide" })
	if i < 0 {
		t.Fatalf("movies: %+v", movies)
	}
	address := fmt.Sprintf("%s/movie/%s/%s/%d.mkv", s.url, userName, password, movies[i].ID)
	response, body := getIPTV(t, address, http.Header{"Range": {"bytes=100-199"}})
	if response.StatusCode != http.StatusPartialContent || string(body) != string(movie[100:200]) ||
		response.Header.Get("Content-Range") != fmt.Sprintf("bytes 100-199/%d", len(movie)) {
		t.Fatalf("a range of the movie: %d %v", response.StatusCode, response.Header)
	}
	sessions, err := s.handler.LiveSessions(t.Context())
	if err != nil || len(sessions) != 1 || sessions[0].Device.Client != xtreamApp || sessions[0].Device.DeviceName != "alice's TV" ||
		sessions[0].User.ID != alice.ID || sessions[0].Playing.PlayMethod != "DirectPlay" {
		t.Errorf("sessions: %+v %v", sessions, err)
	}
	response, body = getIPTV(t, address, nil)
	if response.StatusCode != http.StatusOK || string(body) != string(movie) {
		t.Fatalf("the movie: %d, %d bytes", response.StatusCode, len(body))
	}
	tide, err := s.library.XtreamItemID(t.Context(), movies[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the movie marked played", func() bool {
		data, err := s.handler.UserData.Get(t.Context(), alice.ID, []accounts.ID{tide})
		return err == nil && data[tide].Played
	})

	var shows []struct {
		ID int64 `json:"series_id"`
	}
	s.api(t, userName, password, "get_series", nil, &shows)
	var info struct {
		Episodes map[string][]struct {
			ID string `json:"id"`
		} `json:"episodes"`
	}
	if len(shows) != 1 || s.api(t, userName, password, "get_series_info", url.Values{"series_id": {strconv.FormatInt(shows[0].ID, 10)}},
		&info) != http.StatusOK || len(info.Episodes["1"]) != 2 {
		t.Fatalf("series: %+v %+v", shows, info)
	}
	response, body = getIPTV(t, s.url+"/series/"+userName+"/"+password+"/"+info.Episodes["1"][0].ID+".mkv", nil)
	if response.StatusCode != http.StatusOK || len(body) != len(movie) {
		t.Errorf("an episode: %d, %d bytes", response.StatusCode, len(body))
	}
	if response, _ := getIPTV(t, s.url+"/movie/"+userName+"/"+password+"/"+info.Episodes["1"][0].ID+".mkv", nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("an episode as a movie: %d", response.StatusCode)
	}

	s.limit(t, alice, func(c *accounts.UserChanges) { c.QualityGroup = new(480) })
	eventually(t, "the movie's place given back", func() bool {
		response, body = getIPTV(t, address, nil)
		return response.StatusCode != http.StatusServiceUnavailable && response.StatusCode != http.StatusTooManyRequests
	})
	format, streams := probeStreams(t, ffprobe, body)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "video/mp2t" || format != "mpegts" ||
		!slices.Contains(streams, "video h264") {
		t.Errorf("the movie past the quality group: %d %v %s %v", response.StatusCode, response.Header, format, streams)
	}

	var live []title
	s.api(t, userName, password, "get_live_streams", nil, &live)
	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(live) != 2 {
		t.Fatalf("channels: %+v %v", live, err)
	}
	seedTSAnalysis(t, s.testServer, alice, channels[0].ID, 360)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("%s/live/%s/%s/%d.ts", s.url, userName, password, live[0].ID), nil)
	channel, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Body.Close()
	head := make([]byte, 188*2)
	if _, err := io.ReadFull(channel.Body, head); channel.StatusCode != http.StatusOK || err != nil || head[0] != 0x47 || head[188] != 0x47 {
		t.Fatalf("the channel: %d %v", channel.StatusCode, err)
	}
	eventually(t, "the channel among the sessions", func() bool {
		sessions, err := s.handler.LiveSessions(t.Context())
		return err == nil && slices.ContainsFunc(sessions, func(session LiveSession) bool {
			return session.Device.Client == xtreamApp && session.Item.ID == channels[0].ID
		})
	})
	if response, _ := getIPTV(t, fmt.Sprintf("%s/live/%s/%s/%d.m3u8", s.url, userName, password, live[0].ID), nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("a channel as HLS: %d", response.StatusCode)
	}
}

// A movie or a channel playing ends within a recheck once its sign-in is
// revoked, or its account disabled: the sign-in of a disabled account is
// then refused as one that does not exist.
func TestXtreamStreamsEndWithTheirSignInOrAccount(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, tsStream(t))
	// A large file, which the app reads slowly: its end is far.
	movie := make([]byte, 48<<20)
	s := newXtreamServer(t, provider, "ffprobe-not-installed", "1h30min", movie, []byte("episode"))
	s.waitForEveryLookup()
	ends := func(name string, path func(userName, password string) string) {
		t.Helper()
		for _, how := range []string{"revoked", "disabled"} {
			user, userName, password := s.xtreamViewer(t, name+"-"+how, nil)
			request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+path(userName, password), nil)
			response, err := testClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			head := make([]byte, 188)
			if _, err := io.ReadFull(response.Body, head); response.StatusCode != http.StatusOK || err != nil {
				response.Body.Close()
				t.Fatalf("%s: the stream %d %v", name, response.StatusCode, err)
			}
			if how == "revoked" {
				links, err := s.store.AppLinks(t.Context(), user.ID, accounts.AppLinkXtream)
				if err != nil || len(links) != 1 {
					t.Fatalf("sign-ins: %+v %v", links, err)
				}
				if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkXtream, &user.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				s.limit(t, user, func(c *accounts.UserChanges) { c.IsDisabled = new(true) })
			}
			readsUntilEnded(t, name+", "+how, response, int64(len(movie))-188)
			if how == "disabled" {
				response, body := getIPTV(t, s.url+"/player_api.php?"+url.Values{"username": {userName}, "password": {password}}.Encode(), nil)
				if response.StatusCode != http.StatusUnauthorized || strings.TrimSpace(string(body)) != `{"user_info":{"auth":0}}` {
					t.Errorf("%s, the sign-in of the disabled account: %d %s", name, response.StatusCode, body)
				}
			}
		}
	}
	alice, userName, password := s.xtreamViewer(t, "lister", nil)
	var movies []struct {
		Name string `json:"name"`
		ID   int64  `json:"stream_id"`
	}
	s.api(t, userName, password, "get_vod_streams", nil, &movies)
	i := slices.IndexFunc(movies, func(m struct {
		Name string `json:"name"`
		ID   int64  `json:"stream_id"`
	}) bool {
		return m.Name == "Zorbel Tide"
	})
	if i < 0 {
		t.Fatalf("movies: %+v", movies)
	}
	versions, err := s.library.Versions(t.Context(), alice, mustXtreamItem(t, s, movies[i].ID))
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions: %+v %v", versions, err)
	}
	seedVersionAnalysis(t, s.testServer, versions[0].ID, int64(len(movie)))
	ends("movie", func(userName, password string) string {
		return fmt.Sprintf("/movie/%s/%s/%d.mkv", userName, password, movies[i].ID)
	})

	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) != 2 {
		t.Fatalf("channels: %+v %v", channels, err)
	}
	seedTSAnalysis(t, s.testServer, alice, channels[0].ID, 360)
	numbers, err := s.library.XtreamNumbers(t.Context(), []accounts.ID{channels[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	ends("channel", func(userName, password string) string {
		return fmt.Sprintf("/live/%s/%s/%d.ts", userName, password, numbers[channels[0].ID])
	})
}

// mustXtreamItem is the item an Xtream number names.
func mustXtreamItem(t *testing.T, s xtreamServer, number int64) accounts.ID {
	t.Helper()
	id, err := s.library.XtreamItemID(t.Context(), number)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// readsUntilEnded reads the rest of response's body slowly, as a player
// does, and closes it: it fails the test when the body does not end
// within 5 seconds, or ends only past far bytes.
func readsUntilEnded(t *testing.T, name string, response *http.Response, far int64) {
	t.Helper()
	defer response.Body.Close()
	ended := make(chan int64, 1)
	go func() {
		var read int64
		buffer := make([]byte, 64<<10)
		for {
			n, err := response.Body.Read(buffer)
			read += int64(n)
			if err != nil {
				ended <- read
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	select {
	case read := <-ended:
		if read >= far {
			t.Errorf("%s: read through, %d bytes", name, read)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("%s: the stream played on", name)
	}
}

// seedVersionAnalysis seeds the analysis of a local version of size
// bytes, H.264 and AAC in Matroska, 720 lines.
func seedVersionAnalysis(t *testing.T, s testServer, version accounts.ID, size int64) {
	t.Helper()
	analysis := media.Analysis{Format: "matroska,webm", Duration: 90 * time.Minute, Bitrate: 2_000_000, Size: size,
		Streams: []media.Stream{
			{Index: 0, Type: "video", Codec: "h264", Profile: "High", Level: 40, Width: 1280, Height: 720, FrameRate: 25, AverageRate: 25,
				PixelFormat: "yuv420p", BitDepth: 8},
			{Index: 1, Type: "audio", Codec: "aac", Default: true, Channels: 2, SampleRate: 48000, ChannelLayout: "stereo"},
		}}
	data, _ := json.Marshal(analysis)
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO media_analyses (version_id, analysis) VALUES ($1, $2)", version, data); err != nil {
		t.Fatal(err)
	}
}
