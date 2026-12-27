package stremio

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestResourceFailureIsNotAnEmptyAnswer(t *testing.T) {
	t.Parallel()
	var body atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body.Load().(string)))
	}))
	defer server.Close()
	manifest := server.URL + "/manifest.json"
	client := NewClient("test")
	ctx := t.Context()
	catalog := func() error { _, err := client.Catalog(ctx, manifest, "movie", "top", nil, false); return err }
	streams := func() error { _, err := client.Streams(ctx, manifest, "movie", "tt1", false); return err }
	meta := func() error { _, err := client.Meta(ctx, manifest, "movie", "tt1", false); return err }
	subtitles := func() error { _, err := client.Subtitles(ctx, manifest, "movie", "tt1", nil, false); return err }
	for _, tc := range []struct {
		read func() error
		body string
	}{
		{catalog, `{"error":"private test token"}`},
		{catalog, `{"metas":[],"success":false}`},
		{streams, `{"streams":[],"error":{"message":"private test token"}}`},
		{streams, `{"errors":["private test token"]}`},
		{streams, `{"streams":{`},
		{meta, `{"meta":null,"error":true}`},
		{subtitles, `{"error":"private test token"}`},
	} {
		body.Store(tc.body)
		if err := tc.read(); !errors.Is(err, ErrInvalidResponse) || strings.Contains(err.Error(), "private test token") {
			t.Errorf("%s returned %v, want a failure without the addon's text", tc.body, err)
		}
	}
	h, _ := client.Health(manifest, false)
	if h.Requests != 7 || h.Failures != 7 || h.FailuresInRow != 7 || h.Failure != FailureInvalidResponse || !h.LastSuccess.IsZero() {
		t.Errorf("after failures: %d requests, %d failures, %d consecutive, %q", h.Requests, h.Failures, h.FailuresInRow, h.Failure)
	}
	body.Store(`{"streams":[],"error":null,"errors":[ ],"success":true}`)
	if err := streams(); err != nil {
		t.Fatal(err)
	}
	body.Store(`{"metas":[],"error":false,"errors":{ }}`)
	if err := catalog(); err != nil {
		t.Fatal(err)
	}
	body.Store(`{"meta":null,"error":""}`)
	if err := meta(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing description: %v", err)
	}
	h, _ = client.Health(manifest, false)
	if h.Requests != 10 || h.Failures != 7 || h.FailuresInRow != 0 || h.Failure != "" || h.LastSuccess.IsZero() {
		t.Errorf("after recovery: %d requests, %d failures, %d consecutive, %q", h.Requests, h.Failures, h.FailuresInRow, h.Failure)
	}
}

// An aggregator may list both results and upstream errors. A warning
// alongside a usable answer must not take away the working source.
func TestResourceKeepsUsableResultsAlongsideProviderWarnings(t *testing.T) {
	t.Parallel()
	manifest := answering(t, map[string]string{
		"/catalog/movie/top.json": `{"errors":["failed provider"],"metas":[{"id":"a","name":"First"}]}`,
		"/stream/movie/a.json":    `{"error":"another provider failed","streams":[{"url":"https://files.example/a"}]}`,
		"/meta/movie/a.json":      `{"error":true,"meta":{"id":"a","name":"First","type":"movie"}}`,
		"/subtitles/movie/a.json": `{"errors":[{}],"subtitles":[{"url":"https://files.example/a.srt"}]}`,
	})
	client := NewClient("test")
	ctx := t.Context()
	if m, err := client.Catalog(ctx, manifest, "movie", "top", nil, false); err != nil || len(m) != 1 || m[0].ID != "a" {
		t.Fatalf("catalog: %v, %v", m, err)
	}
	if m, err := client.Meta(ctx, manifest, "movie", "a", false); err != nil || m.ID != "a" {
		t.Fatalf("description: %v, %v", m, err)
	}
	if streams, err := client.Streams(ctx, manifest, "movie", "a", false); err != nil || len(streams) != 1 || !streams[0].Playable() {
		t.Fatalf("streams: %v, %v", streams, err)
	}
	if subtitles, err := client.Subtitles(ctx, manifest, "movie", "a", nil, false); err != nil || len(subtitles) != 1 {
		t.Fatalf("subtitles: %v, %v", subtitles, err)
	}
}
