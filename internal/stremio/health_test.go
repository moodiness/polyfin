package stremio

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/metrics"
)

func TestHealthWaitsForTheSameKindOfRequestToRecover(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"metas":[],"streams":[]}`))
	}))
	defer server.Close()
	client := NewClient("test")
	now := time.Now()
	client.health.now = func() time.Time { return now }
	url := server.URL + "/secret/manifest.json"
	ask := func(code int, search bool) {
		status.Store(int32(code))
		var extra []ExtraValue
		if search {
			extra = []ExtraValue{{Name: "search", Value: "private title"}}
		}
		_, _ = client.Catalog(t.Context(), url, "movie", "top", extra, false)
	}
	health := func() Health {
		h, _ := client.Health(url, false)
		return h
	}
	ask(503, true)
	ask(200, false)
	ask(500, true)
	ask(200, false)
	h := health()
	want := RequestFailure{"search", FailureServerError, 2, now}
	if h.Failure != "" || h.FailuresInRow != 0 || len(h.RequestFailures) != 1 || h.RequestFailures[0] != want {
		t.Fatalf("after a catalog answer: %+v", h)
	}
	h.RequestFailures[0].Request = "changed"
	status.Store(429)
	_, _ = client.Catalog(WithOrigin(t.Context(), OriginPreload), url, "movie", "top", []ExtraValue{{Name: "search", Value: "test"}}, false)
	status.Store(503)
	_, _ = client.Streams(t.Context(), url, "movie", "tt1", false)
	if f := health().RequestFailures; len(f) != 2 || f[0].Request != "stream" || f[1] != want {
		t.Fatalf("independent failures: %+v", f)
	}
	ask(200, true)
	if f := health().RequestFailures; len(f) != 1 || f[0].Request != "stream" {
		t.Fatalf("successful empty search: %+v", f)
	}
	status.Store(404)
	_, _ = client.Streams(t.Context(), url, "movie", "tt1", false)
	if f := health().RequestFailures; len(f) != 0 {
		t.Fatalf("answered with no file: %+v", f)
	}
	ask(500, false)
	now = now.Add(FailureRun + time.Second)
	if f := health().RequestFailures; len(f) != 0 {
		t.Fatalf("expired failure: %+v", f)
	}
	ask(503, false)
	if f := health().RequestFailures; len(f) != 1 || f[0].Count != 1 || f[0].Request != "catalog" {
		t.Fatalf("new run: %+v", f)
	}
}

func TestHealthFollowsTheRequestsMadeToAnAddon(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	status.Store(http.StatusOK)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Make the measured response span a tick even on a coarse clock.
		time.Sleep(time.Millisecond)
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"metas":[]}`))
	}))
	defer addon.Close()
	manifest := addon.URL + "/secret-config/manifest.json"
	client := NewClient("test")
	if _, known := client.Health(manifest, false); known {
		t.Fatal("health of an addon never asked")
	}

	if _, err := client.Catalog(t.Context(), manifest, "movie", "top", nil, false); err != nil {
		t.Fatal(err)
	}
	health, known := client.Health(manifest, false)
	if !known || health.LastSuccess.IsZero() || health.Failure != "" || health.Requests != 1 || health.ResponseTime <= 0 {
		t.Fatalf("after a success: %+v", health)
	}

	// "Not found" is an answer: the addon is up.
	status.Store(http.StatusNotFound)
	_, _ = client.Meta(t.Context(), manifest, "movie", "tt1", false)
	if health, _ := client.Health(manifest, false); health.Failure != "" || health.Failures != 0 {
		t.Errorf("after a 404: %+v", health)
	}

	status.Store(http.StatusTooManyRequests)
	_, _ = client.Streams(t.Context(), manifest, "movie", "tt1", false)
	health, _ = client.Health(manifest, false)
	if health.Failure != FailureRateLimited || health.Failures != 1 || health.FailuresInRow != 1 || health.LastFailure.IsZero() || health.Requests != 3 {
		t.Errorf("after a 429: %+v", health)
	}

	// A request the caller gave up on says nothing about the addon.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = client.Catalog(ctx, manifest, "movie", "top", nil, false)
	if after, _ := client.Health(manifest, false); after.Requests != 3 {
		t.Errorf("a cancelled request was counted: %+v", after)
	}

	addon.Close()
	_, _ = client.Catalog(t.Context(), manifest, "movie", "top", nil, false)
	if health, _ := client.Health(manifest, false); health.Failure != FailureUnreachable || health.FailuresInRow != 2 {
		t.Errorf("after the addon went away: %+v", health)
	}
}

// The failures in a row since the last success are counted, and a success
// clears them. The requests confined to public addresses keep a record
// apart from the others of the same address: a member's copy of an addon
// on the local network, refused there, leaves the server's copy answering.
// A check by hand is told as such.
func TestHealthKeepsTheFailuresInARowOfEachReach(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	status.Store(http.StatusForbidden)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"metas":[]}`))
	}))
	defer addon.Close()
	manifest := addon.URL + "/config/manifest.json"
	client := NewClient("test")

	for range 2 {
		_, _ = client.Catalog(t.Context(), manifest, "movie", "top", nil, false)
	}
	if health, _ := client.Health(manifest, false); health.Failure != FailureHTTPError || health.FailuresInRow != 2 || health.ByHand {
		t.Errorf("after two refusals: %+v", health)
	}
	status.Store(http.StatusOK)
	if _, err := client.Catalog(t.Context(), manifest, "movie", "top", nil, false); err != nil {
		t.Fatal(err)
	}
	if health, _ := client.Health(manifest, false); health.Failure != "" || health.FailuresInRow != 0 || health.Failures != 2 {
		t.Errorf("after a success: %+v", health)
	}

	// Confined, the addon on the local network is not reached.
	_, _ = client.Catalog(ByHand(t.Context()), manifest, "movie", "top", nil, true)
	confined, ok := client.Health(manifest, true)
	if !ok || confined.Failure != FailurePrivateNetwork || confined.FailuresInRow != 1 || !confined.ByHand || !confined.CheckFailed || confined.Requests != 1 {
		t.Errorf("confined: %+v", confined)
	}
	if health, _ := client.Health(manifest, false); health.Failure != "" || health.Requests != 3 {
		t.Errorf("the unconfined record after a confined refusal: %+v", health)
	}
	if _, err := client.Catalog(t.Context(), manifest, "movie", "top", nil, false); err != nil {
		t.Fatal(err)
	}
	if confined, _ := client.Health(manifest, true); confined.Failure != FailurePrivateNetwork {
		t.Errorf("the confined record after an unconfined success: %+v", confined)
	}

	client.KeepHealth(func(string) bool { return false })
	for _, reach := range []bool{false, true} {
		if _, ok := client.Health(manifest, reach); ok {
			t.Errorf("the record confined=%t was kept", reach)
		}
	}
}

// A failure that comes more than FailureRun after the one before starts a
// run anew, the longest run since the last success kept; a success ends
// them both.
func TestAFailureLongAfterTheLastStartsARunAnew(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	status.Store(http.StatusForbidden)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"metas":[]}`))
	}))
	defer addon.Close()
	manifest := addon.URL + "/manifest.json"
	client := NewClient("test")
	at := time.Now()
	client.health.now = func() time.Time { return at }
	ask := func() { _, _ = client.Catalog(t.Context(), manifest, "movie", "top", nil, false) }
	expect := func(when string, inRow, most, failures int) {
		t.Helper()
		if health, _ := client.Health(manifest, false); health.FailuresInRow != inRow || health.MostInRow != most || health.Failures != failures {
			t.Errorf("%s: %+v", when, health)
		}
	}

	ask()
	at = at.Add(FailureRun)
	ask()
	expect("two failures an hour apart", 2, 2, 2)
	at = at.Add(FailureRun + time.Second)
	ask()
	expect("a failure more than an hour after", 1, 2, 3)
	at = at.Add(time.Minute)
	ask()
	ask()
	expect("the new run", 3, 3, 5)
	status.Store(http.StatusOK)
	ask()
	expect("after a success", 0, 0, 5)
}

// A 503 that says how long to wait asks to wait, as a 429 does; one that
// does not is a server error. While the addons of a host wait for their
// catalogs, their health tells it, whatever answered since.
func TestA503WithRetryAfterAsksToWait(t *testing.T) {
	t.Parallel()
	var retryAfter atomic.Value
	retryAfter.Store("")
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/meta/") {
			_, _ = w.Write([]byte(`{"meta":{"id":"tt1","type":"movie","name":"One"}}`))
			return
		}
		if after := retryAfter.Load().(string); after != "" {
			w.Header().Set("Retry-After", after)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer addon.Close()
	manifest := addon.URL + "/config/manifest.json"
	client := NewClient("test")
	_, err := client.Catalog(t.Context(), manifest, "movie", "top", nil, false)
	if _, waits := RetryAfter(err); waits || FailureOf(err) != FailureServerError {
		t.Errorf("a 503 without Retry-After: %v, %s", err, FailureOf(err))
	}
	retryAfter.Store("7")
	_, err = client.Catalog(t.Context(), manifest, "movie", "top", nil, false)
	if wait, waits := RetryAfter(err); !waits || wait != 7*time.Second || FailureOf(err) != FailureRateLimited || StatusOf(err) != 503 {
		t.Errorf("a 503 with Retry-After: %v, %s", err, FailureOf(err))
	}
	if health, _ := client.Health(manifest, false); health.Failure != FailureRateLimited {
		t.Errorf("health after a 503 with Retry-After: %+v", health)
	}

	// Another addon of the same server waits too, and so does the one
	// refused: each keeps what its own requests tell, a description
	// answered meanwhile a success.
	until := time.Now().Add(time.Minute)
	client.CatalogsWait(manifest, until)
	if _, err := client.Meta(t.Context(), manifest, "movie", "tt1", false); err != nil {
		t.Fatal(err)
	}
	other := addon.URL + "/other/manifest.json"
	_, _ = client.Meta(t.Context(), other, "movie", "tt1", false)
	for _, m := range []string{manifest, other} {
		if health, _ := client.Health(m, false); health.Failure != "" || !health.CatalogsWaitUntil.Equal(until) {
			t.Errorf("health of %s during the wait: %+v", m, health)
		}
		if at, waits := client.CatalogsWaitUntil(m); !waits || !at.Equal(until) {
			t.Errorf("the wait of %s: %v, %t", m, at, waits)
		}
	}
	if !errors.Is(AskedToWait(time.Second), ErrAskedToWait) || FailureOf(AskedToWait(time.Second)) != FailureRateLimited {
		t.Error("a request not sent during a wait is not told as one")
	}
}

// A refusal for its rate of background work's request paces that work: it
// is counted, but leaves the addon's state as the requests users wait for
// left it. A user's request refused is a failure.
func TestABackgroundRefusalForItsRateLeavesTheAddonsState(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	var retryAfter atomic.Bool
	status.Store(http.StatusOK)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if retryAfter.Load() {
			w.Header().Set("Retry-After", "5")
		}
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"metas":[]}`))
	}))
	defer addon.Close()
	manifest := addon.URL + "/manifest.json"
	client := NewClient("test")
	ask := func(ctx context.Context, answer int, waits bool) {
		status.Store(int32(answer))
		retryAfter.Store(waits)
		_, _ = client.Catalog(ctx, manifest, "movie", "top", nil, false)
	}
	ask(t.Context(), http.StatusOK, false)
	ask(InBackground(t.Context()), http.StatusTooManyRequests, false)
	ask(WithOrigin(t.Context(), OriginPreload), http.StatusServiceUnavailable, true)
	health, _ := client.Health(manifest, false)
	if health.Failure != "" || health.FailuresInRow != 0 || health.Failures != 2 || !health.LastFailure.IsZero() ||
		health.Traffic.Hour.Failures[OriginOther] != 1 || health.Traffic.Hour.Failures[OriginPreload] != 1 {
		t.Errorf("after background refusals for the rate: %+v", health)
	}
	// A background request refused otherwise is a failure.
	ask(InBackground(t.Context()), http.StatusServiceUnavailable, false)
	if health, _ := client.Health(manifest, false); health.Failure != FailureServerError || health.FailuresInRow != 1 {
		t.Errorf("after a background server error: %+v", health)
	}
	ask(t.Context(), http.StatusTooManyRequests, false)
	if health, _ := client.Health(manifest, false); health.Failure != FailureRateLimited || health.FailuresInRow != 2 {
		t.Errorf("after a user's request refused for the rate: %+v", health)
	}
}

// A refusal for its rate of background work's request leaves the time of
// the addon's last failure as it was: that time tells how long a run, or
// a failed check by hand, is told (an hour), and whether the next failure
// continues the run. Such a refusal neither tells an old run or check
// again, nor joins two failures hours apart into a run.
func TestABackgroundRefusalForItsRateKeepsTheRunsTime(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"metas":[]}`))
	}))
	defer addon.Close()
	start := time.Now()
	for _, c := range []struct {
		name string
		run  func(ask func(ctx context.Context, answer int, after time.Duration))
		// lastFailure is how long after start the last failure stays,
		// and inRow and byHand what the run stays.
		lastFailure time.Duration
		inRow       int
		byHand      bool
	}{
		{"an old run", func(ask func(context.Context, int, time.Duration)) {
			ask(t.Context(), http.StatusBadGateway, 0)
			ask(t.Context(), http.StatusBadGateway, time.Minute)
			ask(InBackground(t.Context()), http.StatusTooManyRequests, 2*time.Hour)
		}, time.Minute, 2, false},
		{"a failed check by hand", func(ask func(context.Context, int, time.Duration)) {
			ask(ByHand(t.Context()), http.StatusForbidden, 0)
			ask(InBackground(t.Context()), http.StatusTooManyRequests, 2*time.Hour)
		}, 0, 1, true},
		{"two failures 100 minutes apart", func(ask func(context.Context, int, time.Duration)) {
			ask(t.Context(), http.StatusForbidden, 0)
			ask(InBackground(t.Context()), http.StatusTooManyRequests, 50*time.Minute)
			ask(t.Context(), http.StatusForbidden, 100*time.Minute)
		}, 100 * time.Minute, 1, false},
	} {
		manifest := addon.URL + "/" + strings.ReplaceAll(c.name, " ", "-") + "/manifest.json"
		client := NewClient("test")
		at := start
		client.health.now = func() time.Time { return at }
		c.run(func(ctx context.Context, answer int, after time.Duration) {
			at = start.Add(after)
			status.Store(int32(answer))
			_, _ = client.Catalog(ctx, manifest, "movie", "top", nil, false)
		})
		health, _ := client.Health(manifest, false)
		if !health.LastFailure.Equal(start.Add(c.lastFailure)) || health.FailuresInRow != c.inRow || health.ByHand != c.byHand {
			t.Errorf("%s: last failure %v after start, %+v", c.name, health.LastFailure.Sub(start), health)
		}
	}
}

// Check all's refusal for its rate is not one told at once, as a check by
// hand's failure is; any other failure of it is.
func TestCheckAllsRefusalForItsRateIsNotToldAtOnce(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"id":"test","name":"Test","version":"1","resources":["catalog"]}`))
	}))
	defer addon.Close()
	manifest := addon.URL + "/manifest.json"
	client := NewClient("test")
	for _, c := range []struct {
		name   string
		ctx    context.Context
		status int
		told   bool
	}{
		{"a check refused for its rate", ByHand(t.Context()), http.StatusTooManyRequests, true},
		{"Check all refused for its rate", CheckingAll(t.Context()), http.StatusTooManyRequests, false},
		{"Check all refused otherwise", CheckingAll(t.Context()), http.StatusForbidden, true},
	} {
		status.Store(int32(c.status))
		_, _ = client.Manifest(c.ctx, manifest, false)
		if health, _ := client.Health(manifest, false); health.ByHand != c.told || health.CheckFailed != c.told {
			t.Errorf("%s: %+v", c.name, health)
		}
		status.Store(http.StatusOK)
		if _, err := client.Manifest(t.Context(), manifest, false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnUnavailableManifestFailsTheCheck(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"error":"unavailable"}`))
	}))
	defer addon.Close()
	url := addon.URL + "/manifest.json"
	for code, want := range map[int]string{http.StatusOK: FailureInvalidResponse, http.StatusNotFound: FailureHTTPError, http.StatusNoContent: FailureInvalidResponse} {
		status.Store(int32(code))
		client := NewClient("test")
		_, err := client.Manifest(ByHand(t.Context()), url, false)
		if code == http.StatusOK && !errors.Is(err, ErrInvalidManifest) || code != http.StatusOK && StatusOf(err) != code {
			t.Errorf("HTTP %d: %v", code, err)
		}
		h, _ := client.Health(url, false)
		if h.Requests != 1 || h.Failures != 1 || h.Failure != want || !h.CheckFailed {
			t.Errorf("HTTP %d: failure %q, check failed %v", code, h.Failure, h.CheckFailed)
		}
	}
}

// A server that accepts the connection but does not finish its TLS
// handshake is an addon that did not answer in time, and is given the
// request's whole time: net/http's own limit, 10 seconds, ended it as
// unreachable before a request's 15.
func TestAHandshakeNotFinishedIsATimeoutAtTheRequestsLimit(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
		}
	}()
	client := NewClient("test")
	limit := 10*time.Second + 500*time.Millisecond
	client.SetTimeouts(limit, limit)
	manifest := "https://" + listener.Addr().String() + "/manifest.json"
	started := time.Now()
	_, err = client.Manifest(t.Context(), manifest, false)
	if took := time.Since(started); took < limit || FailureOf(err) != FailureTimeout {
		t.Errorf("after %v: %v, %s", took, err, FailureOf(err))
	}
	if health, _ := client.Health(manifest, false); health.Failure != FailureTimeout {
		t.Errorf("health: %+v", health)
	}
}

// An error that tells by its Timeout method alone that a limit ended it,
// as net/http's TLS handshake's does, is a timeout.
func TestAnErrorTellingATimeoutIsATimeout(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("%w: %w", ErrUnreachable, limitError{})
	if got := failureOf(t.Context(), err); got != FailureTimeout {
		t.Errorf("failureOf: %s", got)
	}
	if got := FailureOf(err); got != FailureTimeout {
		t.Errorf("FailureOf: %s", got)
	}
	if got := failureOf(t.Context(), fmt.Errorf("%w: %w", ErrUnreachable, errors.New("connection reset"))); got != FailureUnreachable {
		t.Errorf("a reset: %s", got)
	}
}

type limitError struct{}

func (limitError) Error() string { return "limit reached" }
func (limitError) Timeout() bool { return true }

// An addon that answers with an error status was reached: its error tells
// what it answered, a refusal as such, and is still ErrUnreachable to the
// callers, with its status.
func TestAnErrorAnswerTellsWhatTheAddonAnswered(t *testing.T) {
	t.Parallel()
	var status atomic.Int32
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
	}))
	defer addon.Close()
	manifest := addon.URL + "/secret-config/manifest.json"
	client := NewClient("test")
	for code, want := range map[int]string{
		http.StatusForbidden:            "addon refused the request: HTTP 403",
		http.StatusUnauthorized:         "addon refused the request: HTTP 401",
		http.StatusBadGateway:           "addon failed: HTTP 502",
		http.StatusTooManyRequests:      "addon asked to slow down: HTTP 429",
		http.StatusServiceUnavailable:   "addon failed: HTTP 503",
		http.StatusNonAuthoritativeInfo: "addon answered HTTP 203",
	} {
		status.Store(int32(code))
		_, err := client.Fetch(t.Context(), manifest, addon.URL+"/secret-config/search?q=a", false)
		if err == nil || err.Error() != want || !errors.Is(err, ErrUnreachable) || StatusOf(err) != code ||
			strings.Contains(err.Error(), "secret-config") {
			t.Errorf("HTTP %d: %v", code, err)
		}
	}
}

// A refusal tells the reason the addon gave, from the error or message of
// its JSON answer or from a short text, on one line, cut short, with what
// looks like an address, a token or a key redacted.
func TestARefusalTellsTheAddonsReason(t *testing.T) {
	t.Parallel()
	type answer struct {
		status            int
		contentType, body string
	}
	answers := map[string]answer{
		"error":   {http.StatusForbidden, "application/json", `{"error":"Unavailable"}`},
		"nested":  {http.StatusUnauthorized, "application/json", `{"error":{"code":7,"message":"Token expired"}}`},
		"token":   {http.StatusUnauthorized, "application/json", `{"message":"invalid key eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln"}`},
		"text":    {http.StatusForbidden, "text/plain; charset=utf-8", "Blocked:\n see https://addon.example/u/secret-token/manifest.json\tor ask token=abc"},
		"long":    {http.StatusBadRequest, "application/json", `{"message":"` + strings.Repeat("word ", 40) + `"}`},
		"page":    {http.StatusForbidden, "text/html", "<html><body>Forbidden</body></html>"},
		"other":   {http.StatusForbidden, "application/json", `{"metas":[]}`},
		"empty":   {http.StatusForbidden, "", ""},
		"missing": {http.StatusNotFound, "application/json", `{"error":"No such track"}`},
		"notice":  {http.StatusUnauthorized, "application/json", `{"notice":{"level":"error","title":"Sign in","message":"Open the addon's app to sign in."}}`},
	}
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := answers[r.URL.Query().Get("case")]
		w.Header().Set("Content-Type", a.contentType)
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	defer addon.Close()
	manifest := addon.URL + "/secret-config/manifest.json"
	client := NewClient("test")
	for name, want := range map[string]string{
		"error":   "addon refused the request: HTTP 403 (Unavailable)",
		"nested":  "addon refused the request: HTTP 401 (Token expired)",
		"token":   "addon refused the request: HTTP 401 (invalid key <redacted>)",
		"text":    "addon refused the request: HTTP 403 (Blocked: see <redacted> or ask token=<redacted>)",
		"long":    "addon refused the request: HTTP 400 (" + strings.TrimSpace(strings.Repeat("word ", 24)) + "…)",
		"page":    "addon refused the request: HTTP 403",
		"other":   "addon refused the request: HTTP 403",
		"empty":   "addon refused the request: HTTP 403",
		"missing": "not found by the addon: HTTP 404",
		"notice":  "addon refused the request: HTTP 401 (Sign in: Open the addon's app to sign in.)",
	} {
		_, err := client.Fetch(t.Context(), manifest, addon.URL+"/secret-config/search?case="+name, false)
		if err == nil || err.Error() != want || !errors.Is(err, ErrUnreachable) && name != "missing" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Health keeps the last refusal of each kind of request, the latest
// first, with its status and reason, until a request of that kind gets
// an answer: the manifest answered, as a check asks for it, leaves the
// searches refused, and a server error leaves the refusal it follows.
func TestHealthKeepsTheLastRefusalOfEachKindOfRequest(t *testing.T) {
	t.Parallel()
	var search, stream atomic.Int32
	search.Store(http.StatusForbidden)
	stream.Store(http.StatusUnauthorized)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(path, "/manifest.json"):
			_, _ = w.Write([]byte(`{"id":"test.songs","name":"Songs","version":"1.0.0","resources":["search","stream"],"types":["track"]}`))
		case strings.Contains(path, "/search"):
			w.WriteHeader(int(search.Load()))
			_, _ = w.Write([]byte(`{"error":"Unavailable"}`))
		case strings.Contains(path, "/stream/"):
			w.WriteHeader(int(stream.Load()))
			_, _ = w.Write([]byte(`{"error":"another_app_auth"}`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer addon.Close()
	manifest := addon.URL + "/secret-config/manifest.json"
	base := addon.URL + "/secret-config"
	client := NewClient("test")
	// Even refusals in the same clock tick have a definite order.
	at := time.Now()
	client.health.now = func() time.Time { return at }
	refusals := func() []Refusal {
		health, _ := client.Health(manifest, false)
		return health.Refusals
	}

	if _, err := client.Fetch(t.Context(), manifest, base+"/search?q=a", false); StatusOf(err) != http.StatusForbidden {
		t.Fatalf("search: %v", err)
	}
	if _, err := client.Manifest(ByHand(t.Context()), manifest, false); err != nil {
		t.Fatal(err)
	}
	got := refusals()
	if len(got) != 1 || got[0].Request != "search" || got[0].Status != http.StatusForbidden || got[0].Reason != "Unavailable" || got[0].At.IsZero() {
		t.Fatalf("after a refused search and a manifest answered: %+v", got)
	}
	if health, _ := client.Health(manifest, false); health.Failure != "" {
		t.Errorf("the manifest answered leaves the failure %q", health.Failure)
	}

	if _, err := client.Fetch(t.Context(), manifest, base+"/stream/t1", false); StatusOf(err) != http.StatusUnauthorized {
		t.Fatalf("stream: %v", err)
	}
	got = refusals()
	if len(got) != 2 || got[0].Request != "stream" || got[0].Reason != "another_app_auth" || got[1].Request != "search" || got[0].At.Before(got[1].At) {
		t.Fatalf("after a refused stream: %+v", got)
	}
	// A Stremio catalog's search is a search, the latest refusal of it.
	if _, err := client.Catalog(t.Context(), manifest, "movie", "top", []ExtraValue{{Name: "search", Value: "a b"}}, false); StatusOf(err) != http.StatusForbidden {
		t.Fatalf("catalog search: %v", err)
	}
	if got = refusals(); len(got) != 2 || got[0].Request != "search" || got[1].Request != "stream" {
		t.Fatalf("after a refused catalog search: %+v", got)
	}

	// A server error is no answer to the stream: its refusal stays.
	stream.Store(http.StatusBadGateway)
	_, _ = client.Fetch(t.Context(), manifest, base+"/stream/t1", false)
	// Not found is an answer to the search: its refusal goes.
	search.Store(http.StatusNotFound)
	_, _ = client.Fetch(t.Context(), manifest, base+"/search?q=a", false)
	if got = refusals(); len(got) != 1 || got[0].Request != "stream" || got[0].Status != http.StatusUnauthorized {
		t.Fatalf("after a server error to the stream and a search not found: %+v", got)
	}
	stream.Store(http.StatusOK)
	_, _ = client.Fetch(t.Context(), manifest, base+"/stream/t1", false)
	if got = refusals(); len(got) != 0 {
		t.Errorf("after a stream answered: %+v", got)
	}
}

// The metrics count an addon's requests by resource and outcome, under
// the name the addon is listed with: a failing request moves the failures.
//
//nolint:paralleltest // sets the metrics package's addon names, which every request counted reads
func TestAddonRequestsAreCountedInTheMetrics(t *testing.T) {
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/stream/") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"metas":[]}`))
	}))
	defer addon.Close()
	manifest := addon.URL + "/secret-config/manifest.json"
	metrics.AddonNames(func(context.Context) (map[string]string, error) {
		return map[string]string{BaseURL(manifest): "Failing addon"}, nil
	})
	t.Cleanup(func() { metrics.AddonNames(nil) })
	client := NewClient("test")
	if _, err := client.Catalog(t.Context(), manifest, "movie", "top", nil, false); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := client.Streams(t.Context(), manifest, "movie", "tt1", false); err == nil {
			t.Fatal("a stream request answered 502 succeeded")
		}
	}
	for _, c := range []struct {
		resource, outcome string
		want              float64
	}{
		{"catalog", metrics.Success, 1},
		{"stream", metrics.Failure, 2},
		{"stream", metrics.Success, 0},
	} {
		labels := map[string]string{"addon": "Failing addon", "resource": c.resource, "outcome": c.outcome}
		if got := metrics.Value("polyfin_addon_request_duration_seconds", labels); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.resource, c.outcome, got, c.want)
		}
	}
}
