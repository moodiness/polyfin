package jellyfin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/plays"
)

func TestPlaybackDiagnostics(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", func(o *Options, pool *pgxpool.Pool) {
		o.History = plays.NewHistory(pool, o.Accounts.Settings, o.Logger)
		o.Plays = plays.NewTracker(func(plays.Change) {})
		t.Cleanup(o.Plays.Close)
	}))
	ask := func(profile string) playbackAnswer {
		return p.playbackInfo(t, "tv", p.token, p.movie, map[string]any{"DeviceProfile": p.profile(t, profile), "MediaSourceId": p.versions[1].ID.String()})
	}
	denied := ask("minimal-no-aac")
	ok := ask("jellyfin-web-chrome")
	if denied.ErrorCode != "NoCompatibleStream" || ok.PlaySessionId == "" {
		t.Fatal("expected a refusal then a successful preparation")
	}
	for _, path := range []string{"/Sessions/Playing", "/Sessions/Playing/Stopped"} {
		status, _ := p.call(http.MethodPost, path, app("tv", p.token), map[string]any{"ItemId": p.movie, "PlaySessionId": ok.PlaySessionId, "MediaSourceId": p.versions[1].ID.String(), "PlayMethod": "DirectPlay"})
		if status != http.StatusNoContent {
			t.Fatalf("report: %d", status)
		}
	}
	rows := p.handler.History.Attempts(nil)
	if len(rows) != 2 || rows[0].Delivery != DeliveryDirectPlay || rows[0].Tries != 1 || rows[0].Reported.IsZero() || rows[0].Stopped.IsZero() || !rows[1].HasVersions || rows[1].Failure != plays.FailedNoStream {
		t.Fatalf("unexpected diagnostics: %+v", rows)
	}
	if a := rows[0]; a.Preparation < a.Lookup+a.Sources+a.Selection || a.Analysis > a.Selection {
		t.Fatalf("invalid timings: %+v", a)
	}
	retry := ask("jellyfin-web-chrome")
	status, _ := p.call(http.MethodPost, "/Sessions/Playing/Stopped", app("tv", p.token), map[string]any{
		"ItemId": p.movie, "PlaySessionId": retry.PlaySessionId, "Failed": true,
	})
	last := p.handler.History.Attempts(nil)[0]
	if status != http.StatusNoContent || last.Failure != "app_error" || last.Stopped.IsZero() || !last.Reported.IsZero() {
		t.Fatalf("failed app stop: %d %+v", status, last)
	}
}

func TestPlaybackDiagnosticsExclusionsAndCancellation(t *testing.T) {
	t.Parallel()
	h := &Handler{Options: Options{History: plays.NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)}}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	user := accounts.User{ID: accounts.ID{1}}
	for _, kind := range []library.Kind{library.KindPreroll, library.KindAudiobook, library.KindThemeSong} {
		h.newPlayTrace(r, user, library.Item{Kind: kind}, time.Now()).save("excluded")
	}
	trace := h.newPlayTrace(r, user, library.Item{Kind: library.KindMovie}, time.Now())
	ctx, cancel := context.WithCancel(r.Context())
	cancel()
	trace.finish(ctx)
	if rows := h.History.Attempts(nil); len(rows) != 1 || rows[0].Failure != "cancelled" {
		t.Fatalf("diagnostic exclusions and cancellation: %+v", rows)
	}
}

func TestOnlySuccessfulMediaWritesStartAnAttempt(t *testing.T) {
	t.Parallel()
	h := &Handler{Options: Options{History: plays.NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)}}
	id := accounts.ID{1}
	h.History.RecordAttempt(plays.Attempt{Started: time.Now(), User: id, Item: id}, "session")
	serve := func(file string, status int, body string) {
		r := httptest.NewRequest(http.MethodGet, "/stream?PlaySessionId=session", nil)
		r.SetPathValue("itemId", id.String())
		r.SetPathValue("file", file)
		h.meteredFile(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			if body != "" {
				_, _ = w.Write([]byte(body))
			}
		})(httptest.NewRecorder(), r)
	}
	serve("master.m3u8", 200, "playlist")
	serve("MAIN.M3U8", 200, "playlist")
	serve("stream", 302, "redirect")
	serve("stream", 502, "error")
	serve("stream", 200, "")
	if !h.History.Attempts(nil)[0].FirstByte.IsZero() {
		t.Fatal("non-media response counted as media")
	}
	serve("stream", 206, "data")
	if h.History.Attempts(nil)[0].FirstByte.IsZero() {
		t.Fatal("missed partial media response")
	}
}
