// Package rtsptest runs a fake tuner box for tests, which serves its
// channels over RTSP as cable boxes do: SETUP with the channel's tuning in
// its address, PLAY of the stream it names, OPTIONS keeping the session
// alive, TEARDOWN. It sends MPEG-TS over RTP, by UDP to the client's port
// or interleaved on the RTSP connection, from the loopback interface. It
// can stand for a busy box, a box without signal, a box whose UDP never
// arrives, and a generic RTSP server that takes SETUP only on what
// DESCRIBE names.
package rtsptest

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Options describe a box.
type Options struct {
	// Tuners is how many sessions it plays at once, 4 when 0: SETUP
	// beyond them is answered 503 with No-More: frontends.
	Tuners int
	// TellTuners has DESCRIBE on its root answer its tuners in the
	// session name, as boxes do.
	TellTuners bool
	// Timeout is the session timeout it announces and keeps, 60 seconds
	// when 0: a session without a request for that long ends.
	Timeout time.Duration
	// Transports are those it serves, "udp" and "tcp": SETUP asking for
	// another is answered 461. Only "udp" when empty.
	Transports []string
	// NoUDP takes SETUP over UDP, but its datagrams never arrive, as
	// through a NAT that drops them.
	NoUDP bool
	// NoSignal sends nothing but an empty RTP packet every 100 ms.
	NoSignal bool
	// Refuse is the status SETUP is answered with, 0 for none.
	Refuse int
	// CloseOnTCP closes the RTSP connection on a SETUP asking for TCP,
	// as a box that does not stream over it may.
	CloseOnTCP bool
	// PayloadType is the RTP payload type it sends, 33 when 0.
	PayloadType byte
	// ContentBase is the Content-Base a generic server's description
	// names, the request's address when empty.
	ContentBase string
	// DescribesStreams refuses SETUP on a tuning with 404, as a box may,
	// and describes, at any address, its tuners and the stream it plays
	// for another client, stream=7, which it would set up.
	DescribesStreams bool
	// ResetAfterPlay resets the RTSP connection a moment after PLAY.
	ResetAfterPlay bool
	// Generic stands for a generic RTSP server: SETUP on anything but the
	// media its description names is answered 455, and DESCRIBE answers
	// that description, whose media are Media.
	Generic bool
	// Media are the m= and a= lines of a generic server's media; one
	// MPEG-TS stream over RTP when empty.
	Media string
	// Stream is the MPEG-TS it sends, in a loop; Counted(2000) when nil.
	Stream []byte
}

// Request is a request the box was sent.
type Request struct {
	Method, URI string
	// Transport is the Transport line of a SETUP, Session the session a
	// request names.
	Transport, Session string
}

// Box is a running fake box.
type Box struct {
	// Host is where it takes RTSP, 127.0.0.1:port.
	Host string

	options  Options
	listener net.Listener
	udp      *net.UDPConn
	stream   []byte

	mu       sync.Mutex
	requests []Request
	sessions map[string]*session
	most     int
	last     int
	punches  int
	closed   chan struct{}
}

// session is a session the box set up.
type session struct {
	id, streamID string
	tcp          bool
	client       netip.AddrPort
	conn         *conn
	channel      byte
	seen         time.Time
	playing      bool
	stop         chan struct{}
}

// conn is an RTSP connection, written by its answers and its frames.
type conn struct {
	mu sync.Mutex
	c  net.Conn
}

func (c *conn) write(b []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := c.c.Write(b)
	return err
}

// Start runs a box until the test ends.
func Start(t testing.TB, o Options) *Box {
	t.Helper()
	if o.Tuners == 0 {
		o.Tuners = 4
	}
	if o.Timeout == 0 {
		o.Timeout = 60 * time.Second
	}
	if len(o.Transports) == 0 {
		o.Transports = []string{"udp"}
	}
	if o.Stream == nil {
		o.Stream = Counted(2000)
	}
	if o.PayloadType == 0 {
		o.PayloadType = 33
	}
	if o.Media == "" {
		o.Media = "m=video 0 RTP/AVP 33\r\na=control:trackID=1\r\n"
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	b := &Box{Host: listener.Addr().String(), options: o, listener: listener, udp: udp, stream: o.Stream, sessions: map[string]*session{},
		closed: make(chan struct{})}
	t.Cleanup(b.close)
	go b.accept()
	go b.readUDP()
	go b.expire()
	return b
}

// Counted is an MPEG-TS stream of n packets of a PID of no programme,
// each numbered in its first payload bytes, so that a test tells their
// order.
func Counted(n int) []byte {
	stream := make([]byte, 0, n*188)
	for i := range n {
		packet := make([]byte, 188)
		packet[0], packet[1], packet[2], packet[3] = 0x47, 0x01, 0x00, 0x10|byte(i&0x0f)
		binary.BigEndian.PutUint32(packet[4:], uint32(i))
		stream = append(stream, packet...)
	}
	return stream
}

// URL is the address of a channel of the box: rtsp://host/?query.
func (b *Box) URL(query string) string { return "rtsp://" + b.Host + "/?" + query }

// Requests are the requests the box was sent, in order.
func (b *Box) Requests() []Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.requests)
}

// Sessions are how many sessions hold a tuner now, and the most that
// did at once.
func (b *Box) Sessions() (now, most int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.sessions), b.most
}

// Punches counts the datagrams clients sent the box's RTP port.
func (b *Box) Punches() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.punches
}

// Stranger sends an RTP packet carrying payload to the RTP port of each
// session over UDP, from another socket than the box's own.
func (b *Box) Stranger(payload []byte) error {
	stranger, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	defer stranger.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.sessions {
		if !s.tcp {
			if _, err := stranger.WriteToUDPAddrPort(rtp(33, 0, payload), s.client); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *Box) close() {
	close(b.closed)
	_ = b.listener.Close()
	_ = b.udp.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, s := range b.sessions {
		b.endLocked(id, s)
	}
}

func (b *Box) accept() {
	for {
		c, err := b.listener.Accept()
		if err != nil {
			return
		}
		go b.serve(&conn{c: c})
	}
}

func (b *Box) readUDP() {
	buffer := make([]byte, 2048)
	for {
		if _, _, err := b.udp.ReadFromUDPAddrPort(buffer); err != nil {
			return
		}
		b.mu.Lock()
		b.punches++
		b.mu.Unlock()
	}
}

// expire ends the sessions without a request within their timeout.
func (b *Box) expire() {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-b.closed:
			return
		case <-tick.C:
		}
		b.mu.Lock()
		for id, s := range b.sessions {
			if time.Since(s.seen) > b.options.Timeout {
				b.endLocked(id, s)
			}
		}
		b.mu.Unlock()
	}
}

// endLocked ends a session; the caller holds b.mu.
func (b *Box) endLocked(id string, s *session) {
	close(s.stop)
	delete(b.sessions, id)
}

func (b *Box) serve(c *conn) {
	defer c.c.Close()
	r := textproto.NewReader(bufio.NewReader(c.c))
	var owned []string
	defer func() {
		// A session over TCP ends with its connection.
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, id := range owned {
			if s, ok := b.sessions[id]; ok {
				b.endLocked(id, s)
			}
		}
	}()
	for {
		line, err := r.ReadLine()
		if err != nil {
			return
		}
		if line == "" {
			continue
		}
		header, err := r.ReadMIMEHeader()
		if err != nil {
			return
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return
		}
		request := Request{Method: fields[0], URI: fields[1], Transport: header.Get("Transport")}
		request.Session, _, _ = strings.Cut(header.Get("Session"), ";")
		b.mu.Lock()
		b.requests = append(b.requests, request)
		b.mu.Unlock()
		if b.options.CloseOnTCP && request.Method == "SETUP" && strings.HasPrefix(request.Transport, "RTP/AVP/TCP") {
			return
		}
		status, extra, body := b.answer(c, request, &owned)
		var out bytes.Buffer
		fmt.Fprintf(&out, "RTSP/1.0 %d %s\r\nCSeq: %s\r\n", status, reason(status), header.Get("CSeq"))
		for _, h := range extra {
			fmt.Fprintf(&out, "%s: %s\r\n", h[0], h[1])
		}
		if body != "" {
			fmt.Fprintf(&out, "Content-Type: application/sdp\r\nContent-Length: %d\r\n", len(body))
		}
		out.WriteString("\r\n")
		out.WriteString(body)
		if c.write(out.Bytes()) != nil {
			return
		}
		if b.options.ResetAfterPlay && request.Method == "PLAY" {
			go func() {
				time.Sleep(200 * time.Millisecond)
				if tcp, ok := c.c.(*net.TCPConn); ok {
					_ = tcp.SetLinger(0)
				}
				_ = c.c.Close()
			}()
		}
	}
}

// answer answers a request: its status, its headers and its body.
func (b *Box) answer(c *conn, request Request, owned *[]string) (int, [][2]string, string) {
	o := b.options
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.sessions[request.Session]
	if s != nil {
		s.seen = time.Now()
	}
	sessionHeader := func(s *session) [2]string {
		return [2]string{"Session", fmt.Sprintf("%s;timeout=%d", s.id, int(o.Timeout/time.Second))}
	}
	switch request.Method {
	case "OPTIONS":
		if request.Session != "" && s == nil {
			return 454, nil, ""
		}
		return 200, [][2]string{{"Public", "OPTIONS, DESCRIBE, SETUP, PLAY, TEARDOWN"}}, ""
	case "DESCRIBE":
		address, err := netip.ParseAddrPort(b.Host)
		if err != nil {
			return 500, nil, ""
		}
		head := fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\n", address.Addr())
		switch {
		case o.DescribesStreams:
			return 200, nil, head + fmt.Sprintf("s=TunerBox:1 0,0,%d\r\nt=0 0\r\nm=video 0 RTP/AVP 33\r\na=control:stream=7\r\n", o.Tuners)
		case o.Generic:
			base := strings.TrimSuffix(request.URI, "/") + "/"
			if o.ContentBase != "" {
				base = o.ContentBase
			}
			return 200, [][2]string{{"Content-Base", base}}, head + "s=Stream\r\nt=0 0\r\na=control:*\r\n" + o.Media
		case o.TellTuners && strings.TrimSuffix(request.URI, "/") == "rtsp://"+b.Host:
			return 200, nil, head + fmt.Sprintf("s=TunerBox:1 0,0,%d\r\nt=0 0\r\n", o.Tuners)
		}
		return 404, nil, ""
	case "SETUP":
		if o.Refuse != 0 {
			return o.Refuse, nil, ""
		}
		if o.DescribesStreams && !strings.HasSuffix(request.URI, "/stream=7") {
			return 404, nil, ""
		}
		if o.Generic && !strings.HasSuffix(request.URI, "/trackID=1") {
			return 455, nil, ""
		}
		tcp := strings.HasPrefix(request.Transport, "RTP/AVP/TCP")
		if !slices.Contains(o.Transports, map[bool]string{true: "tcp", false: "udp"}[tcp]) {
			return 461, nil, ""
		}
		if len(b.sessions) >= o.Tuners {
			return 503, [][2]string{{"No-More", "frontends"}}, ""
		}
		b.last++
		s := &session{id: strconv.Itoa(1000 + b.last), streamID: strconv.Itoa(b.last), tcp: tcp, conn: c, seen: time.Now(), stop: make(chan struct{})}
		local := b.udp.LocalAddr().(*net.UDPAddr).Port
		var transport string
		if tcp {
			transport = "RTP/AVP/TCP;unicast;interleaved=0-1"
			*owned = append(*owned, s.id)
		} else {
			first, ok := clientPort(request.Transport)
			if !ok {
				return 400, nil, ""
			}
			// As boxes do, RTP goes to the address RTSP came from.
			client, _ := netip.ParseAddrPort(c.c.RemoteAddr().String())
			source, _ := netip.ParseAddrPort(c.c.LocalAddr().String())
			s.client = netip.AddrPortFrom(client.Addr().Unmap(), uint16(first))
			transport = fmt.Sprintf("RTP/AVP;unicast;client_port=%d-%d;source=%s;server_port=%d-%d", first, first+1, source.Addr().Unmap(), local, local+1)
		}
		b.sessions[s.id] = s
		b.most = max(b.most, len(b.sessions))
		headers := [][2]string{sessionHeader(s), {"Transport", transport}}
		if !o.Generic {
			headers = append(headers, [2]string{"Box.streamID", s.streamID})
		}
		return 200, headers, ""
	case "PLAY":
		if s == nil {
			return 454, nil, ""
		}
		if !o.Generic && !strings.HasSuffix(request.URI, "/stream="+s.streamID) {
			return 404, nil, ""
		}
		if !s.playing {
			s.playing = true
			go b.send(s)
		}
		return 200, [][2]string{sessionHeader(s)}, ""
	case "TEARDOWN":
		if s == nil {
			return 454, nil, ""
		}
		b.endLocked(s.id, s)
		return 200, nil, ""
	}
	return 501, nil, ""
}

// clientPort reads the first client port of a Transport line.
func clientPort(transport string) (int, bool) {
	for parameter := range strings.SplitSeq(transport, ";") {
		if ports, ok := strings.CutPrefix(parameter, "client_port="); ok {
			first, _, _ := strings.Cut(ports, "-")
			n, err := strconv.Atoi(first)
			return n, err == nil && n > 0 && n < 65535
		}
	}
	return 0, false
}

// send sends a session's stream until it ends: 7 packets in each RTP
// packet, about 8 Mb/s; empty RTP packets without signal.
func (b *Box) send(s *session) {
	const perPacket = 7 * 188
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	at := 0
	sequence := uint16(0)
	for {
		select {
		case <-s.stop:
			return
		case <-tick.C:
		}
		bursts := 8
		if b.options.NoSignal {
			bursts = 1
		}
		for range bursts {
			var chunk []byte
			if !b.options.NoSignal {
				if at+perPacket > len(b.stream) {
					at = 0
				}
				chunk = b.stream[at:min(at+perPacket, len(b.stream))]
				at += len(chunk)
			}
			sequence++
			packet := rtp(b.options.PayloadType, sequence, chunk)
			switch {
			case s.tcp:
				frame := append([]byte{'$', s.channel, byte(len(packet) >> 8), byte(len(packet))}, packet...)
				if s.conn.write(frame) != nil {
					return
				}
			case b.options.NoUDP:
			default:
				if _, err := b.udp.WriteToUDPAddrPort(packet, s.client); errors.Is(err, net.ErrClosed) {
					return
				}
			}
		}
		if b.options.NoSignal {
			// About every 100 ms.
			select {
			case <-s.stop:
				return
			case <-time.After(90 * time.Millisecond):
			}
		}
	}
}

// rtp is an RTP packet of payload type kind carrying payload.
func rtp(kind byte, sequence uint16, payload []byte) []byte {
	packet := make([]byte, 12, 12+len(payload))
	packet[0], packet[1] = 0x80, kind
	binary.BigEndian.PutUint16(packet[2:], sequence)
	binary.BigEndian.PutUint32(packet[8:], 0x504f4c59)
	return append(packet, payload...)
}

func reason(status int) string {
	switch status {
	case 200:
		return "OK"
	case 400:
		return "Bad Request"
	case 404:
		return "Not Found"
	case 454:
		return "Session Not Found"
	case 455:
		return "Method Not Valid in This State"
	case 461:
		return "Unsupported Transport"
	case 503:
		return "Service Unavailable"
	}
	return "Status"
}
