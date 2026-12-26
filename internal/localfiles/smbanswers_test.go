package localfiles

import (
	"bytes"
	"context"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/cloudsoda/go-smb2"
)

// The SMB2 commands smbServer answers, and the one it does not.
const (
	smbNegotiate      = 0
	smbSessionSetup   = 1
	smbLogoff         = 2
	smbTreeConnect    = 3
	smbTreeDisconnect = 4
	smbCreate         = 5
	smbClose          = 6
	smbCancel         = 12
	smbQueryDirectory = 14
	smbChangeNotify   = 15
	smbQueryInfo      = 16
)

// smbServer is an SMB server a test serves: it signs anyone in as a
// guest, whose answers are not signed, so that a share with a user
// refuses it, opens any folder, and answers the watches of a folder with
// its answers, one each, then with a pending watch. With list set, what it opens
// is a folder, whose listing it answers with list's answers, one each.
// With challenge set, it signs in after the NTLM challenge, as servers
// do, rather than at once, with the session flags flags: 0 for an
// account, whose answers it still does not sign, as one on the network
// path forging them could not.
type smbServer struct {
	address   string
	list      func() (status uint32, body []byte)
	challenge bool
	flags     uint16

	pending atomic.Int32
	mu      sync.Mutex
	answers [][]byte
}

// serveSMB serves an SMB server on the loopback until the test ends.
func serveSMB(t *testing.T, answers ...[]byte) *smbServer {
	t.Helper()
	return serveSMBAs(t, &smbServer{answers: answers})
}

// serveSMBAs serves s on the loopback until the test ends.
func serveSMBAs(t *testing.T, s *smbServer) *smbServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.address = listener.Addr().String()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	wg.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			wg.Go(func() { s.serve(conn) })
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		for _, conn := range conns {
			_ = conn.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return s
}

// url is the address of a folder of a share of the server.
func (s *smbServer) url() *url.URL {
	return &url.URL{Scheme: "smb", Host: s.address, Path: "/media/movies"}
}

// serve answers the requests of a connection until it ends.
func (s *smbServer) serve(conn net.Conn) {
	defer conn.Close()
	for {
		var size [4]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			return
		}
		request := make([]byte, binary.BigEndian.Uint32(size[:]))
		if _, err := io.ReadFull(conn, request); err != nil || len(request) < 64 {
			return
		}
		status, body, ok := s.answer(request)
		if !ok {
			continue
		}
		// The header: the request's command and message, in the one
		// session and the one tree, with credits for the next requests.
		response := make([]byte, 4+64, 4+64+len(body))
		binary.BigEndian.PutUint32(response, uint32(64+len(body)))
		header := response[4:]
		copy(header, "\xfeSMB")
		binary.LittleEndian.PutUint16(header[4:], 64)
		binary.LittleEndian.PutUint16(header[6:], 1)
		binary.LittleEndian.PutUint32(header[8:], status)
		copy(header[12:14], request[12:14])
		binary.LittleEndian.PutUint16(header[14:], 16)
		binary.LittleEndian.PutUint32(header[16:], 1)
		copy(header[24:32], request[24:32])
		binary.LittleEndian.PutUint32(header[36:], 1)
		if status == 0x103 {
			binary.LittleEndian.PutUint32(header[16:], 3) // Async response
			binary.LittleEndian.PutUint64(header[32:], 1)
		}
		binary.LittleEndian.PutUint64(header[40:], 1)
		if _, err := conn.Write(append(response, body...)); err != nil {
			return
		}
	}
}

// answer is the status and the body the server answers a request with;
// not ok, it does not answer.
func (s *smbServer) answer(request []byte) (status uint32, body []byte, ok bool) {
	sized := func(size, length int) []byte {
		body := make([]byte, length)
		binary.LittleEndian.PutUint16(body, uint16(size))
		return body
	}
	switch binary.LittleEndian.Uint16(request[12:14]) {
	case smbNegotiate:
		// SMB 2.1, signing not required, no security buffer.
		body := sized(65, 65)
		binary.LittleEndian.PutUint16(body[2:], 1)
		binary.LittleEndian.PutUint16(body[4:], 0x0210)
		for _, at := range []int{28, 32, 36} {
			binary.LittleEndian.PutUint32(body[at:], 1<<20)
		}
		binary.LittleEndian.PutUint16(body[56:], 128)
		return 0, body, true
	case smbSessionSetup:
		at := bytes.Index(request, []byte("NTLMSSP\x00"))
		if s.challenge && at >= 0 && len(request) >= at+12 && binary.LittleEndian.Uint32(request[at+8:]) == 3 {
			// The answer to the challenge: the session, with its flags.
			body := sized(9, 8)
			binary.LittleEndian.PutUint16(body[2:], s.flags)
			binary.LittleEndian.PutUint16(body[4:], 64+8)
			return 0, body, true
		}
		// A guest's session, at once: the client still reads an NTLM
		// challenge, here with its own flags and no name. With challenge
		// set, the challenge alone.
		challenge := make([]byte, 60)
		copy(challenge, "NTLMSSP\x00")
		binary.LittleEndian.PutUint32(challenge[8:], 2)
		binary.LittleEndian.PutUint32(challenge[16:], 56)
		if at >= 0 && len(request) >= at+16 {
			copy(challenge[20:24], request[at+12:at+16])
		}
		copy(challenge[24:32], "polyfin!")
		binary.LittleEndian.PutUint16(challenge[40:], 4)
		binary.LittleEndian.PutUint16(challenge[42:], 4)
		binary.LittleEndian.PutUint32(challenge[44:], 56)
		token, err := asn1.MarshalWithParams(struct {
			State     asn1.Enumerated       `asn1:"explicit,tag:0"`
			Mechanism asn1.ObjectIdentifier `asn1:"explicit,tag:1"`
			Token     []byte                `asn1:"explicit,tag:2"`
		}{Mechanism: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 2, 2, 10}, Token: challenge}, "explicit,tag:1")
		if err != nil {
			return 0, nil, false
		}
		body := sized(9, 8)
		var status uint32
		if s.challenge {
			// STATUS_MORE_PROCESSING_REQUIRED.
			status = 0xC0000016
		} else {
			binary.LittleEndian.PutUint16(body[2:], 1)
		}
		binary.LittleEndian.PutUint16(body[4:], 64+8)
		binary.LittleEndian.PutUint16(body[6:], uint16(len(token)))
		return status, append(body, token...), true
	case smbTreeConnect:
		body := sized(16, 16)
		body[2] = 1
		return 0, body, true
	case smbCreate:
		body := sized(89, 89)
		copy(body[64:80], "a folder to open")
		return 0, body, true
	case smbClose:
		return 0, sized(60, 60), true
	case smbLogoff, smbTreeDisconnect:
		return 0, sized(4, 4), true
	case smbChangeNotify:
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.answers) == 0 {
			s.pending.Add(1)
			return 0x103, sized(9, 8), true // STATUS_PENDING
		}
		body := s.answers[0]
		s.answers = s.answers[1:]
		return 0, body, true
	case smbCancel:
		return 0, nil, false
	case smbQueryInfo:
		if s.list != nil {
			// FileAllInformation: a folder.
			info := make([]byte, 100)
			binary.LittleEndian.PutUint32(info[32:], 0x10)
			body := sized(9, 8)
			binary.LittleEndian.PutUint16(body[2:], 64+8)
			binary.LittleEndian.PutUint32(body[4:], uint32(len(info)))
			return 0, append(body, info...), true
		}
	case smbQueryDirectory:
		if s.list != nil {
			status, body := s.list()
			return status, body, true
		}
	}
	// STATUS_NOT_SUPPORTED.
	return 0xC00000BB, sized(9, 9), true
}

// notifyAnswer is the body of an answer to a folder's watch that says its
// records are at offset of the message, length long, before buffer.
func notifyAnswer(offset uint16, length uint32, buffer []byte) []byte {
	body := make([]byte, 8+len(buffer))
	binary.LittleEndian.PutUint16(body[0:2], 9)
	binary.LittleEndian.PutUint16(body[2:4], offset)
	binary.LittleEndian.PutUint32(body[4:8], length)
	copy(body[8:], buffer)
	return body
}

// notifyRecords is the body of an answer to a folder's watch holding
// records, as a server sends it.
func notifyRecords(records ...[]byte) []byte {
	buffer := slices.Concat(records...)
	return notifyAnswer(64+8, uint32(len(buffer)), buffer)
}

// notifyRecord is a record of an answer to a folder's watch: a file
// added, the next record said next further, the name said nameLength long.
func notifyRecord(next, nameLength uint32, name []byte) []byte {
	record := make([]byte, 12+len(name))
	binary.LittleEndian.PutUint32(record[0:4], next)
	binary.LittleEndian.PutUint32(record[4:8], smb2.ActionAdded)
	binary.LittleEndian.PutUint32(record[8:12], nameLength)
	copy(record[12:], name)
	return record
}

// notifyName is a name as a record holds it, padded with zeros to size
// bytes.
func notifyName(name string, size int) []byte {
	units := utf16.Encode([]rune(name))
	encoded := make([]byte, max(size, 2*len(units)))
	for i, unit := range units {
		binary.LittleEndian.PutUint16(encoded[2*i:], unit)
	}
	return encoded
}

// listAnswer is the body of an answer to a folder's listing, of files
// under names.
func listAnswer(names ...string) []byte {
	var buffer []byte
	for i, name := range names {
		encoded := notifyName(name, 0)
		entry := make([]byte, 104+len(encoded), (104+len(encoded)+7)/8*8)
		binary.LittleEndian.PutUint32(entry[56:], 0x80)
		binary.LittleEndian.PutUint32(entry[60:], uint32(len(encoded)))
		copy(entry[104:], encoded)
		if i < len(names)-1 {
			entry = entry[:cap(entry)]
			binary.LittleEndian.PutUint32(entry, uint32(len(entry)))
		}
		buffer = append(buffer, entry...)
	}
	body := make([]byte, 8, 8+len(buffer))
	binary.LittleEndian.PutUint16(body, 9)
	binary.LittleEndian.PutUint16(body[2:], 64+8)
	binary.LittleEndian.PutUint32(body[4:], uint32(len(buffer)))
	return append(body, buffer...)
}

// listRecords is the body of an answer to a folder's listing holding
// records, as they are given.
func listRecords(records ...[]byte) []byte {
	buffer := slices.Concat(records...)
	body := make([]byte, 8, 8+len(buffer))
	binary.LittleEndian.PutUint16(body, 9)
	binary.LittleEndian.PutUint16(body[2:], 64+8)
	binary.LittleEndian.PutUint32(body[4:], uint32(len(buffer)))
	return append(body, buffer...)
}

// listRecord is a record of an answer to a folder's listing: a file, the
// next record said next further, the name said nameLength long.
func listRecord(next, nameLength uint32, name []byte) []byte {
	record := make([]byte, 104+len(name))
	binary.LittleEndian.PutUint32(record[0:4], next)
	binary.LittleEndian.PutUint32(record[56:60], 0x80)
	binary.LittleEndian.PutUint32(record[60:64], nameLength)
	copy(record[104:], name)
	return record
}

// watchSMB watches the server's share until the watch ends, and returns
// its error; changed gets the changes it tells of. The watch is ended by
// what the server answers, never from here while a request is being sent.
func watchSMB(t *testing.T, server *smbServer, changed func(paths []string)) error {
	t.Helper()
	share := newSMB(server.url(), "", "", slog.New(slog.DiscardHandler))
	defer share.close()
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	err := share.watch(ctx, notifyHow{armed: func() {}, changed: changed})
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("the watch did not end")
	}
	return err
}

// Opening a directory does not yet subscribe to changes. The first file
// written immediately after the watch reports ready must be covered.
func TestSMBWatchWaitsForTheServerToHoldTheRequest(t *testing.T) {
	t.Parallel()
	server := serveSMB(t)
	share := newSMB(server.url(), "", "", slog.New(slog.DiscardHandler))
	defer share.close()
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	var armed bool
	err := share.watch(ctx, notifyHow{
		armed: func() {
			armed = true
			if server.pending.Load() != 1 {
				t.Error("reported ready before the server held the watch")
			}
			stop()
		},
		changed: func([]string) { t.Error("a pending watch reported a change") },
	})
	if err != nil || !armed {
		t.Fatalf("watch armed %t, error %v", armed, err)
	}
}

func TestSMBWatchCanStopBeforeAcknowledgement(t *testing.T) {
	t.Parallel()
	share := newSMB(serveSMB(t).url(), "", "", slog.New(slog.DiscardHandler))
	defer share.close()
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	err := share.watch(ctx, notifyHow{
		armed:   func() { t.Error("an unacknowledged watch reported ready") },
		changed: func([]string) { t.Error("a cancelled watch reported a change") },
		notify: func(ctx context.Context, _ *smb2.File, _ smb2.NotifyOptions) ([]smb2.FileNotification, error) {
			stop()
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	if err != nil || !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("watch returned %v, context %v", err, ctx.Err())
	}
}

// A scan triggered by a new folder can finish before the first file is
// copied into it. By then the split watch must cover that folder too.
func TestASplitSMBWatchRefreshesBeforeReportingANewFolder(t *testing.T) {
	t.Parallel()
	const folder = "The General (1926)"
	name := notifyName(folder, 0)
	record := listRecord(0, uint32(len(name)), name)
	binary.LittleEndian.PutUint32(record[56:], 0x10) // FILE_ATTRIBUTE_DIRECTORY
	var pages atomic.Int32
	server := serveSMBAs(t, &smbServer{
		answers: [][]byte{notifyRecords(notifyRecord(0, uint32(len(name)), name))},
		list: func() (uint32, []byte) {
			// Initially empty. The next listing includes the new folder.
			if pages.Add(1) == 2 {
				return 0, listRecords(record)
			}
			return 0x80000006, []byte{9, 0, 0, 0, 0, 0, 0, 0, 0} // STATUS_NO_MORE_FILES
		},
	})
	share := newSMB(server.url(), "", "", slog.New(slog.DiscardHandler))
	defer share.close()
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	var refreshed, reported bool
	err := share.watch(ctx, notifyHow{
		split: true, armed: func() {},
		skip: func(name string) bool {
			refreshed = name == folder
			return false
		},
		changed: func(paths []string) {
			reported = slices.Contains(paths, folder)
			if !refreshed {
				t.Error("the new folder was reported before refreshing the split watch")
			}
			stop()
		},
	})
	if err != nil || !reported {
		t.Fatalf("new folder reported %t, error %v", reported, err)
	}
}

// An answer to a folder's watch whose offsets and lengths do not hold in
// it, or in the buffer asked for, ends the watch as a broken answer does:
// nothing of it is read, and nothing is told.
func TestAnSMBWatchRefusesAnswersWhoseLengthsDoNotHold(t *testing.T) {
	t.Parallel()
	name := notifyName("a.mkv", 0)
	for _, c := range []struct {
		what   string
		answer []byte
		want   string
	}{
		{"records said before the message's own header", notifyAnswer(0, 4, make([]byte, 16)), "broken change notify response format"},
		{"records said inside the answer's own fields", notifyAnswer(64+4, 4, make([]byte, 16)), "broken change notify response format"},
		{"records said longer than 32 bits hold with their offset", notifyAnswer(64+8, 0xFFFFFFF0, make([]byte, 16)),
			"broken change notify response format"},
		{"records said longer than the answer", notifyAnswer(64+8, 17, make([]byte, 16)), "broken change notify response format"},
		{"a name said longer than 32 bits hold with its record", notifyRecords(notifyRecord(0, 0xFFFFFFF8, make([]byte, 4))),
			"broken file notify information format"},
		{"a name said longer than its record", notifyRecords(notifyRecord(0, 12, name)), "broken file notify information format"},
		{"a next record said inside this one's fields", notifyRecords(notifyRecord(8, uint32(len(name)), name)),
			"broken file notify information format"},
		// The name is itself a last record: read apart, it would be told too.
		{"a next record said inside this one's name", notifyRecords(notifyRecord(12, 12, notifyRecord(0, 0, nil))),
			"broken file notify information format"},
		{"a next record said past the records", notifyRecords(notifyRecord(64, uint32(len(name)), name)),
			"broken file notify information format"},
		{"a next record said where the records end", notifyRecords(notifyRecord(uint32(12+len(name)), uint32(len(name)), name)),
			"broken file notify information format"},
		{"more records than the buffer asked for holds", notifyRecords(notifyRecord(0, 32*1024, make([]byte, 32*1024))),
			"longer than the buffer asked for"},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			err := watchSMB(t, serveSMB(t, c.answer), func(paths []string) {
				t.Errorf("the watch told of %d changes", len(paths))
			})
			var ended *notifyPanic
			switch {
			case errors.As(err, &ended):
				t.Fatalf("reading the answer panicked: %s", ended.cause)
			case err == nil || !errors.Is(err, errShareUnreachable) || !strings.Contains(err.Error(), c.want):
				t.Fatalf("the watch ended with %v, want %q", err, c.want)
			}
		})
	}
}

// A well-formed answer tells of each of its records, the last being the
// one that says no next, whatever follows it; so does one that fills the
// buffer asked for. The watch goes on until an answer is refused.
func TestAnSMBWatchTellsOfTheChangesAnAnswerLists(t *testing.T) {
	t.Parallel()
	first, second := notifyName("a.mkv", 12), notifyName(`Shows\b.mkv`, 0)
	long := strings.Repeat("a", (32*1024-12)/2)
	server := serveSMB(t,
		notifyRecords(notifyRecord(uint32(12+len(first)), 10, first), notifyRecord(0, uint32(len(second)), second), make([]byte, 7)),
		notifyRecords(notifyRecord(0, uint32(2*len(long)), notifyName(long, 0))),
		notifyAnswer(64+8, 17, make([]byte, 16)))
	var told [][]string
	err := watchSMB(t, server, func(paths []string) { told = append(told, paths) })
	if err == nil || !strings.Contains(err.Error(), "broken change notify response format") {
		t.Fatalf("the watch ended with %v", err)
	}
	if len(told) != 2 || !slices.Equal(told[0], []string{"a.mkv", "Shows/b.mkv"}) || !slices.Equal(told[1], []string{long}) {
		t.Fatalf("told of %d answers, the first %q", len(told), told[:1])
	}
}

// panickingSMB is a share whose watch is an SMB share's, each answer to
// it read with a panic; ended gets the end of each watch.
type panickingSMB struct {
	remote
	smb   *smbShare
	ended chan error
}

func (p *panickingSMB) splittable() bool { return p.smb.splittable() }

func (p *panickingSMB) watch(ctx context.Context, how notifyHow) error {
	// Panic on a change after the server has acknowledged the watch.
	armed := make(chan struct{})
	ready := how.armed
	how.armed = func() {
		ready()
		close(armed)
	}
	how.notify = func(ctx context.Context, _ *smb2.File, opts smb2.NotifyOptions) ([]smb2.FileNotification, error) {
		opts.Pending <- struct{}{}
		select {
		case <-armed:
			panic("an answer read out of its bounds")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	err := p.smb.watch(ctx, how)
	p.ended <- err
	return err
}

// logLines is a log kept for a test to read.
type logLines struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *logLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

// with returns the lines holding each of the texts.
func (l *logLines) with(texts ...string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var lines []string
	for line := range strings.Lines(l.text.String()) {
		if !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(line, text) }) {
			lines = append(lines, line)
		}
	}
	return lines
}

// A panic of the code reading a server's answer to a folder's watch ends
// the watch and no more: it is logged once with the share and its stack,
// the watch is set up again as after a failed session, and the share is
// polled meanwhile.
func TestAPanicBelowAnSMBWatchLeavesTheSharePolled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "movies", "Nosferatu (1922)", "Nosferatu (1922).mkv"), 10)
	id := testID(1)
	share := newSMB(serveSMB(t).url(), "", "", slog.New(slog.DiscardHandler))
	t.Cleanup(share.close)
	wt, shares, _ := newShareWatchTest(t, dir, func(string) func(context.Context) ([]watchFolder, error) { return one(id, testSMB) })
	watched := &panickingSMB{remote: shares.r, smb: share, ended: make(chan error, 8)}
	shares.use(watched)
	logs := &logLines{}
	wt.w.logger = slog.New(slog.NewTextHandler(logs, nil))
	wt.w.notifiedEvery, wt.w.rearm = time.Hour, time.Hour
	wt.start()

	// The watch that worked is set up again at once, and ends as the
	// first did: the next one waits rearm.
	for range 2 {
		select {
		case err := <-watched.ended:
			var ended *notifyPanic
			if !errors.As(err, &ended) || !errors.Is(err, errShareUnreachable) || !strings.Contains(ended.stack, "smbnotify.go") {
				t.Fatalf("the watch ended with %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the watch did not end")
		}
	}
	// Set up again, the share was scanned; it is polled since.
	wt.scanned(id)
	wt.watchedAs(id, SharePolled, polledFailed)
	write(t, filepath.Join(dir, "movies", "Metropolis (1927)", "Metropolis (1927).mkv"), 10)
	wt.scanned(id)
	wt.watchedAs(id, SharePolled, polledFailed)

	stacks := logs.with("level=ERROR", "A network share's watch ended on a panic", "address="+testSMB,
		`panic="an answer read out of its bounds"`, "stack=")
	if len(stacks) != 1 || len(logs.with("level=ERROR")) != 1 {
		t.Errorf("%d panics logged with their stack, of %d errors logged, want one", len(stacks), len(logs.with("level=ERROR")))
	}
	if warned := logs.with("level=WARN", "cannot tell of changes for now", "the watch ended on a panic"); len(warned) != 1 {
		t.Errorf("%d warnings of the second watch's end, want one", len(warned))
	}
}

// An SMB folder's listing is read within the bounds of a listing as it
// comes: a server that lists without end has it fail at the bound, sent
// little more than the bound's entries. A folder at its bounds lists
// whole. The server ends a listing far past the bound, so that a client
// that reads on fails rather than waits.
func TestAnSMBListingIsReadWithinItsBounds(t *testing.T) {
	t.Parallel()
	const (
		page = 64
		// ceiling is how many entries the server lists without end.
		ceiling = 100_000
		// noMoreFiles is STATUS_NO_MORE_FILES.
		noMoreFiles = 0x80000006
	)
	name := func(i int) string { return fmt.Sprintf("Movie %06d (2020).mkv", i) }
	size := len(name(0))
	exact := folderBounds
	exact.entries, exact.name, exact.names = 300, size, 300*size
	with := func(change func(b *listBounds)) listBounds {
		b := exact
		change(&b)
		return b
	}
	for _, c := range []struct {
		name   string
		bounds listBounds
		// holds is how many entries the folder holds, the ceiling when
		// it lists without end.
		holds int
		whole bool
	}{
		{name: "more entries than a folder holds", bounds: with(func(b *listBounds) { b.entries, b.names = 1000, 1<<30 }), holds: ceiling},
		{name: "more bytes of names than a folder holds", bounds: with(func(b *listBounds) { b.entries, b.names = 1<<30, 1000*size }), holds: ceiling},
		{name: "a folder at its bounds", bounds: exact, holds: 300, whole: true},
		{name: "one entry more", bounds: with(func(b *listBounds) { b.entries-- }), holds: 300},
		{name: "one byte more in a name", bounds: with(func(b *listBounds) { b.name-- }), holds: 300},
		{name: "one byte more in the names", bounds: with(func(b *listBounds) { b.names-- }), holds: 300},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var served atomic.Int64
			server := serveSMBAs(t, &smbServer{list: func() (uint32, []byte) {
				from := int(served.Load())
				if from >= c.holds {
					body := make([]byte, 9)
					binary.LittleEndian.PutUint16(body, 9)
					return noMoreFiles, body
				}
				names := make([]string, min(page, c.holds-from))
				for i := range names {
					names[i] = name(from + i)
				}
				served.Add(int64(len(names)))
				return 0, listAnswer(names...)
			}})
			share := newSMB(server.url(), "", "", slog.New(slog.DiscardHandler))
			t.Cleanup(share.close)
			if share.bounds != folderBounds {
				t.Fatalf("an SMB folder is listed within %+v, want %+v", share.bounds, folderBounds)
			}
			share.bounds = c.bounds
			entries, err := share.list(t.Context(), "")
			// The entries read before the bound, those of the next
			// answers that give the listing 256 at a time, and one more
			// answer.
			most := int64(1000 + 256 + 2*page)
			switch sent := served.Load(); {
			case c.whole && (err != nil || len(entries) != c.holds):
				t.Fatalf("%d entries listed, %v; want %d", len(entries), err, c.holds)
			case !c.whole && !boundMet(err):
				t.Fatalf("%d entries listed of %d sent: %v; want the bound of a listing met", len(entries), sent, err)
			case c.holds == ceiling && sent > most:
				t.Fatalf("%d entries sent, want %d at most", sent, most)
			}
		})
	}
}

// An answer to a folder's listing whose records overlap, or that holds
// more than the buffer asked for, fails the listing as a broken answer
// does: no record is read as part of another, so that an answer yields
// no more names than it holds. An answer that fills the buffer asked for
// lists whole.
func TestAnSMBListingRefusesAnswersWhoseRecordsDoNotHold(t *testing.T) {
	t.Parallel()
	// noMoreFiles is STATUS_NO_MORE_FILES.
	const noMoreFiles = 0x80000006
	// asked is the buffer a listing is asked in: 64 KiB, as the server
	// does not offer larger messages.
	const asked = 64 * 1024
	name := notifyName("a.mkv", 0)
	// full fills the buffer asked for: 430 records of 152 bytes, and a
	// last one of 104 and a name of 72.
	names := make([]string, 431)
	for i := range 430 {
		names[i] = fmt.Sprintf("Movie %06d (2020).mkv", i)
	}
	names[430] = strings.Repeat("b", 36)
	full := listAnswer(names...)
	if len(full) != 8+asked {
		t.Fatalf("the full answer holds %d bytes of records, want %d", len(full)-8, asked)
	}
	// over is full and one byte more, past its last record.
	over := append(slices.Clone(full), 0)
	binary.LittleEndian.PutUint32(over[4:], asked+1)

	// list lists a folder whose server gives answers, one each, then
	// says there are no more files.
	list := func(t *testing.T, answers ...[]byte) ([]remoteEntry, error) {
		t.Helper()
		var served atomic.Int64
		server := serveSMBAs(t, &smbServer{list: func() (uint32, []byte) {
			if i := int(served.Add(1)) - 1; i < len(answers) {
				return 0, answers[i]
			}
			body := make([]byte, 9)
			binary.LittleEndian.PutUint16(body, 9)
			return noMoreFiles, body
		}})
		share := newSMB(server.url(), "", "", slog.New(slog.DiscardHandler))
		t.Cleanup(share.close)
		return share.list(t.Context(), "")
	}

	for _, c := range []struct {
		what   string
		answer []byte
		want   string
	}{
		{"a next record said inside this one's fields", listRecords(listRecord(8, uint32(len(name)), name), make([]byte, 8)),
			"broken query directory response format"},
		// The name is itself a last record: read apart, it would be listed too.
		{"a next record said inside this one's name",
			listRecords(listRecord(104, 104+uint32(len(name)), listRecord(0, uint32(len(name)), name))),
			"broken query directory response format"},
		{"a next record said past the records", listRecords(listRecord(512, uint32(len(name)), name)),
			"broken query directory response format"},
		{"more records than the buffer asked for holds", over, "longer than the buffer asked for"},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			// The listing is asked again after a broken answer, as after
			// a broken session, and gets the same answer.
			entries, err := list(t, c.answer, c.answer)
			if err == nil || !errors.Is(err, errShareUnreachable) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%d entries listed, %v; want %q", len(entries), err, c.want)
			}
		})
	}

	t.Run("records that fill the buffer asked for", func(t *testing.T) {
		t.Parallel()
		entries, err := list(t, full)
		if err != nil || len(entries) != len(names) {
			t.Fatalf("%d entries listed, %v; want %d", len(entries), err, len(names))
		}
		for i, entry := range entries {
			if entry.name != names[i] {
				t.Fatalf("entry %d listed as %q, want %q", i, entry.name, names[i])
			}
		}
	})
}

// A share with a user takes only signed answers, whatever the server
// asks: an answer that is not signed, as one forged on the network path
// is not, fails the sign-in, and so does a server that signs the user in
// as a guest, who cannot sign, even when it tells so only in its last
// answer to the sign-in: the share fails with guest_session. A share that
// allows a guest's session takes it, unsigned, but still no unsigned
// answer to its own user's session. A share without a user is a guest's,
// unsigned.
func TestAnSMBShareWithAUserTakesOnlySignedAnswers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		what       string
		server     *smbServer
		user       string
		allowGuest bool
		// want is in the sign-in's error, failure its failure; empty,
		// the share is signed in to.
		want, failure string
	}{
		{"an account's unsigned answers", &smbServer{challenge: true}, "reader", false, "signature verification", errUnreachable},
		{"a guest at once", &smbServer{}, "reader", false, "guest account", errGuest},
		{"a guest after the challenge", &smbServer{challenge: true, flags: 1}, "reader", false, "guest account", errGuest},
		{"anonymous after the challenge", &smbServer{challenge: true, flags: 2}, "reader", false, "anonymous account", errGuest},
		{"a guest after the challenge, without a user", &smbServer{challenge: true, flags: 1}, "", false, "", ""},
		{"an account's unsigned answers, guests allowed", &smbServer{challenge: true}, "reader", true, "signature verification",
			errUnreachable},
		{"a guest at once, allowed", &smbServer{}, "reader", true, "", ""},
		{"a guest after the challenge, allowed", &smbServer{challenge: true, flags: 1}, "reader", true, "", ""},
		{"anonymous after the challenge, allowed", &smbServer{challenge: true, flags: 2}, "reader", true, "", ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			password := ""
			if c.user != "" {
				password = "pass phrase"
			}
			share := newSMB(serveSMBAs(t, c.server).url(), c.user, password, slog.New(slog.DiscardHandler))
			share.allowGuest = c.allowGuest
			t.Cleanup(share.close)
			err := share.do(t.Context(), func(*smb2.Share, context.Context) error { return nil })
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("the sign-in: %v, want the share signed in to", err)
			case c.want != "" && (shareFailure(err) != c.failure || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("the sign-in: %v, failing as %q; want %q, failing as %q", err, shareFailure(err), c.want, c.failure)
			}
		})
	}
}

// A share whose server signs its user in as a guest fails with
// guest_session, and is read once an administrator allows a guest's
// session: the change scans it again. A share moved to another server
// leaves the option off, unless it is given again.
func TestASharesGuestSessionIsRefusedUntilAllowed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// An empty folder: no more files at once.
	server := serveSMBAs(t, &smbServer{challenge: true, flags: 1, list: func() (uint32, []byte) {
		body := make([]byte, 9)
		binary.LittleEndian.PutUint16(body, 9)
		return 0x80000006, body
	}})
	addon, err := e.service.Add(t.Context(), NewFolder{Name: "NAS", Path: server.url().String(), Kind: KindMovies, User: "reader",
		Password: "pass phrase"})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	folder, err := e.service.Folder(t.Context(), addon.ID)
	if err != nil || folder.Error != errGuest || folder.AllowGuest {
		t.Fatalf("a guest's session: failure %q, allowed %v, %v; want guest_session, not allowed", folder.Error, folder.AllowGuest, err)
	}
	if _, err := e.service.Update(t.Context(), addon.ID, Changes{AllowGuest: new(true)}); err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	if folder, err = e.service.Folder(t.Context(), addon.ID); err != nil || folder.Error != "" || !folder.AllowGuest || folder.ScannedAt == nil {
		t.Fatalf("a guest's session allowed: failure %q, allowed %v, scanned at %v, %v", folder.Error, folder.AllowGuest, folder.ScannedAt, err)
	}
	other := serveSMBAs(t, &smbServer{challenge: true, flags: 1})
	if _, err := e.service.Update(t.Context(), addon.ID, Changes{Path: new(other.url().String())}); err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	if folder, err = e.service.Folder(t.Context(), addon.ID); err != nil || folder.Error != errGuest || folder.AllowGuest {
		t.Errorf("moved to another server: failure %q, allowed %v, %v; want guest_session, not allowed", folder.Error, folder.AllowGuest, err)
	}
}
