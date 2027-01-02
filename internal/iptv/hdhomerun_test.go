package iptv

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/moodiness/polyfin/internal/stremio"
)

func TestTunerCountsAndChannelNumbersFitInTheDatabase(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad/discover.json":
			_, _ = w.Write([]byte(`{"DeviceID":"AA","TunerCount":2147483648}`))
		case "/discover.json":
			_, _ = w.Write([]byte(`{"DeviceID":"AA","TunerCount":2}`))
		case "/lineup.json":
			_, _ = w.Write([]byte(`[{"GuideNumber":"2147483648.5","GuideName":"Test","URL":"http://live.example/1"}]`))
		}
	}))
	defer server.Close()
	client := stremio.NewClient("test")
	if _, err := describeTuner(t.Context(), client, server.URL+"/bad", false); !errors.Is(err, ErrInvalidList) {
		t.Errorf("oversized tuner count: %v", err)
	}
	list, err := fetchTuner(t.Context(), requester{client: client}, server.URL, false)
	if err != nil || len(list.entries) != 1 || list.entries[0].Number != 0 || list.entries[0].GuideNumber != "2147483648.5" {
		t.Errorf("oversized guide number: %+v, %v", list.entries, err)
	}
}

// A tuner's address keeps its path, as proxies that act as a tuner serve
// it under one; its documents' addresses and a final "/" name the same
// tuner. Addresses that are no tuner's are still refused.
func TestTunerAddressesKeepTheirPath(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"192.168.1.20":                              "http://192.168.1.20",
		"http://192.168.1.20/":                      "http://192.168.1.20",
		"http://192.168.1.20/discover.json":         "http://192.168.1.20",
		"http://192.168.1.20/lineup.json":           "http://192.168.1.20",
		"http://nas.lan:9191/hdhr":                  "http://nas.lan:9191/hdhr",
		"nas.lan:9191/hdhr/":                        "http://nas.lan:9191/hdhr",
		"https://nas.lan/hdhr/discover.json":        "https://nas.lan/hdhr",
		"http://nas.lan:9191/hdhr/news/lineup.json": "http://nas.lan:9191/hdhr/news",
		"http://nas.lan/tv%20tuner":                 "http://nas.lan/tv%20tuner",
	} {
		if got, err := tunerAddress(raw); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "ftp://nas.lan/hdhr", "http://", "http://user:secret@nas.lan/hdhr", "http://nas.lan/hdhr?profile=1",
		"http://nas.lan/hdhr?", "http://nas.lan/hdhr#top", "mailto:tuner@nas.lan"} {
		if got, err := tunerAddress(raw); !errors.Is(err, ErrInvalidAddress) {
			t.Errorf("%q: %q %v, want refused", raw, got, err)
		}
	}
}
