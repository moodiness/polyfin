package jellyfin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// addonReels is how many movies the fake metadata addon's catalog lists:
// a page and a half of Stremio's.
const addonReels = 150

// addonFileSize is the length of the file the fake stream addon serves of
// every movie and episode: far more than the sockets hold.
const addonFileSize = 64 << 20

// patternFile is a file of size bytes, each the remainder of its offset
// by 251, read without being held whole.
type patternFile struct {
	size, at int64
}

func (f *patternFile) Read(p []byte) (int, error) {
	if f.at >= f.size {
		return 0, io.EOF
	}
	n := min(int64(len(p)), f.size-f.at)
	for i := range n {
		p[i] = byte((f.at + i) % 251)
	}
	f.at += n
	return int(n), nil
}

func (f *patternFile) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		f.at = offset
	case io.SeekCurrent:
		f.at += offset
	case io.SeekEnd:
		f.at = f.size + offset
	}
	return f.at, nil
}

// stremioAddonSetup is a server with a metadata addon of the server's,
// whose catalogs of movies and of series are libraries, and a stream
// addon of the server's that streams an HTTP file of every movie and
// episode; a member may give Stremio apps links, and has one. Each addon
// counts the requests it answered. The catalog's pages carry no rating:
// a listing under parental control looks the ratings up in the
// descriptions, which answer after metaDelay. The library's clock runs
// offset ahead.
type stremioAddonSetup struct {
	testServer
	member accounts.User
	link   string
	// addon is the address of the addon's routes, before the link;
	// metaURL and streamURL those of the fake addons.
	addon, metaURL, streamURL string
	// reels and shows are the libraries of the metadata addon's catalogs.
	reels, shows                  accounts.ID
	catalogs, metas, lists, files atomic.Int32
	metaDelay, offset             atomic.Int64
}

// newStremioAddonSetup starts a stremioAddonSetup whose listings wait for
// every rating they look up, or, with lookupsEnd, until it ends their
// wait (see library.Service.SetRatingWaitEnd).
func newStremioAddonSetup(t *testing.T, lookupsEnd ...func(time.Duration) <-chan time.Time) *stremioAddonSetup {
	t.Helper()
	s := &stremioAddonSetup{testServer: newTestServer(t, 10)}
	if len(lookupsEnd) > 0 {
		s.library.SetRatingWaitEnd(lookupsEnd[0])
	} else {
		s.waitForEveryLookup()
	}
	s.library.SetClock(func() time.Time { return time.Now().Add(time.Duration(s.offset.Load())) })
	movie := func(i int) stremio.Meta {
		meta := stremio.Meta{ID: fmt.Sprintf("tt1%06d", i), Type: "movie", Name: fmt.Sprintf("Reel %03d", i), ReleaseInfo: "2020",
			Released: "2020-04-10T00:00:00.000Z", Runtime: "1h 30min", Genres: []string{"Drama"}}
		// The second reel is unrated: parental control may hide it.
		if i != 1 {
			meta.Extras = &stremio.Extras{Certification: "PG"}
		}
		return meta
	}
	show := stremio.Meta{ID: "tt2000000", Type: "series", Name: "Harbor Watch", ReleaseInfo: "2010-2011", Genres: []string{"Drama"},
		Extras: &stremio.Extras{Certification: "TV-14"},
		Videos: []stremio.Video{
			{ID: "tt2000000:1:1", Title: "First", Season: 1, Episode: 1, Released: "2010-06-16T00:00:00.000Z"},
			{ID: "tt2000000:1:2", Title: "Second", Season: 1, Episode: 2, Released: "2010-06-23T00:00:00.000Z"},
			{ID: "tt2000000:2:1", Title: "Third", Season: 2, Episode: 1, Released: "2011-06-23T00:00:00.000Z"},
		}}
	metadata := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		switch {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "reels", Name: "Reels", Version: "1", Types: []string{"movie", "series"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
				Catalogs: []stremio.Catalog{
					{Type: "movie", ID: "top", Name: "Reels", Extra: []stremio.Extra{{Name: "search"}, {Name: "skip"}}},
					{Type: "series", ID: "shows", Name: "Shows"},
				}})
		case strings.HasPrefix(path, "/catalog/movie/top"):
			s.catalogs.Add(1)
			extra, _ := strings.CutPrefix(strings.TrimSuffix(path, ".json"), "/catalog/movie/top/")
			values, _ := url.ParseQuery(extra)
			var metas []stremio.Meta
			for i := range addonReels {
				if m := movie(i); strings.Contains(m.Name, values.Get("search")) {
					m.Extras = nil
					metas = append(metas, m)
				}
			}
			skip := 0
			_, _ = fmt.Sscan(values.Get("skip"), &skip)
			metas = metas[min(skip, len(metas)):min(skip+100, len(metas))]
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": metas})
		case strings.HasPrefix(path, "/catalog/series/shows"):
			s.catalogs.Add(1)
			preview := show
			preview.Videos = nil
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{preview}})
		case path == "/meta/series/tt2000000.json":
			s.metas.Add(1)
			time.Sleep(time.Duration(s.metaDelay.Load()))
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": show})
		case strings.HasPrefix(path, "/meta/movie/"):
			s.metas.Add(1)
			time.Sleep(time.Duration(s.metaDelay.Load()))
			var i int
			if _, err := fmt.Sscanf(path, "/meta/movie/tt1%06d.json", &i); err != nil || i >= addonReels {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie(i)})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(metadata.Close)
	var streams *httptest.Server
	streams = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.EscapedPath(); {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "files", Name: "Files", Version: "1", Types: []string{"movie", "series"},
				IDPrefixes: []string{"tt"}, Resources: []stremio.Resource{{Name: "stream"}}})
		case strings.HasPrefix(path, "/stream/"):
			s.lists.Add(1)
			id := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".json")
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{
				{Name: "Files\n1080p", URL: streams.URL + "/files/" + url.PathEscape(id) + ".mp4"}}})
		case strings.HasPrefix(path, "/files/"):
			s.files.Add(1)
			http.ServeContent(w, r, "", time.Time{}, &patternFile{size: addonFileSize})
		default:
			http.NotFound(w, r)
		}
	}))
	// Polyfin's sources may still read ahead of a play that ended.
	t.Cleanup(func() {
		streams.CloseClientConnections()
		streams.Close()
	})
	s.metaURL, s.streamURL = metadata.URL, streams.URL
	addon, err := s.addons.Install(t.Context(), addons.Shared(), metadata.URL+"/manifest.json", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.SetLibraries(t.Context(), addons.Shared(), []addons.LibraryChoice{
		{AddonID: addon.ID, CatalogType: "movie", CatalogID: "top"},
		{AddonID: addon.ID, CatalogType: "series", CatalogID: "shows"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.Install(t.Context(), addons.Shared(), streams.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	// A stream's link is checked again at once.
	s.handler.iptvRecheck = 100 * time.Millisecond
	s.setting(t, func(settings *accounts.Settings) { settings.StremioAddon = true })
	s.member = s.user("member", func(c *accounts.UserChanges) { c.StremioAddon = new(true) })
	if _, s.link, err = s.store.CreateAppLink(t.Context(), s.member.ID, accounts.AppLinkStremio, "Phone"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/stremio/", s.handler.StremioAddon())
	mux.Handle("/", s.handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s.addon = server.URL + "/stremio/"
	catalogs, err := s.library.AppCatalogs(t.Context(), s.member)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range catalogs {
		switch c.Name {
		case "Reels":
			s.reels = c.ID
		case "Shows":
			s.shows = c.ID
		}
	}
	if s.reels == (accounts.ID{}) || s.shows == (accounts.ID{}) {
		t.Fatalf("the member's catalogs: %+v", catalogs)
	}
	return s
}

// fetch gets path under the addon of link, decoding a JSON answer into
// into when set, and returns its status and body.
func (s *stremioAddonSetup) fetch(t *testing.T, link, path string, into any) (int, string) {
	t.Helper()
	response, body := getIPTV(t, s.addon+link+"/"+path, nil)
	if into != nil && response.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("%s: %v: %s", path, err, body)
		}
	}
	return response.StatusCode, string(body)
}

// thirdParty reports whether an answer names an address of the fake
// addons.
func (s *stremioAddonSetup) thirdParty(body string) bool {
	return strings.Contains(body, s.metaURL) || strings.Contains(body, s.streamURL)
}

// seedPlayable stores the analysis of an H.264 and AAC file in MP4 for the
// version a play address names: Stremio apps play it as it is.
func (s *stremioAddonSetup) seedPlayable(t *testing.T, address string) {
	t.Helper()
	parts := strings.Split(address, "/")
	probe, err := os.ReadFile(filepath.Join(playbackFixtures, "probes", "h264-aac-mp4.json"))
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := media.Parse(probe)
	if err != nil {
		t.Fatal(err)
	}
	analysis.Remote, analysis.Size = true, addonFileSize
	s.storeAnalysis(t, library.Version{ID: mustID(t, parts[len(parts)-1])}, analysis)
}

// The manifest lists the libraries of the metadata addon's catalogs as
// the member's Jellyfin apps show them, in their order, without those left
// out of My Media, the movies' searched; a page of a catalog is the page
// of its Jellyfin listing, a search the catalog's own; a movie and a series
// are described, the series with its episodes named after its IMDb
// identifier, the images at Polyfin's address.
func TestStremioAddonListsAddonLibraries(t *testing.T) {
	t.Parallel()
	s := newStremioAddonSetup(t)
	var manifest stremio.Manifest
	if status, body := s.fetch(t, s.link, "manifest.json", &manifest); status != http.StatusOK || !strings.HasSuffix(manifest.Logo, "/admin/polyfin.png") {
		t.Fatalf("the manifest: %d %s", status, body)
	}
	reels, shows := stremioCatalogPrefix+s.reels.String(), stremioCatalogPrefix+s.shows.String()
	var catalogs []string
	for _, c := range manifest.Catalogs {
		var extras []string
		for _, e := range c.Extra {
			extras = append(extras, e.Name)
		}
		catalogs = append(catalogs, c.Type+" "+c.ID+" "+c.Name+" "+strings.Join(extras, ","))
	}
	if want := []string{"movie " + reels + " Reels search,skip", "series " + shows + " Shows skip",
		"movie " + stremioSearch + " " + manifest.Name + " search,skip", "series " + stremioSearch + " " + manifest.Name + " search,skip"}; !slices.Equal(catalogs, want) {
		t.Errorf("the catalogs: %v, want %v", catalogs, want)
	}
	// The member's own order, then My Media without the series.
	token := s.signIn("member", "tv")
	names := func() []string {
		t.Helper()
		var arranged stremio.Manifest
		s.fetch(t, s.link, "manifest.json", &arranged)
		var names []string
		for _, c := range arranged.Catalogs {
			if c.ID != stremioSearch {
				names = append(names, c.Name)
			}
		}
		return names
	}
	if status := s.configure(t, "/Users/Configuration", token, map[string]any{
		"OrderedViews": []string{s.shows.String(), s.reels.String()}}); status != http.StatusNoContent {
		t.Fatalf("ordering the views: %d", status)
	}
	if got := names(); !slices.Equal(got, []string{"Shows", "Reels"}) {
		t.Errorf("the catalogs in the member's order: %v", got)
	}
	if status := s.configure(t, "/Users/Configuration", token, map[string]any{
		"OrderedViews": []string{s.shows.String(), s.reels.String()}, "MyMediaExcludes": []string{s.shows.String()}}); status != http.StatusNoContent {
		t.Fatalf("leaving the series out of My Media: %d", status)
	}
	if got := names(); !slices.Equal(got, []string{"Reels"}) {
		t.Errorf("the catalogs without the series: %v", got)
	}

	var page stremioCatalogPage
	if status, body := s.fetch(t, s.link, "catalog/movie/"+reels+".json", &page); status != http.StatusOK || len(page.Metas) != 100 ||
		page.Metas[0].ID != "tt1000000" || page.Metas[99].ID != "tt1000099" || s.thirdParty(body) {
		t.Fatalf("the first page: %d %v", status, metaIDs(page.Metas))
	}
	if !strings.HasPrefix(page.Metas[0].Name, "Reel ") || page.Metas[0].Type != "movie" {
		t.Errorf("a movie listed: %+v", page.Metas[0])
	}
	page = stremioCatalogPage{}
	if status, _ := s.fetch(t, s.link, "catalog/movie/"+reels+"/skip=100.json", &page); status != http.StatusOK ||
		len(page.Metas) != addonReels-100 || page.Metas[0].ID != "tt1000100" {
		t.Errorf("the second page: %d %v", status, metaIDs(page.Metas))
	}
	if status, _ := s.fetch(t, s.link, "catalog/movie/"+reels+"/search=Reel%20007.json", &page); status != http.StatusOK ||
		!slices.Equal(metaIDs(page.Metas), []string{"tt1000007"}) {
		t.Errorf("a search: %d %v", status, metaIDs(page.Metas))
	}
	if status, _ := s.fetch(t, s.link, "catalog/series/"+shows+".json", &page); status != http.StatusOK ||
		!slices.Equal(metaIDs(page.Metas), []string{"tt2000000"}) {
		t.Errorf("the series: %d %v", status, metaIDs(page.Metas))
	}

	var described struct{ Meta stremio.Meta }
	if status, body := s.fetch(t, s.link, "meta/movie/tt1000042.json", &described); status != http.StatusOK || described.Meta.ID != "tt1000042" ||
		described.Meta.Name != "Reel 042" || described.Meta.ReleaseInfo != "2020" || s.thirdParty(body) {
		t.Errorf("a movie's description: %d %s", status, body)
	}
	if status, body := s.fetch(t, s.link, "meta/series/tt2000000.json", &described); status != http.StatusOK || described.Meta.Name != "Harbor Watch" ||
		s.thirdParty(body) {
		t.Fatalf("the series' description: %d %s", status, body)
	}
	var videos []string
	for _, video := range described.Meta.Videos {
		videos = append(videos, fmt.Sprintf("%s %d %d %s", video.ID, video.Season, video.Episode, video.Title))
	}
	if want := []string{"tt2000000:1:1 1 1 First", "tt2000000:1:2 1 2 Second", "tt2000000:2:1 2 1 Third"}; !slices.Equal(videos, want) {
		t.Errorf("the series' episodes: %v, want %v", videos, want)
	}
	if status, _ := s.fetch(t, s.link, "meta/movie/tt9999999.json", nil); status != http.StatusNotFound {
		t.Errorf("a movie no addon describes: %d", status)
	}
}

// A movie's and an episode's streams are those of the stream addon, at
// Polyfin's address under the link, never the addon's; a stream plays
// relayed from Polyfin, with byte ranges, without the stream addon asked
// for its streams again, also once the list it was found in is stale.
func TestStremioAddonStreamsAddonVersions(t *testing.T) {
	t.Parallel()
	s := newStremioAddonSetup(t)
	var streams stremioStreamList
	status, body := s.fetch(t, s.link, "stream/movie/tt1000003.json", &streams)
	if status != http.StatusOK || len(streams.Streams) != 1 || !strings.HasPrefix(streams.Streams[0].URL, s.addon+s.link+"/play/") ||
		s.thirdParty(body) {
		t.Fatalf("the movie's streams: %d %s", status, body)
	}
	if description := streams.Streams[0].Description; !strings.Contains(description, "1080p") {
		t.Errorf("the stream's description: %q", description)
	}
	movie := streams.Streams[0].URL
	status, body = s.fetch(t, s.link, "stream/series/tt2000000:1:2.json", &streams)
	if status != http.StatusOK || len(streams.Streams) != 1 || !strings.HasPrefix(streams.Streams[0].URL, s.addon+s.link+"/play/") ||
		s.thirdParty(body) {
		t.Fatalf("the episode's streams: %d %s", status, body)
	}
	if status, _ := s.fetch(t, s.link, "stream/series/tt2000000:3:1.json", &streams); status != http.StatusOK || len(streams.Streams) != 0 {
		t.Errorf("the streams of an episode the series lacks: %d %+v", status, streams.Streams)
	}

	s.seedPlayable(t, movie)
	asked := s.lists.Load()
	played := func(when string) {
		t.Helper()
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, movie, nil)
		request.Header.Set("Range", "bytes=1000-1099")
		response, err := testClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(response.Body)
		response.Body.Close()
		want := make([]byte, 100)
		_, _ = (&patternFile{size: addonFileSize, at: 1000}).Read(want)
		if response.StatusCode != http.StatusPartialContent || string(got) != string(want) ||
			response.Header.Get("Content-Range") != fmt.Sprintf("bytes 1000-1099/%d", addonFileSize) {
			t.Errorf("a range of the movie's file %s: %d %v % x", when, response.StatusCode, response.Header, got[:min(len(got), 8)])
		}
		if n := s.lists.Load(); n != asked {
			t.Errorf("the play %s asked the stream addon %d more times", when, n-asked)
		}
	}
	played("at once")
	if n := s.files.Load(); n == 0 {
		t.Error("the file was not relayed from the stream addon")
	}
	// Past Version lists' life (10 minutes), the version remembered still
	// plays as it was listed.
	s.offset.Store(int64(11 * time.Minute))
	played("once the list is stale")
}

// Parental control leaves out of the catalogs, the descriptions and the
// streams the addon's titles it hides in Jellyfin apps; a title the user
// hid leaves the catalog and still opens by its IMDb identifier; a user
// who does not use the server's addons gets none of their libraries,
// titles or streams.
func TestStremioAddonKeepsToTheUsersAddonRules(t *testing.T) {
	t.Parallel()
	s := newStremioAddonSetup(t)
	reels := stremioCatalogPrefix + s.reels.String()
	var streams stremioStreamList
	if status, _ := s.fetch(t, s.link, "meta/movie/tt1000001.json", nil); status != http.StatusOK {
		t.Fatalf("the unrated movie: %d", status)
	}
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{BlockUnrated: []string{"Movie"}} })
	var page stremioCatalogPage
	if s.fetch(t, s.link, "catalog/movie/"+reels+".json", &page); len(page.Metas) != 100 || slices.Contains(metaIDs(page.Metas), "tt1000001") {
		t.Errorf("the movies under parental control: %v", metaIDs(page.Metas))
	}
	if status, _ := s.fetch(t, s.link, "meta/movie/tt1000001.json", nil); status != http.StatusNotFound {
		t.Errorf("the unrated movie under parental control: %d", status)
	}
	if status, _ := s.fetch(t, s.link, "stream/movie/tt1000001.json", &streams); status != http.StatusOK || len(streams.Streams) != 0 {
		t.Errorf("the unrated movie's streams under parental control: %d %+v", status, streams.Streams)
	}
	if s.fetch(t, s.link, "stream/movie/tt1000002.json", &streams); len(streams.Streams) != 1 {
		t.Errorf("a rated movie's streams under parental control: %+v", streams.Streams)
	}

	hidden, err := s.library.AppTitlesByIMDb(t.Context(), s.member, library.KindMovie, "tt1000002")
	if err != nil || len(hidden) != 1 {
		t.Fatalf("the rated movie: %+v %v", hidden, err)
	}
	if err := userdata.New(s.pool).Hide(t.Context(), s.member.ID, hidden[0].ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if s.fetch(t, s.link, "catalog/movie/"+reels+".json", &page); len(page.Metas) != 100 || slices.Contains(metaIDs(page.Metas), "tt1000002") {
		t.Errorf("the movies with one hidden: %v", metaIDs(page.Metas))
	}
	if status, _ := s.fetch(t, s.link, "meta/movie/tt1000002.json", nil); status != http.StatusOK {
		t.Errorf("the hidden movie by its IMDb identifier: %d", status)
	}
	if s.fetch(t, s.link, "stream/movie/tt1000002.json", &streams); len(streams.Streams) != 1 {
		t.Errorf("the hidden movie's streams: %+v", streams.Streams)
	}

	loner := s.user("loner", func(c *accounts.UserChanges) { c.StremioAddon, c.UseSharedAddons = new(true), new(false) })
	_, link, err := s.store.CreateAppLink(t.Context(), loner.ID, accounts.AppLinkStremio, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	var manifest stremio.Manifest
	if status, _ := s.fetch(t, link, "manifest.json", &manifest); status != http.StatusOK || len(manifest.Catalogs) != 0 {
		t.Errorf("the manifest without the server's addons: %d %+v", status, manifest.Catalogs)
	}
	if status, _ := s.fetch(t, link, "catalog/movie/"+reels+".json", nil); status != http.StatusNotFound {
		t.Errorf("the server's catalog without its addons: %d", status)
	}
	asked := s.lists.Load()
	if status, _ := s.fetch(t, link, "meta/movie/tt1000002.json", nil); status != http.StatusNotFound {
		t.Errorf("a movie without the server's addons: %d", status)
	}
	if status, _ := s.fetch(t, link, "stream/movie/tt1000002.json", &streams); status != http.StatusOK || len(streams.Streams) != 0 {
		t.Errorf("a movie's streams without the server's addons: %d %+v", status, streams.Streams)
	}
	if n := s.lists.Load(); n != asked {
		t.Errorf("the server's stream addon was asked %d times for the user", n-asked)
	}
}

// Under parental control, a page of an addon's catalog whose pages carry
// no rating stays full until the catalog ends: it waits for the ratings
// it looks up, though a listing's own wait for them ends at once.
func TestStremioAddonPagesStayFullUnderParentalControl(t *testing.T) {
	t.Parallel()
	s := newStremioAddonSetup(t, func(time.Duration) <-chan time.Time {
		ended := make(chan time.Time)
		close(ended)
		return ended
	})
	s.metaDelay.Store(int64(20 * time.Millisecond))
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{BlockUnrated: []string{"Movie"}} })
	reels := stremioCatalogPrefix + s.reels.String()
	var first, second stremioCatalogPage
	if status, _ := s.fetch(t, s.link, "catalog/movie/"+reels+".json", &first); status != http.StatusOK || len(first.Metas) != 100 ||
		slices.Contains(metaIDs(first.Metas), "tt1000001") {
		t.Fatalf("the first page under parental control: %d %d titles", status, len(first.Metas))
	}
	if status, _ := s.fetch(t, s.link, "catalog/movie/"+reels+"/skip=100.json", &second); status != http.StatusOK ||
		len(second.Metas) != addonReels-101 || second.Metas[0].ID != "tt1000101" {
		t.Errorf("the second page under parental control: %d %v", status, metaIDs(second.Metas))
	}
}

// A revoked link ends the play of a stream addon's version within a
// recheck, however much of the file the sockets could hold.
func TestStremioAddonPlaysEndOnceRevoked(t *testing.T) {
	t.Parallel()
	s := newStremioAddonSetup(t)
	var streams stremioStreamList
	if s.fetch(t, s.link, "stream/movie/tt1000005.json", &streams); len(streams.Streams) != 1 {
		t.Fatalf("the movie's streams: %+v", streams.Streams)
	}
	s.seedPlayable(t, streams.Streams[0].URL)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, streams.Streams[0].URL, nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	read, err := io.CopyN(io.Discard, response.Body, 1<<20)
	if response.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("the file: %d %v", response.StatusCode, err)
	}
	links, err := s.store.AppLinks(t.Context(), s.member.ID, accounts.AppLinkStremio)
	if err != nil || len(links) != 1 {
		t.Fatalf("links: %+v %v", links, err)
	}
	if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkStremio, &s.member.ID); err != nil {
		t.Fatal(err)
	}
	if status := stremioStatus(t, streams.Streams[0].URL); status != http.StatusUnauthorized {
		t.Errorf("the play of a revoked link: %d", status)
	}
	// Read at a pace, as a player does, the whole file taking longer than
	// the wait: the body ends within it, once the sockets are drained.
	ended := make(chan int64, 1)
	go func() {
		rest := int64(0)
		chunk := make([]byte, 64<<10)
		for {
			n, err := io.ReadFull(response.Body, chunk)
			rest += int64(n)
			if err != nil {
				ended <- rest
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	select {
	case rest := <-ended:
		if read+rest >= addonFileSize {
			t.Errorf("the file of a revoked link played to its end: %d bytes", read+rest)
		}
	case <-time.After(5 * time.Second):
		t.Error("the play of a revoked link went on")
	}
}
