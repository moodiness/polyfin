package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/audiosegments"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/source"
	"github.com/moodiness/polyfin/internal/stremio"
)

// streamedSeries serves, from a catalog addon of its own, a series whose
// one season of count episodes streams the files e1.mkv, e2.mkv… of dir
// from publicSource, which the server it returns the host of answers for.
func streamedSeries(t *testing.T, dir string, count int) (manifest, host string) {
	t.Helper()
	show := stremio.Meta{ID: "tt0200", Type: "series", Name: "Streamed", ReleaseInfo: "2020", Runtime: "4min"}
	for n := 1; n <= count; n++ {
		show.Videos = append(show.Videos, stremio.Video{ID: fmt.Sprintf("tt0200:1:%d", n), Title: fmt.Sprintf("Episode %d", n),
			Season: 1, Episode: stremio.Number(n), Released: fmt.Sprintf("2020-01-%02dT00:00:00.000Z", n), Runtime: "4min"})
	}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "streamed", Name: "Streamed", Version: "1", Types: []string{"series"},
				IDPrefixes: []string{"tt0200"}, Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}},
				Catalogs: []stremio.Catalog{{Type: "series", ID: "streamed", Name: "Streamed"}}})
		case strings.HasPrefix(path, "/catalog/series/streamed"):
			preview := show
			preview.Videos = nil
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{preview}})
		case path == "/meta/series/tt0200.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": show})
		case strings.HasPrefix(path, "/stream/series/tt0200:1:"):
			number := strings.TrimSuffix(strings.TrimPrefix(path, "/stream/series/tt0200:1:"), ".json")
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{
				{Name: "1080p", URL: "http://" + publicSource + "/files/e" + number + ".mkv"}}})
		case strings.HasPrefix(path, "/files/"):
			http.ServeFile(w, r, filepath.Join(dir, filepath.Base(path)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json", strings.TrimPrefix(server.URL, "http://")
}

// noLocalFiles stands for local folders that hold no episode.
type noLocalFiles struct{}

func (noLocalFiles) EpisodeFile(context.Context, string) (localfiles.EpisodeFile, bool, error) {
	return localfiles.EpisodeFile{}, false, nil
}

func (noLocalFiles) SeasonFiles(context.Context, localfiles.EpisodeFile) ([]localfiles.EpisodeFile, error) {
	return nil, nil
}

// Near the end of each episode of an addon's season the databases do not
// know, the opening of the next one is read ahead into the source cache
// and compared with the season's: once three episodes agree on their
// 40-second intro, the next episode has it, to the second, before it ever
// plays, and so do those before it.
func TestTheNextStreamedEpisodeHasItsIntroBeforeItPlays(t *testing.T) {
	t.Parallel()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	dir := t.TempDir()
	intro := filepath.Join(t.TempDir(), "intro.wav")
	ffmpegRun(t, ffmpeg, "-f", "lavfi", "-i",
		"aevalsrc='0.3*sin(2*PI*t*(330+110*floor(mod(t*2,5))))+0.2*sin(2*PI*t*(523+130*floor(mod(t*3,4))))':s=22050:d=40",
		"-f", "lavfi", "-i", "anoisesrc=color=pink:seed=7:a=0.1:d=40:r=22050",
		"-filter_complex", "[0][1]amix=inputs=2:normalize=0", intro)
	starts := []time.Duration{4 * time.Second, 11500 * time.Millisecond, 18750 * time.Millisecond, 8 * time.Second}
	for i, at := range starts {
		introEpisode(t, ffmpeg, filepath.Join(dir, fmt.Sprintf("e%d.mkv", i+1)), intro, at, i+1, "")
	}
	manifest, host := streamedSeries(t, dir, len(starts))
	s := newServerReaching(t, 10, ffprobe, func(o source.Opener) source.Opener { return reachedAt{Opener: o, local: host} },
		func(o *Options, pool *pgxpool.Pool) {
			o.AudioSegments = audiosegments.New(audiosegments.Options{DB: pool, FFmpeg: ffmpeg, FFprobe: ffprobe, Files: noLocalFiles{},
				Settings: o.Accounts.Settings, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			t.Cleanup(o.AudioSegments.Close)
		})
	t.Cleanup(func() { s.settle(t) })
	s.setting(t, func(settings *accounts.Settings) { settings.PrepareAhead = true })
	addon, err := s.addons.Install(t.Context(), addons.Shared(), manifest, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.SetLibraries(t.Context(), addons.Shared(), []addons.LibraryChoice{
		{AddonID: addon.ID, CatalogType: "series", CatalogID: "streamed"}}); err != nil {
		t.Fatal(err)
	}
	member := s.user("member", nil)
	token := s.signIn("member", "tv")
	var views, shows, list QueryResult
	s.get(t, "/UserViews", token, &views)
	libraries := libraryViews(views.Items)
	if len(libraries) != 1 || s.get(t, "/Items?ParentId="+libraries[0].Id, token, &shows) != http.StatusOK || len(shows.Items) != 1 {
		t.Fatalf("views %+v, shows %+v", views.Items, shows.Items)
	}
	s.get(t, "/Shows/"+shows.Items[0].Id+"/Episodes?UserId="+member.ID.String(), token, &list)
	if len(list.Items) != len(starts) {
		t.Fatalf("episodes: %+v", list.Items)
	}
	intros := func(episode string) []span {
		t.Helper()
		var result MediaSegmentDtoQueryResult
		s.get(t, "/MediaSegments/"+episode+"?includeSegmentTypes=Intro", token, &result)
		return spans(result)
	}

	// Each of the first three episodes plays to near its end.
	for _, episode := range list.Items[:3] {
		status, data := s.call(http.MethodPost, "/Items/"+episode.Id+"/PlaybackInfo", app("tv", token), map[string]any{"UserId": member.ID.String()})
		var info playbackInfoResponse
		if err := json.Unmarshal(data, &info); status != http.StatusOK || err != nil || len(info.MediaSources) != 1 {
			t.Fatalf("PlaybackInfo: %d %s, logged %v", status, data, s.warnings.logged())
		}
		if status, data := s.call(http.MethodPost, "/Sessions/Playing/Progress", app("tv", token), map[string]any{
			"ItemId": episode.Id, "MediaSourceId": info.MediaSources[0].Id, "PositionTicks": int64(230 * time.Second / 100)}); status != http.StatusNoContent {
			t.Fatalf("progress: %d %s", status, data)
		}
		s.settle(t)
	}
	last := list.Items[3].Id
	deadline := time.Now().Add(2 * time.Minute)
	for len(intros(last)) == 0 && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	for i, episode := range list.Items[1:] {
		if got := intros(episode.Id); !near(got, starts[i+1], starts[i+1]+40*time.Second) {
			t.Errorf("episode %d: intro %+v, want from %v", i+2, got, starts[i+1])
		}
	}
}
