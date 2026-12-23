package rtsp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// A keep-alive can wake on its tick just before Close and get its turn
// to write only once TEARDOWN has gone out.
func TestALateKeepAliveCannotFollowTeardown(t *testing.T) {
	t.Parallel()
	client, server := net.Pipe()
	defer server.Close()
	sent := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(server)
		sent <- string(data)
	}()
	c := newControl(client, "")
	if _, err := c.write("TEARDOWN", "rtsp://box/stream=1"); err != nil {
		t.Error(err)
	}
	if _, err := c.write("OPTIONS", "rtsp://box/stream=1"); !errors.Is(err, ErrClosed) {
		t.Errorf("late OPTIONS: %v", err)
	}
	_ = client.Close()
	if got := <-sent; !strings.HasPrefix(got, "TEARDOWN ") || strings.Contains(got, "OPTIONS") {
		t.Errorf("sent %q", got)
	}
}

// Let the pump read the reply before the writer starts waiting for it.
type fastReplyConn struct{ net.Conn }

func (c fastReplyConn) Write(data []byte) (int, error) {
	n, err := c.Conn.Write(data)
	if bytes.HasPrefix(data, []byte("TEARDOWN ")) {
		synctest.Wait()
	}
	return n, err
}

// Replies to earlier keep-alives must not crowd out the answer to
// TEARDOWN, even after many intervals on the same connection.
func TestCloseRecognizesTeardownAfterManyKeepAlives(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		client, server := net.Pipe()
		defer server.Close()
		defer client.Close()
		var methods []string
		go func() {
			r := textproto.NewReader(bufio.NewReader(server))
			for {
				line, err := r.ReadLine()
				if err != nil {
					return
				}
				h, err := r.ReadMIMEHeader()
				if err != nil {
					return
				}
				method, _, _ := strings.Cut(line, " ")
				methods = append(methods, method)
				if _, err := fmt.Fprintf(server, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nSession: 1;timeout=2\r\n\r\n", h.Get("CSeq")); err != nil {
					return
				}
			}
		}()
		s, err := Open(t.Context(), "rtsp://box/channel", Options{
			Transport: TCP,
			Dial:      func(context.Context, string, string) (net.Conn, error) { return fastReplyConn{client}, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(12*time.Second + time.Millisecond)
		start := time.Now()
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := strings.Join(methods, " "); got != "SETUP PLAY "+strings.Repeat("OPTIONS ", 12)+"TEARDOWN" {
			t.Errorf("requests: %s", got)
		}
		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("Close waited %s for a reply already received", elapsed)
		}
	})
}

// A tuner can stop reading. The deadline bounds the write itself too.
func TestTeardownBoundsAStalledWrite(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		client, server := net.Pipe()
		defer server.Close()
		defer client.Close()
		s := &Stream{ctl: newControl(client, ""), play: "rtsp://box/stream=1"}
		start := time.Now()
		defer time.AfterFunc(2*closeWait, func() { _ = server.Close() }).Stop()
		s.teardown(true)
		if elapsed := time.Since(start); elapsed != closeWait {
			t.Errorf("teardown took %s, want %s", elapsed, closeWait)
		}
	})
}
