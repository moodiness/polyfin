// Package rtsp reads the MPEG-TS of a channel from a tuner on the local
// network that serves its channels over RTSP, as cable boxes do: SETUP on
// the channel's address, PLAY, OPTIONS to keep the session alive, and
// TEARDOWN once the stream is no longer read. The stream comes as RTP of
// payload type 33, over UDP or else interleaved on the RTSP connection.
// A generic RTSP server is asked for its session description when it
// refuses SETUP on the address itself, and played when it describes one
// MPEG-TS stream.
package rtsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Dial opens a connection, as (*net.Dialer).DialContext does.
type Dial func(ctx context.Context, network, address string) (net.Conn, error)

// Transport is how RTP comes from the server.
type Transport int

const (
	// UDP is RTP over UDP, to a pair of ports of Polyfin's.
	UDP Transport = iota
	// TCP is RTP interleaved on the RTSP connection.
	TCP
)

func (t Transport) String() string {
	if t == TCP {
		return "tcp"
	}
	return "udp"
}

// Options are how a stream is opened.
type Options struct {
	// Dial connects to the server's RTSP port. It is required.
	Dial Dial
	// Ports are the UDP ports RTP is received on; any when empty.
	Ports Ports
	// UserAgent is sent with every request.
	UserAgent string
	// Transport is the transport tried first. UDP falls back to TCP when
	// the server refuses UDP, or when nothing arrives over it within
	// UDPWait (3 seconds when zero); TCP falls back to nothing.
	Transport Transport
	UDPWait   time.Duration
}

const (
	// defaultUDPWait is how long RTP is waited for over UDP: servers send
	// a packet at least every 100 milliseconds, empty when they have
	// nothing.
	defaultUDPWait = 3 * time.Second
	// answerWait bounds each request's answer.
	answerWait = 10 * time.Second
	// closeWait bounds TEARDOWN as a stream closes.
	closeWait = 2 * time.Second
	// defaultTimeout is a session's timeout when the server names none.
	defaultTimeout = 60 * time.Second
	// readBuffer is the UDP socket's receive buffer: an HD channel is
	// 8 to 15 Mb/s.
	readBuffer = 4 << 20
)

var (
	// ErrAddress reports an address that is not rtsp://host[:port]/...
	ErrAddress = errors.New("not an RTSP address")
	// ErrNoUDP reports a server whose RTP did not arrive over UDP, and
	// that does not send it on its RTSP connection either.
	ErrNoUDP = errors.New("nothing came from the server over UDP, and it does not stream over its RTSP connection")
	// ErrSessionLost reports a session the server ended while it played.
	ErrSessionLost = errors.New("the server ended the session")
	// ErrClosed reports a read of a stream closed.
	ErrClosed = errors.New("read on a closed stream")
)

// errNothingCame is UDP that did not arrive within Options.UDPWait.
var errNothingCame = errors.New("nothing came over UDP")

// Refusal is a server's refusal of a request: its RTSP status and what
// it lacks, as tuner boxes name it in a No-More line ("frontends",
// "sessions", "pids"), if anything.
type Refusal struct {
	Status  int
	Missing string
}

func (r *Refusal) Error() string {
	if r.Missing != "" {
		return fmt.Sprintf("RTSP %d (no more %s)", r.Status, r.Missing)
	}
	return fmt.Sprintf("RTSP %d", r.Status)
}

// Busy reports a refusal for want of a tuner or of bandwidth: 503 or 453.
func (r *Refusal) Busy() bool { return r.Status == 503 || r.Status == 453 }

// unsupportedTransport is RTSP's status for a transport the server does
// not serve.
const unsupportedTransport = 461

// Stream is the MPEG-TS of a session playing. Read gives the payloads of
// its RTP packets, in the order they come; Close sends TEARDOWN, given
// closeWait whatever ended, then closes its connections. The context
// Open was given ending ends the stream too: Read then returns its error,
// as an HTTP body does.
type Stream struct {
	transport Transport
	ctl       *control
	dial      func(ctx context.Context) (*control, error)
	session   string
	timeout   time.Duration
	// play is the address PLAY, OPTIONS and TEARDOWN go to.
	play string
	// rtp and rtcp are the UDP ports of a stream over UDP; box is the
	// server's address, the only one RTP is taken from, and port its RTP
	// port, 0 when it did not say.
	rtp, rtcp *net.UDPConn
	box       netip.Addr
	port      uint16
	// channel is the interleaved channel of RTP over TCP.
	channel byte

	data    chan []byte
	pending []byte
	// first is closed once a datagram came from the server.
	first     chan struct{}
	firstOnce sync.Once
	// pumped is closed when the TCP pump sees the answer to TEARDOWN
	// or the connection ends.
	pumped chan struct{}

	// life ends with the stream, and the requests it bounds.
	life       context.Context
	cancelLife context.CancelFunc
	done       chan struct{}
	closed     chan struct{}
	endOnce    sync.Once
	mu         sync.Mutex
	err        error
	stop       func() bool
	ctlMu      sync.Mutex
}

// Open plays the channel at address, as its list gives it: SETUP is sent
// on that address byte for byte. ctx bounds the opening and the stream
// then. A refusal of the server is a *Refusal.
func Open(ctx context.Context, address string, o Options) (*Stream, error) {
	target, err := parse(address)
	if err != nil {
		return nil, err
	}
	if o.UDPWait <= 0 {
		o.UDPWait = defaultUDPWait
	}
	s, err := open(ctx, target, address, o.Transport, o)
	if o.Transport == UDP {
		var refusal *Refusal
		switch {
		case errors.As(err, &refusal) && refusal.Status == unsupportedTransport, errors.Is(err, errNothingCame), errors.Is(err, ErrNoPorts):
			// Ports all taken, or UDP refused or silent: the RTSP
			// connection may carry the stream.
			nothing, noPorts := errors.Is(err, errNothingCame), errors.Is(err, ErrNoPorts)
			s, err = open(ctx, target, address, TCP, o)
			switch {
			case noPorts && err != nil && ctx.Err() == nil && !(errors.As(err, &refusal) && refusal.Busy()):
				err = ErrNoPorts
			case nothing && err != nil && ctx.Err() == nil && !(errors.As(err, &refusal) && refusal.Busy()):
				err = ErrNoUDP
			}
		}
	} else if refusal := (*Refusal)(nil); errors.As(err, &refusal) && refusal.Status == unsupportedTransport {
		err = ErrNoUDP
	}
	return s, err
}

// parse checks an RTSP address.
func parse(address string) (*url.URL, error) {
	target, err := url.Parse(address)
	if err != nil || !strings.EqualFold(target.Scheme, "rtsp") || target.Hostname() == "" || target.User != nil {
		return nil, ErrAddress
	}
	return target, nil
}

// hostPort is the RTSP port of the server of target, 554 when it names
// none.
func hostPort(target *url.URL) string {
	return net.JoinHostPort(target.Hostname(), cmpOr(target.Port(), "554"))
}

// open sets up a session over transport and plays it. A server that
// refuses SETUP on the address itself is asked for its description (see
// described).
func open(ctx context.Context, target *url.URL, address string, transport Transport, o Options) (*Stream, error) {
	dial := func(ctx context.Context) (*control, error) {
		conn, err := o.Dial(ctx, "tcp", hostPort(target))
		if err != nil {
			return nil, err
		}
		return newControl(conn, o.UserAgent), nil
	}
	ctl, err := dial(ctx)
	if err != nil {
		return nil, err
	}
	s := &Stream{transport: transport, ctl: ctl, dial: dial, data: make(chan []byte, 1024), first: make(chan struct{}),
		pumped: make(chan struct{}), done: make(chan struct{}), closed: make(chan struct{})}
	s.life, s.cancelLife = context.WithCancel(context.Background())
	ok := false
	defer func() {
		if !ok {
			s.cancelLife()
			close(s.done)
			s.release()
		}
	}()
	remote, _ := netip.ParseAddrPort(ctl.conn.RemoteAddr().String())
	s.box = remote.Addr().Unmap()
	if transport == UDP {
		local, _ := netip.ParseAddrPort(ctl.conn.LocalAddr().String())
		if s.rtp, s.rtcp, err = listenPair(local.Addr().Unmap(), o.Ports); err != nil {
			return nil, err
		}
	}
	a, err := s.setup(ctx, address)
	var refusal *Refusal
	if errors.As(err, &refusal) && described(refusal) {
		// A generic server may take SETUP only on what it describes.
		var control string
		if control, err = s.describe(ctx, target); err != nil {
			if !errors.Is(err, ErrNotMPEGTS) {
				err = refusal
			}
			return nil, err
		}
		a, err = s.setup(ctx, control)
	}
	if err != nil {
		return nil, err
	}
	if err := s.accept(a, target, address); err != nil {
		return nil, err
	}
	if transport == UDP {
		go s.receive()
		if s.port != 0 {
			_, _ = s.rtp.WriteToUDPAddrPort(punch, netip.AddrPortFrom(s.box, s.port))
		}
	}
	a, err = s.ctl.exchange(ctx, answerWait, "PLAY", s.play, header{"Session", s.session})
	if err == nil && a.status != 200 {
		err = refusalOf(a)
	}
	if err != nil {
		s.teardown(false)
		return nil, err
	}
	if transport == UDP {
		wait := time.NewTimer(o.UDPWait)
		defer wait.Stop()
		select {
		case <-s.first:
		case <-wait.C:
			s.teardown(false)
			return nil, errNothingCame
		case <-ctx.Done():
			s.teardown(false)
			return nil, ctx.Err()
		}
	}
	if transport == TCP {
		go s.pump()
	}
	stop := context.AfterFunc(ctx, func() { s.end(ctx.Err()) })
	s.mu.Lock()
	s.stop = stop
	s.mu.Unlock()
	go s.keepAlive()
	ok = true
	return s, nil
}

// described reports a refusal of SETUP that a generic server answers when
// it takes SETUP only on what DESCRIBE names: not a busy server's, nor a
// refused transport's, nor a refused login's.
func described(r *Refusal) bool {
	return r.Status >= 400 && r.Status < 500 && !r.Busy() && r.Status != unsupportedTransport && r.Status != 401
}

// describe asks the server for its description of target, and returns
// the address of its single MPEG-TS stream (see mpegTSControl).
func (s *Stream) describe(ctx context.Context, target *url.URL) (string, error) {
	a, err := s.ctl.exchange(ctx, answerWait, "DESCRIBE", target.String(), header{"Accept", "application/sdp"})
	if err != nil {
		return "", err
	}
	if a.status != 200 {
		return "", refusalOf(a)
	}
	d := parseDescription(a.body)
	if d.tuners > 0 {
		// A tuner box describes the streams it plays for others: its
		// refusal of the tuning stands.
		return "", errBoxDescription
	}
	base := target
	for _, name := range []string{"Content-Base", "Content-Location"} {
		if parsed, err := url.Parse(strings.TrimSpace(a.header.Get(name))); err == nil && parsed.IsAbs() && parsed.Host == target.Host {
			base = parsed
			break
		}
	}
	return mpegTSControl(d, base)
}

// errBoxDescription is a description of a tuner box, which is no stream
// to set up instead of the one the box refused.
var errBoxDescription = errors.New("the server is a tuner box")

// setup sends SETUP on address over the stream's transport.
func (s *Stream) setup(ctx context.Context, address string) (answer, error) {
	transport := "RTP/AVP/TCP;unicast;interleaved=0-1"
	if s.transport == UDP {
		port := s.rtp.LocalAddr().(*net.UDPAddr).Port
		transport = fmt.Sprintf("RTP/AVP;unicast;client_port=%d-%d", port, port+1)
	}
	a, err := s.ctl.exchange(ctx, answerWait, "SETUP", address, header{"Transport", transport})
	if err == nil && a.status != 200 {
		err = refusalOf(a)
	}
	return a, err
}

// accept reads the answer to SETUP: the session, its timeout, the
// address to play it at, and where RTP comes from.
func (s *Stream) accept(a answer, target *url.URL, address string) error {
	session, parameters, _ := strings.Cut(a.header.Get("Session"), ";")
	if s.session = strings.TrimSpace(session); s.session == "" {
		return fmt.Errorf("%w: SETUP answered no session", ErrNotRTSP)
	}
	s.timeout = defaultTimeout
	for parameter := range strings.SplitSeq(parameters, ";") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(parameter), "timeout="); ok {
			if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
				// A timeout past an hour would overflow, or never
				// keep the session alive.
				s.timeout = time.Duration(min(seconds, 3600)) * time.Second
			}
		}
	}
	// A tuner box names its stream in a header whose name ends with
	// "streamID", which is then played at rtsp://host/stream=id; a
	// generic server plays its own address.
	s.play = address
	if id := streamID(a); id != "" {
		s.play = (&url.URL{Scheme: "rtsp", Host: target.Host, Path: "/stream=" + id}).String()
	} else if base, err := url.Parse(strings.TrimSpace(a.header.Get("Content-Base"))); err == nil && base.IsAbs() && base.Host == target.Host {
		s.play = base.String()
	}
	for parameter := range strings.SplitSeq(a.header.Get("Transport"), ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(parameter), "=")
		first, _, _ := strings.Cut(value, "-")
		n, err := strconv.Atoi(first)
		switch {
		case err != nil:
		case name == "server_port" && n > 0 && n < 65536:
			s.port = uint16(n)
		case name == "interleaved" && n >= 0 && n < 256:
			s.channel = byte(n)
		}
	}
	return nil
}

// streamID is the stream a tuner box names in its answer to SETUP, in a
// header whose name ends with "streamID", whatever its case: the first
// such name in sorted order; empty when it names none.
func streamID(a answer) string {
	for _, name := range slices.Sorted(maps.Keys(a.header)) {
		if values := a.header[name]; strings.HasSuffix(strings.ToLower(name), "streamid") && len(values) > 0 {
			return strings.TrimSpace(values[0])
		}
	}
	return ""
}

// refusalOf is the refusal an answer that is not a success is.
func refusalOf(a answer) *Refusal {
	r := &Refusal{Status: a.status, Missing: strings.TrimSpace(a.header.Get("No-More"))}
	if r.Missing == "" {
		for line := range strings.SplitSeq(string(a.body), "\n") {
			if name, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "No-More") {
				r.Missing = strings.TrimSpace(value)
			}
		}
	}
	r.Missing = cut(strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			return c
		}
		return -1
	}, r.Missing), 20)
	return r
}

// receive reads RTP from the server over UDP until the stream ends: the
// datagrams of any other address, or of another port than the one the
// server named, are dropped.
func (s *Stream) receive() {
	_ = s.rtp.SetReadBuffer(readBuffer)
	buffer := make([]byte, 64<<10)
	for {
		n, from, err := s.rtp.ReadFromUDPAddrPort(buffer)
		if err != nil {
			return
		}
		if from.Addr().Unmap() != s.box || s.port != 0 && from.Port() != s.port {
			continue
		}
		s.firstOnce.Do(func() { close(s.first) })
		if !s.deliver(buffer[:n]) {
			return
		}
	}
}

// pump reads the RTSP connection of a stream over TCP until it ends: RTP
// on the stream's channel, and answers, which a session lost ends the
// stream with.
func (s *Stream) pump() {
	for {
		a, err := s.ctl.read(func(channel byte, packet []byte) {
			if channel == s.channel {
				s.deliver(packet)
			}
		})
		if err != nil {
			// A reset is a session lost; the end of the connection, an
			// end.
			cause := error(io.EOF)
			if !errors.Is(err, io.EOF) {
				cause = fmt.Errorf("%w: %w", ErrSessionLost, err)
			}
			close(s.pumped)
			s.end(cause)
			return
		}
		if a.status == 454 || a.status == 408 {
			close(s.pumped)
			s.end(ErrSessionLost)
			return
		}
		// Discard keep-alive replies as they come. Queuing them could
		// leave no room for the one answer Close waits for.
		if last := s.ctl.teardown.Load(); last != 0 {
			if n, _ := strconv.ParseInt(strings.TrimSpace(a.header.Get("CSeq")), 10, 64); n == last {
				close(s.pumped)
				return
			}
		}
	}
}

// deliver hands the MPEG-TS of an RTP packet to Read; false once the
// stream ended.
func (s *Stream) deliver(packet []byte) bool {
	ts, ok := payload(packet)
	if !ok || len(ts) == 0 {
		return true
	}
	select {
	case s.data <- append([]byte(nil), ts...):
		return true
	case <-s.done:
		return false
	}
}

// keepAlive sends OPTIONS with the session at half its timeout, until
// the stream ends. A session the server no longer knows ends the stream.
func (s *Stream) keepAlive() {
	tick := time.NewTicker(s.timeout / 2)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
		}
		if s.transport == TCP {
			// The pump reads the answer.
			_, _ = s.ctl.write("OPTIONS", s.play, header{"Session", s.session})
			continue
		}
		a, err := s.request(s.life, "OPTIONS")
		if err == nil && (a.status == 454 || a.status == 408) {
			go s.end(ErrSessionLost)
			return
		}
	}
}

// request sends a request on the session, and reads its answer: the
// server may have closed the RTSP connection since the last request,
// which is opened again then. Over TCP, it is sent before the pump reads
// the connection.
func (s *Stream) request(ctx context.Context, method string) (answer, error) {
	s.ctlMu.Lock()
	defer s.ctlMu.Unlock()
	if err := ctx.Err(); err != nil {
		return answer{}, err
	}
	a, err := s.ctl.exchange(ctx, answerWait, method, s.play, header{"Session", s.session})
	if err == nil || ctx.Err() != nil {
		return a, err
	}
	ctl, derr := s.dial(ctx)
	if derr != nil {
		return a, err
	}
	_ = s.ctl.conn.Close()
	s.ctl = ctl
	return s.ctl.exchange(ctx, answerWait, method, s.play, header{"Session", s.session})
}

// teardown ends the session, within closeWait. Over TCP while the pump
// reads the connection, the pump stops on the answer.
func (s *Stream) teardown(pumped bool) {
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	if !pumped {
		_, _ = s.request(ctx, "TEARDOWN")
		return
	}
	// Bound a keep-alive still writing as well as TEARDOWN itself.
	deadline, _ := ctx.Deadline()
	_ = s.ctl.conn.SetWriteDeadline(deadline)
	if _, err := s.ctl.write("TEARDOWN", s.play, header{"Session", s.session}); err != nil {
		return
	}
	select {
	case <-s.pumped:
	case <-ctx.Done():
	}
}

// release closes the stream's connections.
func (s *Stream) release() {
	s.ctlMu.Lock()
	_ = s.ctl.conn.Close()
	s.ctlMu.Unlock()
	if s.rtp != nil {
		_ = s.rtp.Close()
		_ = s.rtcp.Close()
	}
}

// end ends the stream with cause, which Read returns from then on: it
// sends TEARDOWN, unless the server ended the session, then closes the
// stream's connections. It returns once that is done, whoever ended the
// stream first.
func (s *Stream) end(cause error) {
	s.endOnce.Do(func() {
		s.mu.Lock()
		s.err = cause
		stop := s.stop
		s.mu.Unlock()
		close(s.done)
		s.cancelLife()
		if stop != nil {
			stop()
		}
		if !errors.Is(cause, io.EOF) && !errors.Is(cause, ErrSessionLost) {
			s.teardown(s.transport == TCP)
		}
		s.release()
		close(s.closed)
	})
	<-s.closed
}

// Read reads the stream's MPEG-TS. Once the stream ended, it returns why,
// whatever came before.
func (s *Stream) Read(p []byte) (int, error) {
	for {
		select {
		case <-s.done:
			s.pending = nil
			s.mu.Lock()
			defer s.mu.Unlock()
			return 0, s.err
		default:
		}
		if len(s.pending) > 0 {
			n := copy(p, s.pending)
			s.pending = s.pending[n:]
			return n, nil
		}
		select {
		case s.pending = <-s.data:
		case <-s.done:
		}
	}
}

// Close ends the session with TEARDOWN and closes the stream.
func (s *Stream) Close() error {
	s.end(ErrClosed)
	return nil
}

// Transport is the transport the stream plays over.
func (s *Stream) Transport() Transport { return s.transport }

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
