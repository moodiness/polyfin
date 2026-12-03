package rtsp

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The MPEG-TS of an RTP packet is what follows its header, its
// contributing sources and its extension, without its padding; packets
// of another type or version, or of a payload that is not whole MPEG-TS
// packets, carry none.
func TestRTPPayloadsAreTakenOutWhateverTheirHeader(t *testing.T) {
	t.Parallel()
	ts := bytes.Repeat([]byte{0x47, 1, 2, 3}, 47)
	header := []byte{0x80, 33, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0}
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	for _, c := range []struct {
		name   string
		packet []byte
		want   []byte
		ok     bool
	}{
		{"plain", join(header, ts), ts, true},
		{"two contributing sources", join([]byte{0x82, 33}, header[2:], make([]byte, 8), ts), ts, true},
		{"an extension", join([]byte{0x90, 33}, header[2:], []byte{0xbe, 0xde, 0, 2}, make([]byte, 8), ts), ts, true},
		{"padding", join([]byte{0xa0, 33}, header[2:], ts, []byte{0, 0, 3}), ts, true},
		{"the marker bit", join([]byte{0x80, 0x80 | 33}, header[2:], ts), ts, true},
		{"empty", header, []byte{}, true},
		{"odd length", join(header, ts[:100]), nil, false},
		{"another type", join([]byte{0x80, 14}, header[2:], ts), nil, false},
		{"a dynamic type", join([]byte{0x80, 97}, header[2:], ts), ts, true},
		{"version 1", join([]byte{0x40, 33}, header[2:], ts), nil, false},
		{"short", header[:8], nil, false},
		{"padding past the payload", join([]byte{0xa0, 33}, header[2:], []byte{200}), nil, false},
		{"an extension past the end", join([]byte{0x90, 33}, header[2:], []byte{0xbe, 0xde, 0, 9}), nil, false},
	} {
		got, ok := payload(c.packet)
		if ok != c.ok || !bytes.Equal(got, c.want) {
			t.Errorf("%s: %d bytes, %v", c.name, len(got), ok)
		}
	}
}

// A tuner box's session name tells its tuners; a description's single
// MPEG-TS media is set up at its address, relative to the description's.
func TestDescriptionsTellTunersAndTheStream(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{"Box:1 0,0,4": 4, "Box:1 2,2,0": 4, "Box:1 4": 4, "Stream": 0,
		"Box:1 x": 0, "Box 1 2": 0, "Live stream": 0} {
		if got := tunersOf(name); got != want {
			t.Errorf("%q: %d", name, got)
		}
	}
	d := parseDescription([]byte("v=0\r\ns=Stream\r\nt=0 0\r\nm=video 0 RTP/AVP 33\r\na=control:trackID=1\r\n"))
	base, _ := parse("rtsp://192.168.1.9/live/one?x=1")
	if got, err := mpegTSControl(d, base); err != nil || got != "rtsp://192.168.1.9/live/one/trackID=1" {
		t.Errorf("relative: %q, %v", got, err)
	}
	d.media[0].control = "rtsp://192.168.1.9/other"
	if got, err := mpegTSControl(d, base); err != nil || got != "rtsp://192.168.1.9/other" {
		t.Errorf("absolute: %q, %v", got, err)
	}
	d = parseDescription([]byte("v=0\r\ns=x\r\nm=video 0 RTP/AVP 97\r\na=rtpmap:97 MP2T/90000\r\n"))
	if got, err := mpegTSControl(d, base); err != nil || got != base.String() {
		t.Errorf("a dynamic MP2T type without control: %q, %v", got, err)
	}
}

// A box's tuners past maxTuners are unknown, and of several headers that
// name the stream, the first by name is taken, whatever their order.
func TestOddTunersAndStreamsAreReadOneWay(t *testing.T) {
	t.Parallel()
	if n := tunersOf("Box:1 " + strings.Repeat("1000,", 10) + "1"); n != 0 {
		t.Errorf("a total past the bound: %d", n)
	}
	for range 20 {
		a := answer{header: textproto.MIMEHeader{"B.streamid": {"2"}, "A.streamid": {"1"}, "C.streamid": {"3"}}}
		if id := streamID(a); id != "1" {
			t.Fatalf("stream %q", id)
		}
	}
}

// A session's timeout is kept within an hour, which no ticker overflows;
// none, or one that is no positive number, is a minute.
func TestASessionTimeoutIsKeptWithinAnHour(t *testing.T) {
	t.Parallel()
	target, _ := url.Parse("rtsp://192.168.1.9/?freq=330")
	for value, want := range map[string]time.Duration{"60": time.Minute, "10000000000": time.Hour, "0": defaultTimeout, "-5": defaultTimeout} {
		s := &Stream{}
		a := answer{status: 200, header: textproto.MIMEHeader{"Session": {"7;timeout=" + value}}}
		if err := s.accept(a, target, target.String()); err != nil || s.timeout != want {
			t.Errorf("timeout=%s: %s, %v", value, s.timeout, err)
		}
	}
}

// An answer's head is bounded: a line past the connection's buffer, or
// more headers than maxHeaders, is no RTSP.
func TestAnAnswersHeadIsBounded(t *testing.T) {
	t.Parallel()
	long := "RTSP/1.0 200 OK\r\nCSeq: 1\r\nX-Long: " + strings.Repeat("x", 70<<10) + "\r\n\r\n"
	var many strings.Builder
	many.WriteString("RTSP/1.0 200 OK\r\n")
	for i := range maxHeaders + 1 {
		fmt.Fprintf(&many, "X-H%d: v\r\n", i)
	}
	many.WriteString("\r\n")
	for name, head := range map[string]string{"a long line": long, "many headers": many.String()} {
		client, server := net.Pipe()
		go func() {
			_, _ = server.Write([]byte(head))
			_ = server.Close()
		}()
		if _, err := newControl(client, "").read(nil); !errors.Is(err, ErrNotRTSP) {
			t.Errorf("%s: %v", name, err)
		}
		_ = client.Close()
	}
}
