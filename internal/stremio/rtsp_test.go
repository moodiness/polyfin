package stremio_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/moodiness/polyfin/internal/rtsp"
	"github.com/moodiness/polyfin/internal/rtsp/rtsptest"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/stremio/reachtest"
)

const tuning = "freq=330&msys=dvbc&mtype=256qam&sr=6900&pids=0,16,17,18,20,256,257"

// rtspAt is the address of a channel of box reached at the address a
// network gives it.
func rtspAt(at string) string {
	return strings.Replace(at, "http://", "rtsp://", 1) + "/?" + tuning
}

// A channel read over RTSP is a tuner's on the local network: a box at a
// public address, or at a name that resolves to one, is refused when
// connecting, a confined request before connecting, and a source itself
// is never read over RTSP.
func TestRTSPIsReachedOnTheLocalNetworkOnly(t *testing.T) {
	t.Parallel()
	client := stremio.NewClient("test")
	network := reachtest.New(client)
	box := rtsptest.Start(t, rtsptest.Options{})
	local := rtspAt(network.Serve(t, "192.168.1.50", "rtsp://"+box.Host))
	response, err := client.Open(t.Context(), http.MethodGet, local, nil, false)
	if err != nil || response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "video/mp2t" {
		t.Fatalf("a box on the local network: %v, %v", response, err)
	}
	head := make([]byte, 188)
	if _, err := io.ReadFull(response.Body, head); err != nil || head[0] != 0x47 {
		t.Errorf("its stream: %v", err)
	}
	_ = response.Body.Close()
	if now, _ := box.Sessions(); now != 0 {
		t.Errorf("%d sessions once its body closed", now)
	}
	sent := len(box.Requests())
	public := rtspAt(network.Public(t, "rtsp://"+box.Host))
	network.Name("box.test", []string{"203.0.113.200"})
	for name, c := range map[string]struct {
		address  string
		confined bool
		source   bool
		want     error
	}{
		"a public address":           {public, false, false, stremio.ErrPublicNetwork},
		"a name of a public address": {"rtsp://box.test:554/?" + tuning, false, false, stremio.ErrPublicNetwork},
		"a confined request":         {local, true, false, stremio.ErrPrivateNetwork},
		"a source itself":            {local, false, true, stremio.ErrUnreachable},
	} {
		open := client.Open
		if c.source {
			open = client.OpenSource
		}
		if response, err := open(t.Context(), http.MethodGet, c.address, nil, c.confined); !errors.Is(err, c.want) {
			if err == nil {
				_ = response.Body.Close()
			}
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(box.Requests()) != sent {
		t.Errorf("refused channels reached the box: %+v", box.Requests()[sent:])
	}
	// Without a network standing for hosts, the client's own dial refuses
	// a public address before connecting.
	if _, err := stremio.NewClient("test").Open(t.Context(), http.MethodGet, "rtsp://203.0.113.1:554/?"+tuning, nil, false); !errors.Is(err, stremio.ErrPublicNetwork) {
		t.Errorf("the client's own dial: %v", err)
	}
}

// A box's refusal is the answer a stream would give over HTTP: busy
// tuners are 503, a tuning it refuses or an address with a login is no
// stream (400), a server that sends no MPEG-TS 415, another refusal 502.
func TestARefusingBoxAnswersAsHTTPWould(t *testing.T) {
	t.Parallel()
	client := stremio.NewClient("test")
	busy := rtsptest.Start(t, rtsptest.Options{Tuners: 1})
	held, err := client.Open(t.Context(), http.MethodGet, busy.URL(tuning), nil, false)
	if err != nil || held.StatusCode != http.StatusOK {
		t.Fatalf("the first channel: %v", err)
	}
	defer held.Body.Close()
	for name, c := range map[string]struct {
		address string
		want    int
	}{
		"busy":         {busy.URL(tuning), http.StatusServiceUnavailable},
		"bandwidth":    {rtsptest.Start(t, rtsptest.Options{Refuse: 453}).URL(tuning), http.StatusServiceUnavailable},
		"out of range": {rtsptest.Start(t, rtsptest.Options{Refuse: 403}).URL(tuning), http.StatusBadRequest},
		"not found":    {rtsptest.Start(t, rtsptest.Options{Refuse: 404}).URL(tuning), http.StatusBadRequest},
		"a fault":      {rtsptest.Start(t, rtsptest.Options{Refuse: 500}).URL(tuning), http.StatusBadGateway},
		"a camera": {"rtsp://" + rtsptest.Start(t, rtsptest.Options{Generic: true,
			Media: "m=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:trackID=1\r\n"}).Host + "/cam", http.StatusUnsupportedMediaType},
		"a login": {"rtsp://user:pw@192.168.1.9/?" + tuning, http.StatusBadRequest},
	} {
		response, err := client.Open(t.Context(), http.MethodGet, c.address, nil, false)
		if err != nil || response.StatusCode != c.want {
			t.Errorf("%s: %v, %v", name, response, err)
			continue
		}
		_ = response.Body.Close()
	}
}

// syncBuffer is a log written from several goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A box whose UDP does not arrive is remembered: its next channels go
// over its RTSP connection at once, or fail at once when it does not
// stream there, which Polyfin warns of once, naming the ways out.
func TestABoxWhoseUDPDoesNotArriveIsRemembered(t *testing.T) {
	t.Parallel()
	var log syncBuffer
	client := stremio.NewClient("test")
	client.SetRTSP(rtsp.Ports{}, slog.New(slog.NewTextHandler(&log, nil)))
	tcp := rtsptest.Start(t, rtsptest.Options{Transports: []string{"udp", "tcp"}, NoUDP: true})
	for range 2 {
		response, err := client.Open(t.Context(), http.MethodGet, tcp.URL(tuning), nil, false)
		if err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("a box that streams over TCP: %v", err)
		}
		_ = response.Body.Close()
	}
	var setups []string
	for _, r := range tcp.Requests() {
		if r.Method == "SETUP" {
			setups = append(setups, strings.Split(r.Transport, ";")[0])
		}
	}
	if strings.Join(setups, " ") != "RTP/AVP RTP/AVP/TCP RTP/AVP/TCP" {
		t.Errorf("setups %v", setups)
	}

	none := rtsptest.Start(t, rtsptest.Options{NoUDP: true})
	for range 2 {
		if _, err := client.Open(t.Context(), http.MethodGet, none.URL(tuning), nil, false); !errors.Is(err, stremio.ErrUnreachable) {
			t.Errorf("a box that does not stream over TCP: %v", err)
		}
	}
	if setups := len(none.Requests()); setups != 4 {
		t.Errorf("%d requests: the second channel reached the box", setups)
	}
	if got := log.String(); strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, "host network") ||
		!strings.Contains(got, "address of its own") || !strings.Contains(got, "POLYFIN_RTSP_PORTS") || strings.Contains(got, tuning) {
		t.Errorf("logged %s", got)
	}
}
