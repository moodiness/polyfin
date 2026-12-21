package jellyfin

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/speech"
	"github.com/moodiness/polyfin/internal/testspeech"
	"github.com/moodiness/polyfin/internal/transcribe"
)

// speechAddon offers one movie in two versions, both the speaking file at
// path: the first named by its link alone, of the size sizeA announces,
// listed while listA holds; the second named as a file. It offers a
// German subtitle for the movie.
func speechAddon(t *testing.T, path string, sizeA *atomic.Int64, listA *atomic.Bool) string {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var server *httptest.Server
	movie := stremioMovie("tt1000", "Movie")
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch p := r.URL.EscapedPath(); {
		case p == "/manifest.json":
			answer(map[string]any{"id": "speaking", "name": "Speaking", "version": "1", "types": []string{"movie"},
				"idPrefixes": []string{"tt"}, "resources": []string{"catalog", "meta", "stream", "subtitles"},
				"catalogs": []map[string]string{{"type": "movie", "id": "top", "name": "Top"}}})
		case strings.HasPrefix(p, "/catalog/movie/top"):
			answer(map[string]any{"metas": []any{movie}})
		case p == "/meta/movie/tt1000.json":
			answer(map[string]any{"meta": movie})
		case p == "/stream/movie/tt1000.json":
			streams := []map[string]any{{"name": "Source B", "url": server.URL + "/files/b.mkv",
				"behaviorHints": map[string]any{"filename": "Movie.B.mkv", "videoSize": info.Size()}}}
			if listA.Load() {
				streams = append([]map[string]any{{"name": "Source A", "url": server.URL + "/files/a.mkv",
					"behaviorHints": map[string]any{"videoSize": sizeA.Load()}}}, streams...)
			}
			answer(map[string]any{"streams": streams})
		case p == "/subtitles/movie/tt1000.json":
			answer(map[string]any{"subtitles": []map[string]string{{"id": "de-1", "url": server.URL + "/files/movie.de.srt", "lang": "ger"}}})
		case p == "/files/movie.de.srt":
			_, _ = fmt.Fprint(w, "1\r\n00:00:01,000 --> 00:00:04,000\r\nHallo\r\n")
		case p == "/files/a.mkv", p == "/files/b.mkv":
			http.ServeFile(w, r, path)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

func stremioMovie(id, name string) map[string]any {
	return map[string]any{"id": id, "type": "movie", "name": name, "year": "2008",
		"released": "2008-04-10T00:00:00.000Z", "genres": []string{"Drama"}}
}

// fakeSpeechEndpoint answers transcriptions to the key sk-test with two
// segments, whatever it hears, and counts them.
type fakeSpeechEndpoint struct {
	*httptest.Server
	requests atomic.Int32
}

func newFakeSpeechEndpoint(t *testing.T) *fakeSpeechEndpoint {
	t.Helper()
	f := &fakeSpeechEndpoint{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, `{"error":{"message":"refused"}}`, http.StatusUnauthorized)
			return
		}
		if file, _, err := r.FormFile("file"); err != nil || r.FormValue("language") != "en" {
			http.Error(w, "no audio, or not in English", http.StatusBadRequest)
			return
		} else {
			_ = file.Close()
		}
		f.requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"text":"The train leaves at noon. Take the blue line.","segments":[`+
			`{"start":2.0,"end":4.0,"text":" The train leaves at noon."},{"start":9.0,"end":12.0,"text":" Take the blue line."}]}`)
	}))
	t.Cleanup(f.Close)
	return f
}

// speechSetup is a server whose speech recognition endpoint is a fake one,
// with the movie of speechAddon.
type speechSetup struct {
	testServer
	speech   *transcribe.Service
	endpoint *fakeSpeechEndpoint
	movie    string
	a, b     library.Version
	// first is the version listed first, whose media source is named
	// after the movie.
	first      accounts.ID
	sizeA      *atomic.Int64
	listA      *atomic.Bool
	alex       accounts.User
	alexToken  string
	removedMu  *sync.Mutex
	removedFor *[]accounts.ID
}

func newSpeechSetup(t *testing.T) speechSetup {
	t.Helper()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	path := filepath.Join(t.TempDir(), "version.mkv")
	spans := []speech.Span{{Start: 2 * time.Second, End: 4 * time.Second}, {Start: 9 * time.Second, End: 12 * time.Second}}
	if err := os.WriteFile(path, testspeech.Version(t, ffmpeg, spans, 20*time.Second, false), 0o600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	sizeA, listA := &atomic.Int64{}, &atomic.Bool{}
	sizeA.Store(info.Size())
	listA.Store(true)
	var service *transcribe.Service
	s := newProbingServer(t, 10, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), func(o *Options, pool *pgxpool.Pool) {
		service = transcribe.New(transcribe.Options{DB: pool, Settings: o.Accounts.Settings, FFmpeg: ffmpeg, Users: o.Accounts,
			Versions: o.Library, Audio: o.Playback, Logger: slog.New(slog.DiscardHandler)})
		o.Speech = service
	})
	sp := speechSetup{testServer: s, speech: service, endpoint: newFakeSpeechEndpoint(t), sizeA: sizeA, listA: listA,
		removedMu: &sync.Mutex{}, removedFor: &[]accounts.ID{}}
	service.OnRemoved(func(item accounts.ID) {
		s.handler.ForgetSubtitles(item)
		sp.removedMu.Lock()
		*sp.removedFor = append(*sp.removedFor, item)
		sp.removedMu.Unlock()
	})
	if err := service.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	s.setting(t, func(settings *accounts.Settings) { settings.SpeechURL, settings.SpeechKey = sp.endpoint.URL, "sk-test" })
	if _, err := s.addons.Install(t.Context(), addons.Shared(), speechAddon(t, path, sizeA, listA), false); err != nil {
		t.Fatal(err)
	}
	sp.alex = s.user("alex", func(c *accounts.UserChanges) { c.SpeechSubtitles = new(true) })
	sp.alexToken = s.signIn("alex", "tv")
	var views, page QueryResult
	s.get(t, "/UserViews", sp.alexToken, &views)
	s.get(t, "/Items?ParentId="+views.Items[0].Id, sp.alexToken, &page)
	if len(page.Items) != 1 {
		t.Fatalf("the library: %+v", page.Items)
	}
	sp.movie = page.Items[0].Id
	sp.listVersions(t)
	return sp
}

// listVersions asks the addon for the movie's versions again.
func (sp *speechSetup) listVersions(t *testing.T) {
	t.Helper()
	if _, err := sp.library.ForgetVersionLists(t.Context()); err != nil {
		t.Fatal(err)
	}
	id, _ := accounts.ParseID(sp.movie)
	versions, err := sp.library.Versions(t.Context(), sp.alex, id)
	if err != nil {
		t.Fatal(err)
	}
	sp.first = versions[0].ID
	for _, version := range versions {
		switch {
		case strings.HasSuffix(version.URL, "/a.mkv"):
			sp.a = version
		case strings.HasSuffix(version.URL, "/b.mkv"):
			sp.b = version
		}
	}
}

// entry is the search's entry made by speech recognition, for the version
// opened as opened, in language, if it has one.
func (sp speechSetup) entry(t *testing.T, token, opened, language string) (RemoteSubtitleInfo, bool) {
	t.Helper()
	var results []RemoteSubtitleInfo
	if status := sp.get(t, "/Items/"+opened+"/RemoteSearch/Subtitles/"+language, token, &results); status != http.StatusOK {
		t.Fatalf("search %s: %d", language, status)
	}
	i := slices.IndexFunc(results, func(r RemoteSubtitleInfo) bool { return r.ProviderName == "Polyfin" })
	if i < 0 {
		return RemoteSubtitleInfo{}, false
	}
	return results[i], true
}

// speechStream finds, in a PlaybackInfo of the movie for token, the
// subtitle made by speech recognition each version lists, by version.
func (sp speechSetup) speechStreams(t *testing.T, token string) map[string]playback.MediaStream {
	t.Helper()
	answer := sp.playbackInfo(t, "tv", token, sp.movie, nil)
	found := map[string]playback.MediaStream{}
	for _, source := range answer.MediaSources {
		for _, stream := range source.MediaStreams {
			if stream.IsExternal && stream.Title == "Made by speech recognition" {
				if _, twice := found[source.Id]; twice {
					t.Errorf("version %s lists two subtitles made by speech recognition", source.Id)
				}
				found[source.Id] = stream
			}
		}
	}
	return found
}

func (sp speechSetup) removed() []accounts.ID {
	sp.removedMu.Lock()
	defer sp.removedMu.Unlock()
	return slices.Clone(*sp.removedFor)
}

// The subtitle search offers, to a user allowed, for a version without
// subtitles in the language searched, a subtitle Polyfin makes by speech
// recognition. Downloading it asks for it; once made, it is served, as
// SubRip by the search's file, and among the streams of its version alone
// in every format apps ask for.
func TestASubtitleMadeBySpeechRecognitionFromTheSearch(t *testing.T) {
	t.Parallel()
	sp := newSpeechSetup(t)
	ctx := t.Context()
	a, b := sp.a.ID.String(), sp.b.ID.String()
	entry, ok := sp.entry(t, sp.alexToken, a, "en")
	if !ok || entry.Id != sp.movie+a+"eng" || entry.Name != "Made by speech recognition" || entry.ThreeLetterISOLanguageName != "eng" ||
		entry.Format != "srt" || !entry.IsHashMatch {
		t.Fatalf("the entry: %+v %v", entry, ok)
	}
	if perfect, ok := sp.entry(t, sp.alexToken, a, "eng?isPerfectMatch=true"); !ok || perfect.Id != entry.Id {
		t.Errorf("among perfect matches: %+v %v", perfect, ok)
	}
	if first, ok := sp.entry(t, sp.alexToken, sp.movie, "fre"); !ok || !strings.HasPrefix(first.Id, sp.movie) || !strings.HasSuffix(first.Id, "fre") {
		t.Errorf("the title's first version: %+v %v", first, ok)
	}

	sp.user("sam", nil)
	samToken := sp.signIn("sam", "phone")
	download := func(token, id string) int {
		t.Helper()
		status, _ := sp.call(http.MethodPost, "/Items/"+sp.movie+"/RemoteSearch/Subtitles/"+id, app("tv", token), nil)
		return status
	}
	if status := download(samToken, entry.Id); status != http.StatusForbidden {
		t.Errorf("a download without the permission: %d", status)
	}
	if status := download(sp.alexToken, sp.movie+a+"xyz"); status != http.StatusNotFound {
		t.Errorf("a download in no language: %d", status)
	}
	if status := download(sp.alexToken, sp.movie+strings.Repeat("ab", 16)+"eng"); status != http.StatusNotFound {
		t.Errorf("a download of no version: %d", status)
	}
	if status, _ := sp.call(http.MethodGet, "/Providers/Subtitles/Subtitles/"+entry.Id, app("tv", sp.alexToken), nil); status != http.StatusNotFound {
		t.Errorf("the file before it is asked: %d", status)
	}
	if status := download(sp.alexToken, entry.Id); status != http.StatusNoContent {
		t.Fatalf("download: %d", status)
	}
	var job transcribe.Job
	eventually(t, "the subtitle", func() bool {
		var err error
		job, err = sp.speech.Find(ctx, sp.a.ID, "eng")
		return err == nil && (job.State == transcribe.StateDone || job.State == transcribe.StateFailed)
	})
	if job.State != transcribe.StateDone || job.Title != "Movie (2008)" || job.RequestedByName != "alex" || job.Length != 20*time.Second {
		t.Fatalf("the job: %+v", job)
	}
	if status := download(sp.alexToken, entry.Id); status != http.StatusNoContent || sp.endpoint.requests.Load() != 1 {
		t.Errorf("downloaded again: %d, %d requests", status, sp.endpoint.requests.Load())
	}
	status, body := sp.call(http.MethodGet, "/Providers/Subtitles/Subtitles/"+entry.Id, app("tv", sp.alexToken), nil)
	if status != http.StatusOK || string(body) != "1\n00:00:02,000 --> 00:00:04,000\nThe train leaves at noon.\n\n2\n00:00:09,000 --> 00:00:12,000\nTake the blue line.\n" {
		t.Errorf("the file: %d %q", status, body)
	}
	// The version has subtitles in English now; the other has none.
	if _, ok := sp.entry(t, sp.alexToken, a, "eng"); ok {
		t.Error("an entry for a version with its subtitle")
	}
	if other, ok := sp.entry(t, sp.alexToken, b, "eng"); !ok || other.Id != sp.movie+b+"eng" {
		t.Errorf("the other version: %+v %v", other, ok)
	}

	// Listed for its version alone, for every user, served in each format.
	for name, token := range map[string]string{"alex": sp.alexToken, "sam": samToken} {
		streams := sp.speechStreams(t, token)
		source := a
		if sp.first == sp.a.ID {
			source = sp.movie
		}
		stream, ok := streams[source]
		if len(streams) != 1 || !ok || stream.Language != "eng" {
			t.Fatalf("for %s: %+v", name, streams)
		}
		for format, want := range map[string]string{"srt": "00:00:02,000 --> 00:00:04,000\nThe train leaves at noon.",
			"vtt": "WEBVTT", "ass": "Dialogue: 0,0:00:02.00,0:00:04.00", "js": `"Text":"The train leaves at noon."`} {
			status, body := sp.call(http.MethodGet, fmt.Sprintf("/Videos/%s/%s/Subtitles/%d/Stream.%s", sp.movie, source, stream.Index, format),
				app("tv", token), nil)
			if status != http.StatusOK || !strings.Contains(string(body), want) {
				t.Errorf("for %s, as %s: %d %s", name, format, status, body)
			}
		}
	}

	// The version no longer offered lists it nowhere, yet keeps it; back,
	// it lists it again.
	sp.listA.Store(false)
	sp.listVersions(t)
	if streams := sp.speechStreams(t, sp.alexToken); len(streams) != 0 {
		t.Errorf("without its version: %+v", streams)
	}
	if status := download(sp.alexToken, entry.Id); status != http.StatusNotFound {
		t.Errorf("a download for a version gone: %d", status)
	}
	if _, err := sp.speech.Job(ctx, job.ID); err != nil {
		t.Errorf("the subtitle of a version gone: %v", err)
	}
	sp.listA.Store(true)
	sp.listVersions(t)
	if streams := sp.speechStreams(t, sp.alexToken); len(streams) != 1 {
		t.Errorf("its version back: %+v", streams)
	}

	// Listed with another size, the version is another file: its subtitle
	// goes.
	sp.sizeA.Add(1)
	sp.listVersions(t)
	if sp.a.ID.String() != a {
		t.Fatal("the version changed identifier with its size")
	}
	sp.speechStreams(t, sp.alexToken)
	// Seen commits the deletion before calling OnRemoved in its worker.
	// A missing row alone does not mean the cache has been invalidated.
	eventually(t, "the subtitle's deletion and notification", func() bool {
		_, err := sp.speech.Job(ctx, job.ID)
		return errors.Is(err, transcribe.ErrNotFound) && len(sp.removed()) != 0
	})
	if removed := sp.removed(); !slices.Equal(removed, []accounts.ID{sp.a.Item}) {
		t.Errorf("told of %v", removed)
	}
	if streams := sp.speechStreams(t, sp.alexToken); len(streams) != 0 {
		t.Errorf("once deleted: %+v", streams)
	}
	if _, ok := sp.entry(t, sp.alexToken, a, "eng"); !ok {
		t.Error("no entry once the subtitle is deleted")
	}
}

// The search shows the entry only to users allowed, by themselves or by
// their group, never to API keys, while an endpoint is set, for a
// language, and a version without subtitles in it: neither a file of its
// title nor a track of its own.
func TestTheSpeechEntryIsShownByEveryRule(t *testing.T) {
	t.Parallel()
	sp := newSpeechSetup(t)
	ctx := t.Context()
	a, b := sp.a.ID.String(), sp.b.ID.String()
	shown := func(what, token, opened, language string, want bool) {
		t.Helper()
		if _, ok := sp.entry(t, token, opened, language); ok != want {
			t.Errorf("%s: shown %v, want %v", what, ok, want)
		}
	}
	shown("allowed", sp.alexToken, a, "eng", true)
	sp.user("sam", nil)
	shown("not allowed", sp.signIn("sam", "phone"), a, "eng", false)
	// Made an administrator, as at setup: given the permission.
	if _, err := sp.store.CreateUser(ctx, accounts.NewUser{Name: "root", Password: "correct horse", IsAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	shown("an administrator", sp.signIn("root", "phone"), a, "eng", true)

	group, err := sp.store.CreateGroup(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.store.UpdateGroup(ctx, group.ID, accounts.GroupChanges{Limits: accounts.UserChanges{SpeechSubtitles: new(true)}}); err != nil {
		t.Fatal(err)
	}
	sp.user("kim", func(c *accounts.UserChanges) { c.Group = &group.ID })
	kim := sp.signIn("kim", "phone")
	shown("allowed by the group", kim, a, "eng", true)
	if _, err := sp.store.UpdateGroup(ctx, group.ID, accounts.GroupChanges{Limits: accounts.UserChanges{SpeechSubtitles: new(false)}}); err != nil {
		t.Fatal(err)
	}
	shown("no longer allowed by the group", kim, a, "eng", false)

	_, key, err := sp.store.CreateAPIKey(ctx, "Script", nil)
	if err != nil {
		t.Fatal(err)
	}
	shown("an API key", key, a, "eng", false)
	if status, _ := sp.call(http.MethodPost, "/Items/"+sp.movie+"/RemoteSearch/Subtitles/"+sp.movie+a+"eng", app("tv", key), nil); status !=
		http.StatusForbidden {
		t.Errorf("a download by an API key: %d", status)
	}

	for _, language := range []string{"xx", "und", "zxx", "english"} {
		shown("language "+language, sp.alexToken, a, language, false)
	}
	// The title's German file.
	shown("a language the title has a file in", sp.alexToken, a, "de", false)
	// A track in Spanish, in the second version alone.
	sp.storeAnalysis(t, sp.b, media.Analysis{Duration: 20 * time.Second, Streams: []media.Stream{{Index: 0, Type: "video", Codec: "mpeg4"},
		{Index: 1, Type: "audio", Codec: "aac"}, {Index: 2, Type: "subtitle", Codec: "subrip", Language: "spa"}}})
	shown("a language the version has a track in", sp.alexToken, b, "spa", false)
	shown("a language another version has a track in", sp.alexToken, a, "spa", true)
	// Audio in English alone: English, not French.
	sp.storeAnalysis(t, sp.a, media.Analysis{Duration: 20 * time.Second, Streams: []media.Stream{{Index: 0, Type: "video", Codec: "mpeg4"},
		{Index: 1, Type: "audio", Codec: "aac", Language: "eng"}}})
	shown("the language of the version's audio", sp.alexToken, a, "eng", true)
	shown("a language the version has no audio in", sp.alexToken, a, "fre", false)

	sp.setting(t, func(settings *accounts.Settings) { settings.SpeechURL = "" })
	shown("without an endpoint", sp.alexToken, a, "eng", false)
	if status, _ := sp.call(http.MethodPost, "/Items/"+sp.movie+"/RemoteSearch/Subtitles/"+sp.movie+a+"eng", app("tv", sp.alexToken), nil); status !=
		http.StatusNotFound {
		t.Errorf("a download without an endpoint: %d", status)
	}
	if sp.endpoint.requests.Load() != 0 {
		t.Errorf("%d requests", sp.endpoint.requests.Load())
	}
}
