package jellyfin

import (
	"errors"
	"net/url"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/watchlist"
)

func TestRequestCheckCatalogAndEpisodeRange(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestServer(t, 10)
	a := newWaitingAddon(t)
	installed, err := s.addons.Install(ctx, addons.Shared(), a.url, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.SetLibraries(ctx, addons.Shared(), []addons.LibraryChoice{
		{AddonID: installed.ID, CatalogType: "movie", CatalogID: "top"},
		{AddonID: installed.ID, CatalogType: "series", CatalogID: "shows"},
	}); err != nil {
		t.Fatal(err)
	}
	member := s.user("member", nil)
	child := s.user("child", func(c *accounts.UserChanges) {
		c.Parental = &accounts.ParentalControl{MaxRating: new(10)}
		c.QualityGroup = new(1080)
	})
	token := s.signIn("member", "tv")
	views := s.viewIDs(t, token)
	ids := map[string]string{}
	for _, v := range []string{"Top", "Shows"} {
		var page QueryResult
		s.get(t, "/Items?ParentId="+views[v], token, &page)
		for _, item := range page.Items {
			ids[item.Name] = item.Id
		}
	}
	stream := func(name string) stremio.Stream {
		return stremio.Stream{Name: "Waiting\n" + name, URL: "http://127.0.0.1:9/" + url.PathEscape(name) + ".mkv"}
	}
	a.setStreams("tt7001", stream("Open.Door.2160p.ENG.HDR"), stream("Open.Door.1080p.VFF.HDR"))
	a.setStreams("tt7003", stream("Tall.Tale.2160p.VFQ.HDR"))
	a.setStreams("tt7005:1:1", stream("Start.1080p.VFF"))
	want := accounts.RequestMatch{ItemID: ids["Open Door"], AudioLanguage: "fr", MinHeight: 2160, HDR: true}
	req, err := s.store.RequestFromCatalog(ctx, member, want, s.handler.FindRequest)
	if err != nil || req.Title != "Open Door" || req.Check.State != accounts.RequestMissing || req.Status != "pending" {
		t.Fatalf("combined separate files: %+v %+v %v", req, req.Check, err)
	}
	want.ItemID = ids["Tall Tale"]
	req, err = s.store.RequestFromCatalog(ctx, member, want, s.handler.FindRequest)
	if err != nil || req.Status != "fulfilled" {
		t.Fatalf("already available: %+v %+v %v", req, req.Check, err)
	}
	open, _, err := s.store.ContentRequests(ctx, nil, false, 0)
	if err != nil || len(open) != 1 || open[0].Title != "Open Door" {
		t.Fatalf("admin queue: %+v %v", open, err)
	}
	_, check, err := s.handler.FindRequest(ctx, child, want)
	if err != nil || check.State != accounts.RequestMissing {
		t.Fatalf("quality group: %+v %v", check, err)
	}
	want.ItemID = ids["Grim Night"]
	if _, _, err = s.handler.FindRequest(ctx, child, want); !errors.Is(err, accounts.ErrInvalidRequest) || a.requests("tt7002") != 0 {
		t.Fatalf("parental control: %v", err)
	}
	want.ItemID = ids["Far Off"]
	if _, check, err = s.handler.FindRequest(ctx, member, want); err != nil || check.State != accounts.RequestMissing || a.requests("tt7004") != 0 {
		t.Fatalf("unreleased: %+v %v", check, err)
	}
	season := accounts.RequestMatch{ItemID: ids["Slow Show"], Season: 1, First: 1, Last: 3, AudioLanguage: "fr-FR", MinHeight: 1080}
	if _, check, err = s.handler.findRequest(ctx, member, season, 0); err != nil || check.State != accounts.RequestUnknown {
		t.Fatalf("short check must stay open: %+v %v", check, err)
	}
	_, check, err = s.handler.RecheckRequest(ctx, member, season)
	if err != nil || check.State != accounts.RequestMissing || !slices.Equal(check.Waiting, []int{2, 3}) {
		t.Fatalf("missing episodes: %+v %v", check, err)
	}
	season.Last = 1
	if _, check, err = s.handler.FindRequest(ctx, member, season); err != nil || check.State != accounts.RequestAvailable || a.requests("tt7005:1:1") != 1 {
		t.Fatalf("single episode and cache: %+v %v, %d calls", check, err, a.requests("tt7005:1:1"))
	}
}

func TestRequestCheckEvidence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		label, audio, subtitles string
		want                    watchlist.Found
	}{
		{"film.VFF", "fr", "", watchlist.Available},
		{"film.TRUEFRENCH", "fr-FR", "", watchlist.Available},
		{"film.VFQ", "fr-FR", "", watchlist.Missing},
		{"film.VFQ", "fr-CA", "", watchlist.Available},
		{"film.FRENCH", "fr-CA", "", watchlist.Unknown},
		{"film.MULTI", "ja", "", watchlist.Unknown},
		{"film.MULTI.ENG", "ja", "", watchlist.Unknown},
		{"film.VOSTFR", "original", "fr", watchlist.Available},
		{"film.VF", "original", "fr", watchlist.Missing},
		{"film.VOSE", "original", "es", watchlist.Available},
		{"film.VOSTDE", "original", "de", watchlist.Available},
		{"film.ENG.Sub.ITA", "en", "it", watchlist.Available},
		{"film.ENG.Sub.ITA", "it", "", watchlist.Missing},
		{"film.JPN.Sub.ENG", "ja", "de", watchlist.Unknown},
		{"film.ENG.Sub.ITA.Forced", "", "it", watchlist.Unknown},
		{"film.Latino", "es-419", "", watchlist.Available},
		{"film.Latino", "es-ES", "", watchlist.Missing},
		{"film.Castellano", "es", "", watchlist.Available},
		{"film.PTBR", "pt-BR", "", watchlist.Available},
		{"film.PTBR", "pt-PT", "", watchlist.Missing},
	} {
		m := versionMatch{original: []string{"eng"}, want: accounts.RequestMatch{AudioLanguage: tc.audio, SubtitleLanguage: tc.subtitles}}
		v := library.Version{Labels: library.ReadLabels("film", tc.label)}
		if got := m.version(v, factsFromAnalyses(v, nil), nil); got != tc.want {
			t.Errorf("%s %s/%s: %v, want %v", tc.label, tc.audio, tc.subtitles, got, tc.want)
		}
	}
	m := versionMatch{original: []string{"eng"}, want: accounts.RequestMatch{AudioLanguage: "original", SubtitleLanguage: "fr"}}
	v := library.Version{LocalFolder: true, Labels: library.ReadLabels("Movie", "Movie.VFF.2160p")}
	known := []media.Analysis{{Streams: []media.Stream{{Type: "audio", Language: "en"}, {Type: "video", Height: 1080}, {Type: "subtitle", Language: "fr-CA", Forced: true}}}}
	f := factsFromAnalyses(v, known)
	if m.version(v, f, known) != watchlist.Missing {
		t.Fatal("forced subtitles are incomplete")
	}
	known[0].Streams[2].Forced = false
	if m.version(v, f, known) != watchlist.Available {
		t.Fatal("original audio with full French subtitles")
	}
	m.want = accounts.RequestMatch{AudioLanguage: "fr", MinHeight: 2160}
	if m.version(v, f, known) != watchlist.Missing {
		t.Fatal("label overrode real tracks")
	}
	m.want = accounts.RequestMatch{}
	v = library.Version{URL: "https://media.example.org/stream", Origin: library.Origin{Addon: accounts.ID{1}}}
	m.history = map[plays.SourceKey]plays.SourceStats{sourceKey(v): {Samples: 3, Failures: 2}}
	if m.version(v, f, nil) != watchlist.Unknown {
		t.Fatal("repeatedly failing source")
	}
	v.URL = "https://other.example.org/stream"
	if m.version(v, f, nil) != watchlist.Available {
		t.Fatal("independent source")
	}
	v.Cached = new(false)
	if m.version(v, f, nil) != watchlist.Missing {
		t.Fatal("uncached file")
	}
}

func TestRequestCheckAudioAndSubtitleTracks(t *testing.T) {
	t.Parallel()
	v := library.Version{Labels: library.ReadLabels("Movie", "Movie.VOSTFR")}
	known := []media.Analysis{{Streams: []media.Stream{{Type: "audio", Language: "es-MX"}, {Type: "subtitle", Language: "deu"}}}}
	f := factsFromAnalyses(v, known)
	m := versionMatch{original: []string{"ita", "spa"}, want: accounts.RequestMatch{AudioLanguage: "es-419", SubtitleLanguage: "de"}}
	if m.version(v, f, known) != watchlist.Available {
		t.Fatal("Mexican audio and German subtitles")
	}
	m.want.SubtitleLanguage = "fr"
	if m.version(v, f, known) != watchlist.Missing {
		t.Fatal("label overrode actual subtitles")
	}
	m.want.SubtitleLanguage = "ar"
	v.Subtitles = []library.ExternalSubtitle{{Language: "ara", Forced: true}}
	if m.version(v, f, known) != watchlist.Missing {
		t.Fatal("forced sidecar")
	}
	v.Subtitles[0].Forced = false
	if m.version(v, f, known) != watchlist.Available {
		t.Fatal("full Arabic sidecar")
	}
	m.want.AudioLanguage = "original"
	if m.version(v, f, known) != watchlist.Available {
		t.Fatal("one of the original languages")
	}
	m.original = nil
	if m.version(v, f, known) != watchlist.Unknown {
		t.Fatal("unknown original language")
	}
	m.want.AudioLanguage = ""
	if m.version(v, f, known) != watchlist.Available {
		t.Fatal("subtitles alone do not require specific audio")
	}
}
