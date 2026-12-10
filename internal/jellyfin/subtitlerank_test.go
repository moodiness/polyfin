package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/speech"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/subtitles"
	"github.com/moodiness/polyfin/internal/testspeech"
)

// addonFile is an addon's subtitle file in language, numbered n.
func addonFile(n byte, language string) library.ExternalSubtitle {
	return library.ExternalSubtitle{ID: accounts.ID{n}, Language: language, URL: fmt.Sprintf("http://subtitles.example/%d.srt", n), Addon: "Subtitles"}
}

// judged is a subtitle's sync measured as fitting by share, clearly or
// not.
func judged(share float64, clear bool) playback.SubtitleSync {
	peak := 2.0
	if clear {
		peak = 8
	}
	return playback.SubtitleSync{Timing: speech.Unchanged, Measured: true, Judged: true, Fit: speech.Fit{Share: share, Peak: peak}}
}

// Per language, the addon subtitle that fits best is marked when another
// was judged and it fits clearly: not a language's only subtitle judged,
// nor the best of subtitles none of which fits clearly, nor one fitting
// best but not clearly, nor a file a user added.
func TestTheBestTimedSubtitleOfEachLanguageIsMarked(t *testing.T) {
	t.Parallel()
	english, alsoEnglish, bestEnglish := addonFile(1, "eng"), addonFile(2, "en"), addonFile(3, "eng")
	french, unjudgedFrench := addonFile(4, "fre"), addonFile(5, "fra")
	german, otherGerman := addonFile(6, "ger"), addonFile(7, "deu")
	spanish, clearSpanish := addonFile(8, "spa"), addonFile(9, "spa")
	added := addonFile(10, "eng")
	added.Uploaded, added.Format = true, "srt"
	syncs := map[accounts.ID]playback.SubtitleSync{
		english.ID: judged(0.8, true), alsoEnglish.ID: judged(0.7, true), bestEnglish.ID: judged(0.9, true),
		french.ID: judged(0.9, true), unjudgedFrench.ID: {Measured: true},
		german.ID: judged(0.6, false), otherGerman.ID: judged(0.5, false),
		spanish.ID: judged(0.7, false), clearSpanish.ID: judged(0.6, true),
		added.ID: judged(0.95, true),
	}
	best := bestTimed(syncs, []library.ExternalSubtitle{english, alsoEnglish, french, unjudgedFrench, german, added}, []library.ExternalSubtitle{bestEnglish, otherGerman, spanish, clearSpanish})
	if want := map[accounts.ID]bool{bestEnglish.ID: true}; fmt.Sprint(best) != fmt.Sprint(want) {
		t.Errorf("marked %v, want %v", best, want)
	}
}

// The subtitles of the user's language read to be measured are the
// first five, those listed with the version's stream first, then the
// title's in their order; those measured count, and are not read again.
func TestTheSubtitlesMeasuredAreCappedPerLanguage(t *testing.T) {
	t.Parallel()
	var title []library.ExternalSubtitle
	for n := byte(1); n <= 7; n++ {
		title = append(title, addonFile(n, "eng"))
	}
	title = slices.Insert(title, 2, addonFile(20, "fre"))
	streamed := addonFile(30, "en")
	inside := addonFile(31, "eng")
	inside.Format = "srt"
	files := versionSubtitles{front: slices.Concat(title, []library.ExternalSubtitle{streamed, inside}), titles: len(title), later: []library.ExternalSubtitle{addonFile(40, "eng")}}
	syncs := map[accounts.ID]playback.SubtitleSync{{2}: judged(0.8, true), {3}: {Timing: speech.Unchanged}}
	var ids []byte
	for _, file := range toMeasure(files, "eng", syncs) {
		ids = append(ids, file.ID[0])
	}
	if want := []byte{30, 1, 3, 4}; !slices.Equal(ids, want) {
		t.Errorf("measured %v, want %v", ids, want)
	}
}

// Among the subtitles the app may show by default in the user's language,
// the addons' best timed comes before their others, those listed with the
// version's stream too, keeping its index; a text track inside the file
// of the language still comes first.
func TestTheDefaultSubtitleIsTheBestTimedOfTheAddons(t *testing.T) {
	t.Parallel()
	file := func(index int, own, best bool) playback.MediaStream {
		return playback.MediaStream{Type: "Subtitle", Index: index, Language: "eng", IsExternal: true, IsTextSubtitleStream: true,
			OwnFile: own, AddonFile: true, BestTimed: best}
	}
	streams := []playback.MediaStream{file(0, false, false), file(1, false, true), file(2, true, false),
		{Type: "Audio", Index: 3, Language: "fre"}}
	preferences := trackPreferences{subtitleLanguage: "eng", subtitleMode: "Always"}
	if got := preferences.subtitle(streams, nil); got == nil || *got != 1 {
		t.Errorf("default subtitle %v, want the best timed, 1", got)
	}
	streams = append(streams, playback.MediaStream{Type: "Subtitle", Index: 4, Language: "eng", IsTextSubtitleStream: true})
	if got := preferences.subtitle(streams, nil); got == nil || *got != 4 {
		t.Errorf("default subtitle %v, want the track inside the file, 4", got)
	}
}

// rankingDone waits until the subtitles queued to be measured were.
func rankingDone(t *testing.T, h *Handler) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		h.ranking.mu.Lock()
		running := h.ranking.running
		h.ranking.mu.Unlock()
		if !running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the subtitles queued are still measured after a minute")
		}
	}
}

// heardVersion keeps, for a version, the speech its audio gives when it
// speaks at the times of spoken (see testspeech.Heard).
func heardVersion(t *testing.T, s testServer, version accounts.ID, spoken []speech.Span, length time.Duration) {
	t.Helper()
	reference := testspeech.Heard(spoken, length)
	pairs := func(spans []speech.Span) []byte {
		var result [][2]int64
		for _, span := range spans {
			result = append(result, [2]int64{span.Start.Milliseconds(), span.End.Milliseconds()})
		}
		data, _ := json.Marshal(result)
		return data
	}
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO version_speech (version_id, reference, windows, speech) VALUES ($1, 'audio', $2, $3)",
		version, pairs(reference.Windows), pairs(reference.Speech)); err != nil {
		t.Fatal(err)
	}
}

// With Sync addon subtitles on, the English subtitles of a version whose
// speech is known are measured in the background: the one in time is
// named best timed and shown by default, at its index, while the French
// one, of another language, is not read. Off, none is read or measured.
func TestTheBestTimedSubtitleFollowsSyncAddonSubtitles(t *testing.T) {
	t.Parallel()
	const length = 20 * time.Minute
	spoken := testspeech.Bursts(1, length)
	same := func(d time.Duration) time.Duration { return d }
	texts := map[accounts.ID][]subtitles.Cue{
		{1}: testspeech.Cues(testspeech.Bursts(2, length), same),
		{2}: testspeech.Jittered(spoken, 300*time.Millisecond, 7),
		{3}: testspeech.Cues(spoken, same),
		{4}: testspeech.Cues(spoken, same),
	}
	files := []library.ExternalSubtitle{addonFile(1, "eng"), addonFile(2, "eng"), addonFile(3, "eng"), addonFile(4, "fre")}
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprint("on ", on), func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, 10)
			h := s.handler
			s.setting(t, func(settings *accounts.Settings) { settings.SyncAddonSubtitles = on })
			version := library.Version{ID: accounts.ID{9}}
			heardVersion(t, s, version.ID, spoken, length)
			for id, cues := range texts {
				h.subtitleCache.Put(id, subtitleText{cues: cues})
			}
			titles := titleSubtitles{files: files, first: len(files)}
			h.rankSubtitles(t.Context(), library.KindMovie, version, h.versionFiles(t.Context(), titles, version), "eng")
			rankingDone(t, h)
			var measured int
			if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM subtitle_syncs WHERE fit IS NOT NULL").Scan(&measured); err != nil {
				t.Fatal(err)
			}
			if !on {
				if measured != 0 {
					t.Errorf("%d subtitles measured with the setting off", measured)
				}
				return
			}
			if measured != 3 {
				t.Errorf("%d subtitles measured, want the 3 English ones", measured)
			}
			listed := h.versionFiles(t.Context(), titles, version)
			streams := playback.MediaStreams(media.Analysis{}, listed.streams(), "en")
			h.markSubtitles(t.Context(), version.ID, listed, streams, -1)
			for i, stream := range streams {
				if stream.Index != i || strings.HasSuffix(stream.DisplayTitle, "(best timed)") != (i == 2) {
					t.Errorf("stream %d: index %d, %q", i, stream.Index, stream.DisplayTitle)
				}
			}
			preferences := trackPreferences{subtitleLanguage: "eng", subtitleMode: "Always"}
			if got := preferences.subtitle(streams, nil); got == nil || *got != 2 {
				t.Errorf("default subtitle %v, want the best timed, 2", got)
			}
		})
	}
}

// Through PlaybackInfo, for a user whose subtitle language is French: the
// first answer, before the version's speech is known, leaves the French
// subtitles waiting; the speech found at the first play has them read
// and measured, the English one left alone; the next answer then names
// the French one in time best timed and shows it by default, every
// subtitle at the index the first answer gave it.
func TestPlaybackInfoShowsTheBestTimedSubtitleOnceTheSpeechIsFound(t *testing.T) {
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	t.Parallel()
	const length = 6 * time.Minute
	spoken := testspeech.Bursts(1, length)
	version := testspeech.Version(t, ffmpeg, spoken, length, true)
	same := func(d time.Duration) time.Duration { return d }
	texts := map[string][]byte{
		"fr-other":  subtitles.SubRip(testspeech.Cues(testspeech.Bursts(2, length), same)),
		"fr-jitter": subtitles.SubRip(testspeech.Jittered(spoken, 300*time.Millisecond, 7)),
		"fr-best":   subtitles.SubRip(testspeech.Cues(spoken, same)),
		"en":        subtitles.SubRip(testspeech.Cues(spoken, same)),
	}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := stremio.Meta{ID: "tt1000", Type: "movie", Name: "Movie", Runtime: "6 min", Year: "2008"}
		switch path := r.URL.EscapedPath(); {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "speaking", Name: "Speaking", Version: "1",
				Types: []string{"movie"}, IDPrefixes: []string{"tt"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}, {Name: "subtitles"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}})
		case strings.HasPrefix(path, "/catalog/movie/top"):
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{meta}})
		case path == "/meta/movie/tt1000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": meta})
		case path == "/stream/movie/tt1000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{{Name: "Speaking 1080p", URL: server.URL + "/files/version.mkv",
				BehaviorHints: stremio.StreamBehavior{Filename: "Movie.mkv", VideoSize: stremio.Number64(len(version))}}}})
		case path == "/subtitles/movie/tt1000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"subtitles": []stremio.Subtitle{
				{ID: "fr-other", URL: server.URL + "/files/fr-other.srt", Lang: "fre"},
				{ID: "fr-jitter", URL: server.URL + "/files/fr-jitter.srt", Lang: "fre"},
				{ID: "fr-best", URL: server.URL + "/files/fr-best.srt", Lang: "fre"},
				{ID: "en", URL: server.URL + "/files/en.srt", Lang: "eng"},
			}})
		case path == "/files/version.mkv":
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(version)))
		case strings.HasPrefix(path, "/files/") && texts[strings.TrimSuffix(strings.TrimPrefix(path, "/files/"), ".srt")] != nil:
			_, _ = w.Write(texts[strings.TrimSuffix(strings.TrimPrefix(path, "/files/"), ".srt")])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s := newProbingServer(t, 10, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"))
	user := s.user("member", nil)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), server.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	token := s.signIn("member", "tv")
	if status := s.configure(t, "/Users/Configuration", token, map[string]any{"SubtitleLanguagePreference": "fre", "SubtitleMode": "Always"}); status != http.StatusNoContent {
		t.Fatalf("subtitle preferences: %d", status)
	}
	var views QueryResult
	s.get(t, "/UserViews", token, &views)
	var page QueryResult
	s.get(t, "/Items?ParentId="+views.Items[0].Id, token, &page)
	movie := page.Items[0].Id
	p := playbackSetup{testServer: s, token: token, user: user, movie: movie}
	info := func() MediaSourceInfo {
		t.Helper()
		body := map[string]any{"UserId": user.ID.String(), "DeviceProfile": p.profile(t, "jellyfin-web-chrome")}
		status, data := p.call(http.MethodPost, "/Items/"+movie+"/PlaybackInfo", app("tv", token), body)
		var response playbackInfoResponse
		if err := json.Unmarshal(data, &response); status != http.StatusOK || err != nil || len(response.MediaSources) != 1 {
			t.Fatalf("PlaybackInfo: %d %s", status, data)
		}
		return response.MediaSources[0]
	}
	first := info()
	if first.DefaultSubtitleStreamIndex == nil || *first.DefaultSubtitleStreamIndex != 0 {
		t.Fatalf("first default subtitle %v, want the first French one, 0", first.DefaultSubtitleStreamIndex)
	}
	versionID, _ := accounts.ParseID(first.ETag)
	if _, waiting := s.handler.ranking.waiting.Get(versionID); !waiting {
		t.Fatal("the French subtitles do not wait for the version's speech")
	}
	if status, data := p.call(http.MethodPost, "/Sessions/Playing", app("tv", token),
		map[string]any{"ItemId": movie, "MediaSourceId": first.Id, "PositionTicks": 0, "PlayMethod": "DirectPlay"}); status != http.StatusNoContent {
		t.Fatalf("report: %d %s", status, data)
	}
	measured := func() int {
		var n int
		if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM subtitle_syncs WHERE version_id = $1 AND fit IS NOT NULL", versionID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for deadline := time.Now().Add(time.Minute); measured() < 3; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d subtitles measured a minute after the play started", measured())
		}
	}
	rankingDone(t, s.handler)
	if n := measured(); n != 3 {
		t.Errorf("%d subtitles measured, want the 3 French ones", n)
	}
	next := info()
	if next.DefaultSubtitleStreamIndex == nil || *next.DefaultSubtitleStreamIndex != 2 {
		t.Errorf("default subtitle %v, want the best timed, 2", next.DefaultSubtitleStreamIndex)
	}
	if len(next.MediaStreams) != len(first.MediaStreams) {
		t.Fatalf("%d streams, then %d", len(first.MediaStreams), len(next.MediaStreams))
	}
	for i, stream := range next.MediaStreams {
		was := first.MediaStreams[i]
		if stream.Index != was.Index || stream.Type != was.Type || stream.Language != was.Language {
			t.Errorf("stream %d was %d %s %s, now %d %s %s", i, was.Index, was.Type, was.Language, stream.Index, stream.Type, stream.Language)
		}
		if best := strings.HasSuffix(stream.DisplayTitle, "best timed)"); best != (i == 2) {
			t.Errorf("stream %d: %q", i, stream.DisplayTitle)
		}
	}
}

// syncsAddon serves two movies of three streams and two subtitles each,
// the streams' bytes and the subtitles' text.
func syncsAddon(t *testing.T) string {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		movie := func(id, name string) stremio.Meta {
			return stremio.Meta{ID: id, Type: "movie", Name: name, Runtime: "2h", Year: "2008"}
		}
		path := r.URL.EscapedPath()
		switch {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "syncs", Name: "Syncs", Version: "1",
				Types: []string{"movie"}, IDPrefixes: []string{"tt"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}, {Name: "subtitles"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}})
		case strings.HasPrefix(path, "/catalog/movie/top"):
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{movie("tt1000", "Movie"), movie("tt2000", "Other")}})
		case path == "/meta/movie/tt1000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie("tt1000", "Movie")})
		case path == "/meta/movie/tt2000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie("tt2000", "Other")})
		case strings.HasPrefix(path, "/stream/movie/"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/stream/movie/"), ".json")
			var streams []stremio.Stream
			for _, quality := range []string{"2160p", "1080p", "720p"} {
				streams = append(streams, stremio.Stream{Name: "Source " + quality, URL: server.URL + "/files/" + id + "-" + quality + ".mp4",
					BehaviorHints: stremio.StreamBehavior{Filename: "Movie." + quality + ".mp4", VideoSize: stremio.Number64(len(mediaBytes))}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": streams})
		case strings.HasPrefix(path, "/subtitles/movie/"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/subtitles/movie/"), ".json")
			_ = json.NewEncoder(w).Encode(map[string]any{"subtitles": []stremio.Subtitle{
				{ID: stremio.Text(id + "-fr-1"), URL: server.URL + "/files/" + id + ".fr-1.srt", Lang: "fre"},
				{ID: stremio.Text(id + "-fr-2"), URL: server.URL + "/files/" + id + ".fr-2.srt", Lang: "fre"},
			}})
		case strings.HasSuffix(path, ".srt"):
			_, _ = io.WriteString(w, "1\r\n00:00:01,000 --> 00:00:04,000\r\nBonjour\r\n")
		case strings.HasPrefix(path, "/files/"):
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(mediaBytes))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

// syncsSetup lists the two movies of syncsAddon for a member, every
// version analyzed and the subtitle lists kept, without reading any
// subtitle sync.
func syncsSetup(t *testing.T) (playbackSetup, []string, QueryResult) {
	t.Helper()
	s := newTestServer(t, 10)
	s.setting(t, func(settings *accounts.Settings) { settings.PreferDirectPlay = true })
	user := s.user("member", nil)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), syncsAddon(t), false); err != nil {
		t.Fatal(err)
	}
	token := s.signIn("member", "tv")
	var views QueryResult
	s.get(t, "/UserViews", token, &views)
	var page QueryResult
	s.get(t, "/Items?ParentId="+views.Items[0].Id, token, &page)
	var movies []string
	for _, item := range page.Items {
		movies = append(movies, item.Id)
	}
	if len(movies) != 2 {
		t.Fatalf("%d movies listed", len(movies))
	}
	p := playbackSetup{testServer: s, token: token, user: user}
	p.listed(t, user, movies...)
	for _, movie := range movies {
		id, _ := accounts.ParseID(movie)
		versions, err := p.library.Versions(t.Context(), user, id)
		if err != nil || len(versions) != 3 {
			t.Fatalf("versions of %s: %d %v", movie, len(versions), err)
		}
		for _, version := range versions {
			p.analyzed(t, version, "h264-aac-mp4")
		}
		files, _, err := p.library.KnownSubtitles(t.Context(), user, id)
		if err != nil || len(files) != 2 {
			t.Fatalf("subtitles of %s: %d %v", movie, len(files), err)
		}
		s.handler.keepSubtitles(user, id, files)
	}
	return p, movies, views
}

// knownApp plays movie on the member's app, which makes its profile known:
// the versions of the titles it shows are then ordered for it, each
// described as the app would play it (see appPlays).
func knownApp(t *testing.T, p playbackSetup, movie string) {
	t.Helper()
	body := map[string]any{"UserId": p.user.ID.String(), "DeviceProfile": p.profile(t, "jellyfin-web-chrome")}
	if status, data := p.call(http.MethodPost, "/Items/"+movie+"/PlaybackInfo", app("tv", p.token), body); status != http.StatusOK {
		t.Fatalf("PlaybackInfo: %d %s", status, data)
	}
}

// A title's details, cold, read the subtitle syncs of its analyzed
// versions in one query, the versions ordered for the app included; a
// listing with MediaSources reads those of all its titles in one; and
// ordering titles for the app, as poster badges and home rows do, reads
// none, as which addon subtitle is best timed changes nothing of how the
// app plays a version.
func TestSubtitleSyncsAreReadOncePerAnswer(t *testing.T) {
	t.Parallel()
	t.Run("details", func(t *testing.T) {
		t.Parallel()
		p, movies, _ := syncsSetup(t)
		knownApp(t, p, movies[0])
		before := p.handler.Playback.SubtitleSyncReads()
		if status := p.get(t, "/Users/"+p.user.ID.String()+"/Items/"+movies[1], p.token, nil); status != http.StatusOK {
			t.Fatalf("details: %d", status)
		}
		if reads := p.handler.Playback.SubtitleSyncReads() - before; reads != 1 {
			t.Errorf("the details read the subtitle syncs %d times, want once", reads)
		}
	})
	t.Run("ordering", func(t *testing.T) {
		t.Parallel()
		p, movies, _ := syncsSetup(t)
		knownApp(t, p, movies[0])
		device, _, err := p.store.DeviceByToken(t.Context(), p.token, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.WithValue(t.Context(), callerKey{}, caller{User: p.user, Device: device, Token: p.token})
		if _, _, ok := p.handler.knownPlay(ctx, p.user); !ok {
			t.Fatal("the app's profile is not known")
		}
		before := p.handler.Playback.SubtitleSyncReads()
		for _, movie := range movies {
			id, _ := accounts.ParseID(movie)
			versions, err := p.library.Versions(t.Context(), p.user, id)
			if err != nil {
				t.Fatal(err)
			}
			if offered := p.handler.offered(ctx, p.user, library.Item{ID: id, Kind: library.KindMovie}, versions); len(offered) != 3 {
				t.Fatalf("%d versions offered of %s", len(offered), movie)
			}
		}
		if reads := p.handler.Playback.SubtitleSyncReads() - before; reads != 0 {
			t.Errorf("ordering the titles read the subtitle syncs %d times, want none", reads)
		}
	})
	t.Run("listing", func(t *testing.T) {
		t.Parallel()
		p, _, views := syncsSetup(t)
		before := p.handler.Playback.SubtitleSyncReads()
		var page QueryResult
		if status := p.get(t, "/Items?ParentId="+views.Items[0].Id+"&Fields=MediaSources", p.token, &page); status != http.StatusOK || len(page.Items) != 2 {
			t.Fatalf("listing: %d, %d items", status, len(page.Items))
		}
		if reads := p.handler.Playback.SubtitleSyncReads() - before; reads != 1 {
			t.Errorf("the listing read the subtitle syncs %d times, want once", reads)
		}
	})
}
