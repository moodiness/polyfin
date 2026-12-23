package rtsp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// maxBody bounds the body of an answer: a session description, or the
// reason of a refusal.
const maxBody = 64 << 10

// answer is what a server answered a request: its status, headers and
// body.
type answer struct {
	status int
	header textproto.MIMEHeader
	body   []byte
}

// control is a connection to the server's RTSP port. Requests are written
// whole under mu; reads are the caller's alone, one at a time.
type control struct {
	conn      net.Conn
	r         *bufio.Reader
	userAgent string

	mu   sync.Mutex
	cseq int
	// teardown is the last request's CSeq, zero until TEARDOWN. The
	// reader can see its answer even before the write returns.
	teardown atomic.Int64
}

func newControl(conn net.Conn, userAgent string) *control {
	return &control{conn: conn, r: bufio.NewReaderSize(conn, 64<<10), userAgent: userAgent}
}

// header is a request header, written in order.
type header [2]string

// write sends a request, numbered by its CSeq, which it returns.
func (c *control) write(method, uri string, headers ...header) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A keep-alive may have passed its timer just before Close. Check
	// here, where the order of the requests on the wire is decided.
	if c.teardown.Load() != 0 {
		return 0, ErrClosed
	}
	c.cseq++
	if method == "TEARDOWN" {
		c.teardown.Store(int64(c.cseq))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s RTSP/1.0\r\nCSeq: %d\r\n", method, uri, c.cseq)
	if c.userAgent != "" {
		fmt.Fprintf(&b, "User-Agent: %s\r\n", c.userAgent)
	}
	for _, h := range headers {
		if h[1] != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
		}
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(c.conn, b.String())
	return c.cseq, err
}

// read reads the next answer, handing each interleaved frame that comes
// before it to frame, which may be nil to skip them.
func (c *control) read(frame func(channel byte, payload []byte)) (answer, error) {
	for {
		first, err := c.r.Peek(1)
		if err != nil {
			return answer{}, err
		}
		if first[0] != '$' {
			break
		}
		channel, payload, err := readFrame(c.r)
		if err != nil {
			return answer{}, err
		}
		if frame != nil {
			frame(channel, payload)
		}
	}
	line, err := c.line()
	if err != nil {
		return answer{}, err
	}
	version, rest, _ := strings.Cut(line, " ")
	code, _, _ := strings.Cut(rest, " ")
	status, err := strconv.Atoi(code)
	if !strings.HasPrefix(version, "RTSP/") || err != nil || status < 100 || status > 999 {
		return answer{}, fmt.Errorf("%w: %q", ErrNotRTSP, cut(line, 40))
	}
	h := textproto.MIMEHeader{}
	for n := 0; ; n++ {
		field, err := c.line()
		if err != nil {
			return answer{}, fmt.Errorf("%w: %w", ErrNotRTSP, err)
		}
		if field == "" {
			break
		}
		name, value, ok := strings.Cut(field, ":")
		if !ok || n == maxHeaders {
			return answer{}, fmt.Errorf("%w: a header %q", ErrNotRTSP, cut(field, 40))
		}
		h.Add(textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(name)), strings.TrimSpace(value))
	}
	a := answer{status: status, header: h}
	if length := h.Get("Content-Length"); length != "" {
		n, err := strconv.Atoi(strings.TrimSpace(length))
		if err != nil || n < 0 || n > maxBody {
			return answer{}, fmt.Errorf("%w: a body of %q bytes", ErrNotRTSP, length)
		}
		a.body = make([]byte, n)
		if _, err := io.ReadFull(c.r, a.body); err != nil {
			return answer{}, err
		}
	}
	return a, nil
}

// exchange sends a request and reads its answer within wait, or before ctx
// ends, skipping interleaved frames.
func (c *control) exchange(ctx context.Context, wait time.Duration, method, uri string, headers ...header) (answer, error) {
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.conn.SetDeadline(deadline)
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = c.conn.SetDeadline(time.Unix(1, 0))
		close(interrupted)
	})
	defer func() {
		// A canceled OPTIONS must not expire the next request, TEARDOWN.
		if !stop() {
			<-interrupted
		}
		_ = c.conn.SetDeadline(time.Time{})
	}()
	cseq, err := c.write(method, uri, headers...)
	if err != nil {
		return answer{}, c.failed(ctx, err)
	}
	for {
		a, err := c.read(nil)
		if err != nil {
			return answer{}, c.failed(ctx, err)
		}
		// An answer to an earlier request, such as a keep-alive's.
		if n, err := strconv.Atoi(strings.TrimSpace(a.header.Get("CSeq"))); err == nil && n < cseq {
			continue
		}
		return a, nil
	}
}

// failed is err, or ctx's error when ctx ended the exchange.
func (c *control) failed(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// readFrame reads an interleaved frame: $, its channel, its length on two
// bytes, then its payload.
func readFrame(r *bufio.Reader) (byte, []byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	payload := make([]byte, int(head[2])<<8|int(head[3]))
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return head[1], payload, nil
}

// maxHeaders bounds the headers of an answer; each line of its head
// must fit the connection's buffer (bufio.ErrBufferFull past it).
const maxHeaders = 64

// line reads a line of an answer's head, without its end.
func (c *control) line() (string, error) {
	l, err := c.r.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(l), "\r\n"), nil
}

// ErrNotRTSP reports a server that answered something other than RTSP.
var ErrNotRTSP = errors.New("the server did not answer in RTSP")

func cut(text string, n int) string {
	if len(text) > n {
		return text[:n]
	}
	return text
}
