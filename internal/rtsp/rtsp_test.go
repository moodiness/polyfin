package rtsp_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/rtsp"
	"github.com/moodiness/polyfin/internal/rtsp/rtsptest"
)

// channel is the tuning of a channel, as lists write it.
const channel = "freq=330&bw=8&msys=dvbc&mtype=256qam&sr=6900&specinv=0&pids=0,16,17,18,20,256,257"

func options(transport rtsp.Transport) rtsp.Options {
	return rtsp.Options{Dial: new(net.Dialer).DialContext, UserAgent: "Polyfin/test", Transport: transport, UDPWait: 500 * time.Millisecond}
}

// play opens the channel of box and closes it as the test ends.
func play(t *testing.T, box *rtsptest.Box, o rtsp.Options) *rtsp.Stream {
	t.Helper()
	stream, err := rtsp.Open(t.Context(), box.URL(channel), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

// readN reads n bytes of a stream within a few seconds.
func readN(t *testing.T, stream io.Reader, n int) []byte {
	t.Helper()
	got := make([]byte, n)
	done := make(chan error, 1)
	go func() {
		_, err := io.ReadFull(stream, got)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not come")
	}
	return got
}

// methods are the methods of the requests a box was sent, with the
// transport of each SETUP.
func methods(box *rtsptest.Box) string {
	var list []string
	for _, r := range box.Requests() {
		switch {
		case r.Method == "SETUP" && strings.HasPrefix(r.Transport, "RTP/AVP/TCP"):
			list = append(list, "SETUP tcp")
		case r.Method == "SETUP":
			list = append(list, "SETUP udp")
		default:
			list = append(list, r.Method)
		}
	}
	return strings.Join(list, " ")
}

// A channel plays over UDP: SETUP on its address byte for byte, to a
// pair of ports, PLAY on the stream the box names, and the MPEG-TS of its
// RTP packets in order, without their headers. A packet is sent to the
// box's port before PLAY, so that a NAT lets its packets in.
func TestAStreamPlaysOverUDP(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{})
	stream := play(t, box, options(rtsp.UDP))
	want := rtsptest.Counted(2000)[:188*7*40]
	if got := readN(t, stream, len(want)); !bytes.Equal(got, want) {
		t.Error("the stream is not the box's MPEG-TS in order")
	}
	if stream.Transport() != rtsp.UDP {
		t.Errorf("played over %s", stream.Transport())
	}
	requests := box.Requests()
	if len(requests) < 2 || requests[0].Method != "SETUP" || requests[0].URI != box.URL(channel) || requests[1].Method != "PLAY" ||
		requests[1].URI != "rtsp://"+box.Host+"/stream=1" || requests[1].Session == "" {
		t.Fatalf("requests %+v", requests)
	}
	ports := regexp.MustCompile(`^RTP/AVP;unicast;client_port=(\d+)-(\d+)$`).FindStringSubmatch(requests[0].Transport)
	if ports == nil {
		t.Fatalf("SETUP asked %q", requests[0].Transport)
	}
	rtp, _ := strconv.Atoi(ports[1])
	rtcp, _ := strconv.Atoi(ports[2])
	if rtp%2 != 0 || rtcp != rtp+1 {
		t.Errorf("ports %d-%d", rtp, rtcp)
	}
	if box.Punches() == 0 {
		t.Error("nothing was sent to the box's port before PLAY")
	}
}

// A box that streams over its RTSP connection only plays there.
func TestAStreamPlaysOverTheRTSPConnection(t *testing.T) {
	t.Parallel()
	for _, first := range []rtsp.Transport{rtsp.TCP, rtsp.UDP} {
		t.Run(first.String(), func(t *testing.T) {
			t.Parallel()
			box := rtsptest.Start(t, rtsptest.Options{Transports: []string{"tcp"}})
			stream := play(t, box, options(first))
			want := rtsptest.Counted(2000)[:188*7*40]
			if got := readN(t, stream, len(want)); !bytes.Equal(got, want) {
				t.Error("the stream is not the box's MPEG-TS in order")
			}
			if stream.Transport() != rtsp.TCP {
				t.Errorf("played over %s", stream.Transport())
			}
		})
	}
}

// UDP that never arrives, as through a NAT that drops it, ends its
// session, and the channel plays over the RTSP connection instead.
func TestUDPThatNeverArrivesFallsBackToTheRTSPConnection(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{Transports: []string{"udp", "tcp"}, NoUDP: true})
	stream := play(t, box, options(rtsp.UDP))
	readN(t, stream, 188*7*10)
	if stream.Transport() != rtsp.TCP {
		t.Errorf("played over %s", stream.Transport())
	}
	if got := methods(box); !strings.HasPrefix(got, "SETUP udp PLAY TEARDOWN SETUP tcp PLAY") {
		t.Errorf("requests %s", got)
	}
	if now, most := box.Sessions(); now != 1 || most != 1 {
		t.Errorf("sessions %d, at most %d", now, most)
	}
}

// A box whose UDP never arrives and that does not stream over its RTSP
// connection fails as nothing came, and keeps no session.
func TestABoxWithoutUDPOrTCPFailsAsNothingCame(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{NoUDP: true})
	_, err := rtsp.Open(t.Context(), box.URL(channel), options(rtsp.UDP))
	if !errors.Is(err, rtsp.ErrNoUDP) {
		t.Fatalf("opened: %v", err)
	}
	if now, _ := box.Sessions(); now != 0 {
		t.Errorf("%d sessions left", now)
	}
	// Told UDP does not arrive, TCP alone is tried.
	before := len(box.Requests())
	if _, err := rtsp.Open(t.Context(), box.URL(channel), options(rtsp.TCP)); !errors.Is(err, rtsp.ErrNoUDP) {
		t.Errorf("over TCP: %v", err)
	}
	if got := box.Requests()[before:]; len(got) != 1 || !strings.HasPrefix(got[0].Transport, "RTP/AVP/TCP") {
		t.Errorf("over TCP: %+v", got)
	}
	// A box that closes its connection on an interleaved SETUP fails
	// the same way, rather than as a broken connection.
	closing := rtsptest.Start(t, rtsptest.Options{NoUDP: true, CloseOnTCP: true})
	if _, err := rtsp.Open(t.Context(), closing.URL(channel), options(rtsp.UDP)); !errors.Is(err, rtsp.ErrNoUDP) {
		t.Errorf("a box that closes the connection: %v", err)
	}
}

// A session is kept alive with OPTIONS at half its timeout, over UDP as
// over TCP, and closing the stream tears it down before Close returns.
func TestSessionsAreKeptAliveAndTornDown(t *testing.T) {
	t.Parallel()
	for _, transport := range []rtsp.Transport{rtsp.UDP, rtsp.TCP} {
		t.Run(transport.String(), func(t *testing.T) {
			t.Parallel()
			box := rtsptest.Start(t, rtsptest.Options{Timeout: 2 * time.Second, Transports: []string{transport.String()}})
			stream, err := rtsp.Open(t.Context(), box.URL(channel), options(transport))
			if err != nil {
				t.Fatal(err)
			}
			buffer := make([]byte, 64<<10)
			for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
				got := make(chan error, 1)
				go func() {
					_, err := stream.Read(buffer)
					got <- err
				}()
				select {
				case err := <-got:
					if err != nil {
						t.Fatalf("the stream ended: %v", err)
					}
				case <-time.After(time.Second):
					t.Fatal("the stream paused for a second")
				}
			}
			alive := 0
			for _, r := range box.Requests() {
				if r.Method == "OPTIONS" && r.Session != "" {
					alive++
				}
			}
			if alive < 4 {
				t.Errorf("%d keep-alives in 5 seconds", alive)
			}
			if err := stream.Close(); err != nil {
				t.Fatal(err)
			}
			if now, _ := box.Sessions(); now != 0 || !strings.HasSuffix(methods(box), "TEARDOWN") {
				t.Errorf("after Close: %d sessions, requests %s", now, methods(box))
			}
			if _, err := stream.Read(buffer); !errors.Is(err, rtsp.ErrClosed) {
				t.Errorf("a read after Close: %v", err)
			}
		})
	}
}

// A box with every tuner taken refuses with what it lacks.
func TestABusyBoxRefusesWithItsMissingResource(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{Tuners: 1})
	play(t, box, options(rtsp.UDP))
	_, err := rtsp.Open(t.Context(), box.URL(channel), options(rtsp.UDP))
	refusal, ok := errors.AsType[*rtsp.Refusal](err)
	if !ok || refusal.Status != 503 || refusal.Missing != "frontends" || !refusal.Busy() {
		t.Fatalf("a second channel: %v", err)
	}
	if err.Error() != "RTSP 503 (no more frontends)" {
		t.Errorf("told %q", err)
	}
	if now, most := box.Sessions(); now != 1 || most != 1 {
		t.Errorf("sessions %d, at most %d", now, most)
	}
}

// RTP from another address or port than the box's is dropped.
func TestDatagramsFromAnotherSourceAreDropped(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{})
	stream := play(t, box, options(rtsp.UDP))
	stranger := bytes.Repeat([]byte{0xee}, 188)
	stranger[0] = 0x47
	for range 20 {
		if err := box.Stranger(stranger); err != nil {
			t.Fatal(err)
		}
	}
	if got := readN(t, stream, 188*7*60); bytes.Contains(got, stranger[1:]) {
		t.Error("a stranger's packet was read")
	}
}

// A box without signal sends empty packets only: the stream opens, and
// nothing is read until the context ends it.
func TestNoSignalIsNoBytes(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{NoSignal: true})
	ctx, cancel := context.WithCancel(t.Context())
	stream, err := rtsp.Open(ctx, box.URL(channel), options(rtsp.UDP))
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan error, 1)
	go func() {
		n, err := stream.Read(make([]byte, 4096))
		if n > 0 {
			err = fmt.Errorf("%d bytes", n)
		}
		read <- err
	}()
	select {
	case err := <-read:
		t.Fatalf("read without signal: %v", err)
	case <-time.After(400 * time.Millisecond):
	}
	cancel()
	if err := <-read; !errors.Is(err, context.Canceled) {
		t.Errorf("after the context ended: %v", err)
	}
	// Close returns once the session is torn down.
	_ = stream.Close()
	if now, _ := box.Sessions(); now != 0 {
		t.Errorf("%d sessions left once the context ended", now)
	}
}

// A generic RTSP server that takes SETUP only on what it describes plays
// its single MPEG-TS stream; one that sends anything else, such as a
// camera's H.264, fails with that reason.
func TestAGenericServerPlaysTheMPEGTSItDescribes(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{Generic: true, Transports: []string{"udp", "tcp"}})
	address := "rtsp://" + box.Host + "/live/one"
	stream, err := rtsp.Open(t.Context(), address, options(rtsp.UDP))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	readN(t, stream, 188*7*10)
	requests := box.Requests()
	if len(requests) < 4 || requests[1].Method != "DESCRIBE" || requests[2].URI != address+"/trackID=1" || requests[3].Method != "PLAY" {
		t.Errorf("requests %+v", requests)
	}

	camera := rtsptest.Start(t, rtsptest.Options{Generic: true, Media: "m=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:trackID=1\r\n"})
	_, err = rtsp.Open(t.Context(), "rtsp://"+camera.Host+"/cam", options(rtsp.UDP))
	if !errors.Is(err, rtsp.ErrNotMPEGTS) || !strings.Contains(err.Error(), "H264") {
		t.Errorf("a camera: %v", err)
	}
	two := rtsptest.Start(t, rtsptest.Options{Generic: true, Media: "m=video 0 RTP/AVP 33\r\na=control:trackID=1\r\nm=audio 0 RTP/AVP 0\r\n"})
	if _, err := rtsp.Open(t.Context(), "rtsp://"+two.Host+"/two", options(rtsp.UDP)); !errors.Is(err, rtsp.ErrNotMPEGTS) {
		t.Errorf("two media: %v", err)
	}
	// A dynamic payload type the description gives MPEG-TS plays, and a
	// Content-Base of another host is not followed.
	dynamic := rtsptest.Start(t, rtsptest.Options{Generic: true, PayloadType: 97, ContentBase: "rtsp://203.0.113.9/elsewhere/",
		Media: "m=video 0 RTP/AVP 97\r\na=rtpmap:97 MP2T/90000\r\na=control:trackID=1\r\n"})
	address = "rtsp://" + dynamic.Host + "/live/two"
	played, err := rtsp.Open(t.Context(), address, options(rtsp.UDP))
	if err != nil {
		t.Fatalf("a dynamic payload type: %v", err)
	}
	defer played.Close()
	readN(t, played, 188*7*10)
	if requests := dynamic.Requests(); len(requests) < 3 || requests[2].URI != address+"/trackID=1" {
		t.Errorf("set up at %+v", requests)
	}
	// An address with a login is not asked at all.
	if _, err := rtsp.Open(t.Context(), "rtsp://user:pw@"+dynamic.Host+"/live/two", options(rtsp.UDP)); !errors.Is(err, rtsp.ErrAddress) {
		t.Errorf("a login: %v", err)
	}
}

// When every port set is taken, a box that also streams over its RTSP
// connection plays there; one that does not fails as the ports taken.
func TestUsedUpPortsFallBackToTheRTSPConnection(t *testing.T) {
	t.Parallel()
	first := 31000 + 20*(os.Getpid()%1000)
	ports, err := rtsp.ParsePorts(fmt.Sprintf("%d-%d", first, first+1))
	if err != nil {
		t.Fatal(err)
	}
	o := options(rtsp.UDP)
	o.Ports = ports
	both := rtsptest.Start(t, rtsptest.Options{Transports: []string{"udp", "tcp"}})
	play(t, both, o)
	second := play(t, both, o)
	if second.Transport() != rtsp.TCP {
		t.Errorf("the second channel played over %s", second.Transport())
	}
	udp := rtsptest.Start(t, rtsptest.Options{})
	if _, err := rtsp.Open(t.Context(), udp.URL(channel), o); !errors.Is(err, rtsp.ErrNoPorts) {
		t.Errorf("a box over UDP alone: %v", err)
	}
}

// A tuner box that refuses a tuning keeps its refusal, though its
// description names a stream it plays for another client: that stream
// is never set up.
func TestABoxsOwnDescriptionIsNotPlayedInstead(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{DescribesStreams: true, Tuners: 4})
	_, err := rtsp.Open(t.Context(), box.URL(channel), options(rtsp.UDP))
	if refusal, ok := errors.AsType[*rtsp.Refusal](err); !ok || refusal.Status != 404 {
		t.Errorf("opened: %v", err)
	}
	for _, r := range box.Requests() {
		if r.Method == "SETUP" && strings.HasSuffix(r.URI, "/stream=7") {
			t.Errorf("another client's stream was set up: %+v", r)
		}
	}
	if _, most := box.Sessions(); most != 0 {
		t.Errorf("%d sessions set up", most)
	}
}

// A reset of the RTSP connection while the stream plays over it ends the
// stream as a session lost, not as a stream that ended.
func TestAResetIsASessionLost(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{Transports: []string{"tcp"}, ResetAfterPlay: true})
	stream := play(t, box, options(rtsp.TCP))
	buffer := make([]byte, 64<<10)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := stream.Read(buffer); err != nil {
			if !errors.Is(err, rtsp.ErrSessionLost) {
				t.Errorf("the stream ended with %v", err)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the stream went on after the reset")
		}
	}
}

// A box that refuses a channel's tuning keeps its refusal, though it is
// asked for its description.
func TestARefusedTuningKeepsItsStatus(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{Refuse: 403})
	_, err := rtsp.Open(t.Context(), box.URL(channel), options(rtsp.UDP))
	if refusal, ok := errors.AsType[*rtsp.Refusal](err); !ok || refusal.Status != 403 || refusal.Busy() {
		t.Errorf("opened: %v", err)
	}
}

// A box tells its tuners in its description; another server tells none.
func TestABoxTellsItsTuners(t *testing.T) {
	t.Parallel()
	box := rtsptest.Start(t, rtsptest.Options{Tuners: 3, TellTuners: true})
	if n, err := rtsp.Tuners(t.Context(), box.URL(channel), options(rtsp.UDP)); err != nil || n != 3 {
		t.Errorf("a box: %d, %v", n, err)
	}
	silent := rtsptest.Start(t, rtsptest.Options{})
	if n, err := rtsp.Tuners(t.Context(), silent.URL(channel), options(rtsp.UDP)); err != nil || n != 0 {
		t.Errorf("a box that does not tell: %d, %v", n, err)
	}
}

// RTP is received on a pair of the ports set, which may be published.
func TestPortsSetAreTaken(t *testing.T) {
	t.Parallel()
	for text, ok := range map[string]bool{"40000-40019": true, " 40000 - 40001 ": true, "40001-40019": false, "40000-40018": false,
		"1000-1001": false, "65534-65537": false, "40020-40001": false, "40000": false, "": false} {
		if _, err := rtsp.ParsePorts(text); (err == nil) != ok {
			t.Errorf("%q: %v", text, err)
		}
	}
	first := 30000 + 20*(os.Getpid()%1000)
	ports, err := rtsp.ParsePorts(fmt.Sprintf("%d-%d", first, first+3))
	if err != nil {
		t.Fatal(err)
	}
	box := rtsptest.Start(t, rtsptest.Options{})
	o := options(rtsp.UDP)
	o.Ports = ports
	play(t, box, o)
	transport := box.Requests()[0].Transport
	if transport != fmt.Sprintf("RTP/AVP;unicast;client_port=%d-%d", first, first+1) &&
		transport != fmt.Sprintf("RTP/AVP;unicast;client_port=%d-%d", first+2, first+3) {
		t.Errorf("SETUP asked %q", transport)
	}
}
