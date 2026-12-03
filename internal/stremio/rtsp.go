package stremio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/rtsp"
)

// rtspMemory is how long a box whose UDP did not arrive is remembered:
// its channels are tried over TCP first until then, and Polyfin warns
// of it at most once in that time. A box that streamed over neither is
// tried again, UDP first, after rtspRetry: UDP may arrive by then, as
// once a firewall lets it in.
const (
	rtspMemory = time.Hour
	rtspRetry  = 5 * time.Minute
)

// rtspState is what the client keeps for the channels it reads over
// RTSP: the UDP ports to receive them on, the log that tells of a box
// whose UDP does not arrive, what each box's transports did, and the
// clock that dates it, time.Now but in tests.
type rtspState struct {
	mu     sync.Mutex
	ports  rtsp.Ports
	logger *slog.Logger
	boxes  map[string]*rtspBox
	now    func() time.Time
}

func (st *rtspState) clock() time.Time {
	if st.now != nil {
		return st.now()
	}
	return time.Now()
}

// rtspBox is what a box's transports did: over TCP tells that its UDP
// did not arrive, at noUDP; failed, that it did not stream over TCP
// either; warned is when Polyfin last said so.
type rtspBox struct {
	tcp           bool
	failed        bool
	noUDP, warned time.Time
}

// SetRTSP sets, before the client is used, the UDP ports channels read
// over RTSP are received on (POLYFIN_RTSP_PORTS), any when empty, and
// where a box whose UDP does not arrive is told of.
func (c *Client) SetRTSP(ports rtsp.Ports, logger *slog.Logger) {
	c.rtsp.mu.Lock()
	defer c.rtsp.mu.Unlock()
	c.rtsp.ports, c.rtsp.logger = ports, logger
}

// openRTSP plays a channel of a tuner on the local network that serves
// its channels over RTSP (see package rtsp). Only a source on the local
// network, or a file of the server, names such channels: a confined
// request is refused, and the box is reached on local addresses only,
// checked when connecting. The answer stands for the HTTP one a stream
// would give: 200 with the MPEG-TS as its body, which TEARDOWN ends as
// it closes; a box with every tuner taken, 503; a tuning it refuses, or
// an address it cannot be asked at, 400; a server that sends no
// MPEG-TS, 415; another refusal, 502.
func (c *Client) openRTSP(ctx context.Context, target string, confined bool) (*http.Response, error) {
	if confined {
		return nil, ErrPrivateNetwork
	}
	if isToSource(ctx) {
		return nil, fmt.Errorf("%w: invalid URL", ErrUnreachable)
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid URL", ErrUnreachable)
	}
	host := parsed.Host
	c.rtsp.mu.Lock()
	o := rtsp.Options{Dial: rtsp.Dial(c.rtspDial), Ports: c.rtsp.ports, UserAgent: c.userAgent}
	box := c.rtsp.boxes[host]
	if box != nil && c.rtsp.clock().Sub(box.noUDP) >= rtspMemory {
		delete(c.rtsp.boxes, host)
		box = nil
	}
	if box != nil && box.failed && c.rtsp.clock().Sub(box.noUDP) >= rtspRetry {
		box.tcp, box.failed = false, false
	}
	if box != nil && box.tcp {
		o.Transport = rtsp.TCP
	}
	failed := box != nil && box.failed
	c.rtsp.mu.Unlock()
	if failed {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, rtsp.ErrNoUDP)
	}
	stream, err := rtsp.Open(ctx, target, o)
	if errors.Is(err, rtsp.ErrNoUDP) {
		c.noUDP(host, true)
	}
	if refusal, ok := errors.AsType[*rtsp.Refusal](err); ok {
		status := http.StatusBadGateway
		switch {
		case refusal.Busy():
			status = http.StatusServiceUnavailable
		case refusal.Status == http.StatusUnauthorized:
			status = http.StatusUnauthorized
		case refusal.Status >= 400 && refusal.Status < 500:
			status = http.StatusBadRequest
		}
		c.rtsp.mu.Lock()
		logger := c.rtsp.logger
		c.rtsp.mu.Unlock()
		if logger != nil {
			logger.Debug("A tuner box refused a channel", "box", parsed.Hostname(), "answer", refusal.Error())
		}
		return rtspAnswer(ctx, target, status, http.NoBody), nil
	}
	switch {
	case errors.Is(err, rtsp.ErrNotMPEGTS):
		return rtspAnswer(ctx, target, http.StatusUnsupportedMediaType, http.NoBody), nil
	case errors.Is(err, rtsp.ErrAddress):
		return rtspAnswer(ctx, target, http.StatusBadRequest, http.NoBody), nil
	}
	if err != nil {
		if errors.Is(err, ErrPublicNetwork) || errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if stream.Transport() == rtsp.TCP && o.Transport == rtsp.UDP {
		c.noUDP(host, false)
	}
	return rtspAnswer(ctx, target, http.StatusOK, stream), nil
}

// noUDP remembers that the UDP of the box at host did not arrive, and
// whether it failed over TCP too, which Polyfin then warns of, once in
// rtspMemory.
func (c *Client) noUDP(host string, failed bool) {
	c.rtsp.mu.Lock()
	defer c.rtsp.mu.Unlock()
	if c.rtsp.boxes == nil {
		c.rtsp.boxes = map[string]*rtspBox{}
	}
	box := c.rtsp.boxes[host]
	if box == nil {
		box = &rtspBox{}
		c.rtsp.boxes[host] = box
	}
	box.tcp, box.failed, box.noUDP = true, failed, c.rtsp.clock()
	if !failed || c.rtsp.logger == nil || !box.warned.IsZero() && c.rtsp.clock().Sub(box.warned) < rtspMemory {
		return
	}
	box.warned = box.noUDP
	name, _, err := net.SplitHostPort(host)
	if err != nil {
		name = host
	}
	c.rtsp.logger.Warn("A tuner box's channels do not reach Polyfin: the box sends them over UDP, which does not arrive, "+
		"and it does not send them over its RTSP connection. Run Polyfin on the host network, give its container an address "+
		"of its own on the local network, or set POLYFIN_RTSP_PORTS and publish those UDP ports; installed on a computer, "+
		"let incoming UDP through its firewall",
		"box", name, "ports", c.rtsp.ports.String())
}

// rtspAnswer is the HTTP answer standing for a channel read over RTSP.
func rtspAnswer(ctx context.Context, target string, status int, body io.ReadCloser) *http.Response {
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	header := http.Header{}
	if status == http.StatusOK {
		header.Set("Content-Type", "video/mp2t")
	}
	return &http.Response{Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), StatusCode: status, Proto: "HTTP/1.1",
		ProtoMajor: 1, ProtoMinor: 1, Header: header, Body: body, ContentLength: -1, Request: request}
}

// RTSPTuners asks the tuner box of address, an rtsp:// address of one of
// its channels on the local network, how many tuners it has: 0 when it
// does not tell (see rtsp.Tuners).
func (c *Client) RTSPTuners(ctx context.Context, address string) (int, error) {
	return rtsp.Tuners(ctx, address, rtsp.Options{Dial: rtsp.Dial(c.rtspDial), UserAgent: c.userAgent})
}
