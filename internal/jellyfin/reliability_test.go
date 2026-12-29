package jellyfin

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/plays"
)

func TestReliabilitySourceKey(t *testing.T) {
	t.Parallel()
	v := library.Version{URL: "https://name:password@CDN.example.:443/a?secret=value#fragment", Origin: library.Origin{Addon: accounts.ID{1}}}
	key := sourceKey(v)
	v.URL = "http://cdn.example/b"
	if key == (plays.SourceKey{}) || key != sourceKey(v) {
		t.Fatal("a renewed link changed the source")
	}
	v.Origin.Addon[0]++
	if key == sourceKey(v) {
		t.Fatal("another addon inherited the source")
	}
	for _, edit := range []func(*library.Version){
		func(a *library.Version) { a.LocalFolder = true },
		func(a *library.Version) { a.Torrent = &library.Torrent{} },
		func(a *library.Version) { a.HoldsConnection = true },
		func(a *library.Version) { a.URL = "file:///local" },
		func(a *library.Version) { a.URL = "https:///empty" },
		func(a *library.Version) { a.Origin = library.Origin{} },
	} {
		a := v
		edit(&a)
		if sourceKey(a) != (plays.SourceKey{}) {
			t.Fatal("learned from an ineligible source")
		}
	}
}

func TestReliabilityReasons(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		v    plays.SourceStats
		want string
	}{
		{plays.SourceStats{}, "neutral"},
		{plays.SourceStats{Samples: 1, Failures: 1}, "neutral"},
		{plays.SourceStats{Samples: 2, DeviceSamples: 2, DeviceFailures: 2, Failures: 2}, "device"},
		{plays.SourceStats{Samples: 6, Interruptions: 1, Failures: 1}, "failures"},
		{plays.SourceStats{Samples: 7, Interruptions: 1, Failures: 1}, "neutral"},
		{plays.SourceStats{Samples: 2, Slow: 2}, "slow"},
		{plays.SourceStats{Samples: 3, Timed: 3, StartTotal: 6 * time.Second}, "slow"},
		{plays.SourceStats{Samples: 3, Timed: 3, StartTotal: 3 * time.Second}, "reliable"},
		{plays.SourceStats{Samples: 3, DeviceSamples: 3}, "reliable"},
		{plays.SourceStats{Samples: 3, Measured: 2, PeakBytesPerSecond: 100_000}, "neutral"},
		{plays.SourceStats{Samples: 3, Measured: 3, PeakBytesPerSecond: 999_999}, "bitrate"},
		{plays.SourceStats{Samples: 3, Measured: 3, PeakBytesPerSecond: 1_000_000}, "neutral"},
	} {
		if got := reliabilityReason(tc.v, 8_000_000); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.v, got, tc.want)
		}
	}
	if got := reliabilityReason(plays.SourceStats{Measured: 3, PeakBytesPerSecond: 1_000_000}, 8_000_001); got != "bitrate" {
		t.Errorf("rounded the required bitrate down: %s", got)
	}
	r := reliability(plays.SourceStats{Samples: 3, Timed: 3, StartTotal: 750 * time.Millisecond, Measured: 3, PeakBytesPerSecond: 1_500_000}, 0)
	if r == nil || *r.MeanStartMS != 250 || *r.PeakMbps != 12 || r.Reason != "reliable" || reliability(plays.SourceStats{}, 0) != nil {
		t.Fatalf("wrong explanation: %+v", r)
	}
}

// Two names for the test server give the addon independent host histories.
func reliabilitySetup(t *testing.T, probe string) playbackSetup {
	t.Helper()
	server := newProbingServer(t, 10, probe, func(o *Options, pool *pgxpool.Pool) {
		o.History = plays.NewHistory(pool, o.Accounts.Settings, o.Logger)
		o.Plays = plays.NewTracker(func(plays.Change) {})
		t.Cleanup(o.Plays.Close)
	})
	p := manyOn(t, server, sizedVersionsAt(t, 2, func(n int, base string) string {
		if n == 2 {
			return strings.Replace(base, "127.0.0.1", "localhost", 1)
		}
		return base
	}))
	if len(p.versions) != 2 || sourceKey(p.versions[0]) == sourceKey(p.versions[1]) {
		t.Fatal("expected separate hosts")
	}
	p.setting(t, func(s *accounts.Settings) {
		s.PlaybackHistory = true
		s.VersionOrder = []string{"reliability"}
	})
	p.analyzed(t, p.versions[1], "h264-aac-mp4")
	return p
}

func TestReliabilityLearnsOnOneDevice(t *testing.T) {
	t.Parallel()
	p := reliabilitySetup(t, "ffprobe-not-installed")
	first, second := p.versions[0], p.versions[1]
	p.analyzed(t, first, "h264-aac-mp4")
	chrome := p.profile(t, "jellyfin-web-chrome")
	ask := func(fields map[string]any) playbackAnswer {
		return p.ask(t, p.token, p.movie, chrome, fields)
	}
	for range 2 {
		a := ask(nil)
		if got := firstSource(t, a).ETag; got != first.ID.String() {
			t.Fatalf("changed after one failure: %s", got)
		}
		status, _ := p.call(http.MethodPost, "/Sessions/Playing/Stopped", app("tv", p.token), map[string]any{
			"ItemId": p.movie, "PlaySessionId": a.PlaySessionId, "Failed": true,
		})
		if status != http.StatusNoContent {
			t.Fatalf("failed app stop: %d", status)
		}
	}
	if got := firstSource(t, ask(nil)).ETag; got != second.ID.String() {
		t.Fatalf("did not learn on tv: %s, attempts %+v", got, p.handler.History.Attempts(nil))
	}
	if got := firstSource(t, ask(map[string]any{"MediaSourceId": first.ID.String()})).ETag; got != first.ID.String() {
		t.Fatal("overrode a manual choice")
	}
	phone := p.signIn("member", "phone")
	if got := etags(p.detailsOn(t, "phone", phone, p.movie)); !slices.Equal(got, versionIDs(first, second)) {
		t.Fatalf("tv errors followed the user to another device: %v", got)
	}
	exp, err := p.handler.ExplainVersions(t.Context(), p.user, first.Item)
	if err != nil || len(exp.Sources) == 0 || len(exp.Sources[0].Streams) != 2 {
		t.Fatalf("versions: %+v, %v", exp, err)
	}
	e := exp.Sources[0].Streams[0]
	if r := e.Facts.Reliability; e.Place != 2 || r == nil || r.Reason != "failures" || r.Failures != 2 || r.Samples != 2 {
		t.Fatalf("explanation: place %d, %+v", e.Place, r)
	}
	p.setting(t, func(s *accounts.Settings) { s.PlaybackHistory = false })
	if got := firstSource(t, ask(nil)).ETag; got != first.ID.String() {
		t.Fatalf("history off: %s", got)
	}
}

func TestReliabilityRespectsHigherPriorities(t *testing.T) {
	t.Parallel()
	p := reliabilitySetup(t, "ffprobe-not-installed")
	first, second := p.versions[0], p.versions[1]
	ctx := t.Context()
	h := p.handler
	user := p.user
	for range 2 {
		h.History.RecordSourceAttempt(plays.Attempt{Started: time.Now(), User: user.ID, Failure: plays.FailedStream}, "", plays.AttemptSources{Chosen: sourceKey(first)})
	}
	item := library.Item{ID: first.Item, Kind: library.KindMovie}
	offered := func() accounts.ID {
		return h.offered(ctx, user, item, slices.Clone(p.versions))[0].ID
	}
	if offered() != second.ID {
		t.Fatal("repeated source failures did not move the first version")
	}
	p.setting(t, func(s *accounts.Settings) {
		s.VersionOrder = []string{"labels", "reliability"}
		s.VersionLabelRules = []accounts.VersionLabelRule{{Text: "Version 1", Score: 10}}
	})
	if offered() != first.ID {
		t.Fatal("overrode a higher-priority rule")
	}
	p.setting(t, func(s *accounts.Settings) { s.VersionOrder = []string{"reliability"} })
	if err := h.PinVersion(ctx, user, user, first.Item, first.ID); err != nil {
		t.Fatal(err)
	}
	if offered() != first.ID {
		t.Fatal("overrode a pin")
	}
	tr := &playTrace{history: h.History, learn: true, Attempt: plays.Attempt{User: user.ID}}
	request := playbackInfoRequest{trace: tr}
	c := candidates{order: []int{0, 1}}
	play := playable{item: item, versions: p.versions}
	if h.firstPatience(ctx, play, c, request, first.Item) != versionPatience {
		t.Fatal("shortened a pin's wait")
	}
	if err := h.UnpinVersion(ctx, first.Item); err != nil {
		t.Fatal(err)
	}
	request.MediaSourceId = first.ID.String()
	if h.firstPatience(ctx, play, c, request, first.Item) != versionPatience {
		t.Fatal("shortened a manual choice's wait")
	}
	request.MediaSourceId = ""
	play.versions = []library.Version{first, first}
	play.versions[1].Origin.Addon[0]++
	if h.firstPatience(ctx, play, c, request, first.Item) != versionPatience {
		t.Fatal("raced the same source")
	}
	p.setting(t, func(s *accounts.Settings) { s.VersionOrder = nil })
	if offered() != first.ID {
		t.Fatal("disabled criterion still in use")
	}
}

func TestReliabilityFasterFallback(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		misses int
		want   time.Duration
	}{
		{"new", 0, versionPatience},
		{"repeated", 2, 750 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkSilentHost(t, tc.misses, tc.want)
		})
	}
}

func TestReliabilityFallbackChecksBothBitrates(t *testing.T) {
	t.Parallel()
	p := playbackSetup{testServer: newTestServer(t, 10)}
	first := library.Version{ID: accounts.ID{1}, Item: accounts.ID{2}, URL: "https://a.example/movie",
		Origin: library.Origin{Addon: accounts.ID{3}}, Size: 60_000_000, Runtime: time.Minute} // 8 Mb/s, from the addon.
	second := library.Version{ID: accounts.ID{4}, Item: first.Item, Origin: first.Origin, URL: "https://b.example/movie"}
	p.analyzed(t, second, "h264-aac-mp4")
	play := playable{item: library.Item{ID: first.Item, Kind: library.KindMovie}, versions: []library.Version{first, second}}
	history := plays.NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)
	attempt := plays.Attempt{Started: time.Now(), User: accounts.ID{5}, Item: first.Item, Device: accounts.ID{6}}
	request := playbackInfoRequest{trace: &playTrace{history: history, learn: true, Attempt: attempt}}
	check := func(stage string, want time.Duration) {
		t.Helper()
		if got := p.handler.firstPatience(t.Context(), play, candidates{order: []int{0, 1}}, request, first.Item); got != want {
			t.Errorf("%s: wait %s, want %s", stage, got, want)
		}
	}
	sample := func(v library.Version, n int, bytesPerSecond float64) {
		session := fmt.Sprintf("%s-%d", v.ID, n)
		history.RecordSourceAttempt(attempt, session, plays.AttemptSources{Chosen: sourceKey(v), Version: v.ID})
		history.ReportAttempt(session, attempt.User, attempt.Device, attempt.Item, plays.ReportProgress, false,
			func(accounts.ID) float64 { return bytesPerSecond })
	}
	for i := range 2 {
		sample(first, i, 500_000)
	}
	check("two measurements", versionPatience)
	sample(first, 2, 500_000)
	check("insufficient rate for first", 750*time.Millisecond)
	play.versions[0].Size /= 2
	check("same host, smaller file", versionPatience)
	for range 2 {
		history.RecordSourceAttempt(attempt, "", plays.AttemptSources{Missed: map[plays.SourceKey]plays.SourceMiss{sourceKey(first): plays.SourceSlow}})
	}
	check("repeated stalls", 750*time.Millisecond)
	// The second version's bitrate comes from its stored analysis.
	for i := range 3 {
		sample(second, i, 10_000)
	}
	check("insufficient rate for alternative", versionPatience)
}

func checkSilentHost(t *testing.T, misses int, expected time.Duration) {
	t.Helper()
	probe, letGo := hungProbe(t)
	p := reliabilitySetup(t, probe.path)
	defer letGo()
	p.setting(t, func(s *accounts.Settings) {
		s.VersionOrder = []string{"labels", "reliability"}
		s.VersionLabelRules = []accounts.VersionLabelRule{{Text: "Version 1", Score: 10}}
		s.AnalysisTimeout = int(hungWait / time.Second)
	})
	first := p.versions[0]
	for range misses {
		p.handler.History.RecordSourceAttempt(plays.Attempt{Started: time.Now(), User: p.user.ID}, "",
			plays.AttemptSources{Missed: map[plays.SourceKey]plays.SourceMiss{sourceKey(first): plays.SourceSlow}})
	}
	var wait time.Duration
	p.handler.patienceEnd = func(d time.Duration) <-chan time.Time {
		if wait == 0 {
			wait = d
		}
		return time.After(d)
	}
	profile := p.profile(t, "jellyfin-web-chrome")
	started := time.Now()
	a := p.ask(t, p.token, p.movie, profile, nil)
	t.Logf("PlaybackInfo with %d past stalls took %s", misses, time.Since(started))
	// A busy machine may not have started the probe subprocess by the
	// time the alternative wins. Check the actual selection and its tries.
	want := []string{first.ID.String() + " " + TryPassed, p.versions[1].ID.String() + " " + TryPlays}
	tries := p.triesOf(t, p.movie)
	if got := firstSource(t, a).ETag; got != p.versions[1].ID.String() || wait != expected || !slices.Equal(tries, want) {
		t.Fatalf("chose %s after %s, tries %v", got, wait, tries)
	}
	if misses == 0 {
		stats := p.handler.History.SourceHistory(p.user.ID, accounts.ID{})
		if stats[sourceKey(first)].Slow != 1 {
			t.Fatal("a full wait left no trace of the stalled source")
		}
	}
}

func TestReliabilityIgnoresAbandonedAnalysis(t *testing.T) {
	t.Parallel()
	h := plays.NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)
	user := accounts.ID{1}
	trace := &playTrace{history: h, learn: true, Attempt: plays.Attempt{User: user, Started: time.Now()}}
	v := library.Version{Origin: library.Origin{Addon: accounts.ID{1}}, URL: "https://cdn.example/file"}
	trace.missed(v, plays.SourceUnreadable)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	trace.finish(ctx)
	if len(h.SourceHistory(user, accounts.ID{})) > 0 {
		t.Fatal("an abandoned analysis penalized a source")
	}
}

func TestReliabilityCountsFailedAnalysisOnly(t *testing.T) {
	t.Parallel()
	probe := failingProbe(t, 1)
	p := reliabilitySetup(t, probe.path)
	p.waitForEveryVersion()
	a := p.ask(t, p.token, p.movie, p.profile(t, "jellyfin-web-chrome"), nil)
	if firstSource(t, a).ETag != p.versions[1].ID.String() || probe.runs() != 1 {
		t.Fatal("expected one failed analysis and the prepared alternative")
	}
	stats := p.handler.History.SourceHistory(p.user.ID, accounts.ID{})
	if v := stats[sourceKey(p.versions[0])]; len(stats) != 1 || v.Failures != 1 || v.Samples != 1 {
		t.Fatalf("stats before any media was requested: %+v", stats)
	}
}

func TestReliabilityKeepsAppCostFirst(t *testing.T) {
	t.Parallel()
	p := reliabilitySetup(t, "ffprobe-not-installed")
	first, second := p.versions[0], p.versions[1]
	p.eac3(t, first)
	p.setting(t, func(s *accounts.Settings) { s.PreferDirectPlay = true })
	p.ask(t, p.token, p.movie, p.profile(t, "jellyfin-web-12.4-chrome"), nil)
	for range 3 {
		p.handler.History.RecordSourceAttempt(plays.Attempt{User: p.user.ID, Started: time.Now(), FirstByte: time.Now(), MediaWait: time.Millisecond}, "",
			plays.AttemptSources{Chosen: sourceKey(first)})
	}
	if got := etags(p.detailsOn(t, "tv", p.token, p.movie)); !slices.Equal(got, versionIDs(second, first)) {
		t.Fatalf("moved a converted version ahead of direct play: %v", got)
	}
}
