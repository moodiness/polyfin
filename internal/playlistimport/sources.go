package playlistimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/playlists"
)

// MaxEntries bounds the entries an import reads, as a playlist's.
const MaxEntries = playlists.MaxEntries

// ErrTooManyEntries reports a source or a file of more than MaxEntries
// songs.
var ErrTooManyEntries = errors.New("more songs than a playlist holds")

// Entry is a song a source lists, as it names it. Key tells it from the
// source's other entries from one read to the next: the source's own
// identifier when it gives one, else its ISRC, else its artist and title
// (see entryKeys). Duration is 0 when the source does not tell it.
type Entry struct {
	Key      string
	Title    string
	Artist   string
	Album    string
	Duration time.Duration
	ISRC     string
}

// Listing is what a source holds: its name and its songs, in order.
type Listing struct {
	Name    string
	Entries []Entry
}

// SourcePlaylist is a playlist a service lists for a user, to import:
// Ref names it among the service's (see Request.Ref). Tracks is how many
// songs it holds, -1 when the listing does not tell. Kind tells the
// user's own (own), those made for them (made_for), those they
// collaborate on (collaborative), and their liked songs (liked).
type SourcePlaylist struct {
	Ref    string
	Name   string
	Owner  string
	Tracks int
	Kind   string
}

// The problems that stop an import or a sync, as the admin API names them.
const (
	ProblemNotFound       = "not_found"
	ProblemPrivate        = "private"
	ProblemUnreachable    = "unreachable"
	ProblemNoKey          = "no_key"
	ProblemInvalidKey     = "invalid_key"
	ProblemNotConnected   = "not_connected"
	ProblemEmpty          = "empty"
	ProblemTooManyEntries = "too_many_entries"
	ProblemTooMany        = "too_many_playlists"
	ProblemPlaylistGone   = "playlist_gone"
	ProblemInternal       = "internal"
)

// sourceError is a failure to read a source, with the problem it is.
type sourceError struct {
	problem string
	err     error
}

func (e *sourceError) Error() string { return e.problem + ": " + e.err.Error() }
func (e *sourceError) Unwrap() error { return e.err }

func failure(problem string, format string, args ...any) error {
	return &sourceError{problem: problem, err: fmt.Errorf(format, args...)}
}

// problemOf is the problem err is, ProblemInternal for any but a source's.
func problemOf(err error) string {
	if e, ok := errors.AsType[*sourceError](err); ok {
		return e.problem
	}
	if errors.Is(err, ErrTooManyEntries) {
		return ProblemTooManyEntries
	}
	return ProblemInternal
}

// ProblemOf is the problem err tells of a source, the sources' problems
// alone: ok is false for any other error.
func ProblemOf(err error) (problem string, ok bool) {
	if e, ok := errors.AsType[*sourceError](err); ok {
		return e.problem, true
	}
	return "", false
}

// pace spaces the requests to a service: one each gap at most, and none
// while the service asked to wait.
type pace struct {
	gap time.Duration
	now func() time.Time

	mu   sync.Mutex
	next time.Time
}

// wait waits for the turn of a request.
func (p *pace) wait(ctx context.Context) error {
	p.mu.Lock()
	now := p.now()
	at := later(p.next, now)
	p.next = at.Add(p.gap)
	p.mu.Unlock()
	if d := at.Sub(now); d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

// hold has the requests wait d from now.
func (p *pace) hold(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next = later(p.next, p.now().Add(d))
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

const (
	// maxAnswer bounds a service's answer read.
	maxAnswer = 32 << 20
	// requestTimeout bounds a request to a service.
	requestTimeout = 30 * time.Second
	// maxHold bounds how long a service asking to wait is waited for, a
	// request retried after: the import fails past it.
	maxHold = 5 * time.Minute
	// defaultHold is the wait after a refusal for the rate that says none.
	defaultHold = time.Minute
	// tries is how many times a request refused for the rate is sent.
	tries = 3
)

// fetch sends a GET request to a service in its turn, and reads its JSON
// answer into v. A refusal for the rate (429) holds the service's
// requests as long as its Retry-After says, defaultHold without, maxHold
// at most, and the request is sent again, tries times in all. notFound,
// private and the others are the problems of the answers that say so;
// check reads the body of an answer that is no success first, when the
// service tells its errors there.
func (s *Service) fetch(ctx context.Context, p *pace, address string, header http.Header, v any,
	check func(status int, body []byte) error) error {
	for try := 1; ; try++ {
		if err := p.wait(ctx); err != nil {
			return err
		}
		status, body, wait, err := s.get(ctx, address, header)
		if err != nil {
			return failure(ProblemUnreachable, "%w", err)
		}
		if wait > 0 {
			p.hold(wait)
		}
		if status == http.StatusTooManyRequests && try < tries {
			p.hold(holdFor(wait, defaultHold))
			continue
		}
		if check != nil {
			if err := check(status, body); err != nil {
				return err
			}
		}
		switch {
		case status == http.StatusNotFound:
			return failure(ProblemNotFound, "%s answered %d", redactedAddress(address), status)
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return failure(ProblemPrivate, "%s answered %d", redactedAddress(address), status)
		case status < 200 || status > 299:
			return failure(ProblemUnreachable, "%s answered %d", redactedAddress(address), status)
		}
		if err := json.Unmarshal(body, v); err != nil {
			return failure(ProblemUnreachable, "%s answered what Polyfin cannot read: %w", redactedAddress(address), err)
		}
		return nil
	}
}

// holdFor is wait, else fallback, maxHold at most.
func holdFor(wait, fallback time.Duration) time.Duration {
	if wait <= 0 {
		wait = fallback
	}
	return min(wait, maxHold)
}

// get sends a GET request and reads its answer, and how long the service
// asks to wait before the next (Retry-After, or ListenBrainz's
// X-RateLimit-Reset-In once X-RateLimit-Remaining is 0).
func (s *Service) get(ctx context.Context, address string, header http.Header) (status int, body []byte, wait time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, nil, 0, err
	}
	for key, values := range header {
		request.Header[key] = values
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", s.userAgent)
	response, err := s.client.Do(request)
	if err != nil {
		return 0, nil, 0, err
	}
	defer response.Body.Close()
	body, err = io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return 0, nil, 0, err
	}
	return response.StatusCode, body, waitOf(response.Header), nil
}

// waitOf is how long a service's answer asks to wait, 0 for none.
func waitOf(header http.Header) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(header.Get("Retry-After"))); err == nil && seconds > 0 {
		return min(time.Duration(seconds)*time.Second, maxHold)
	}
	if header.Get("X-RateLimit-Remaining") == "0" {
		if seconds, err := strconv.Atoi(strings.TrimSpace(header.Get("X-RateLimit-Reset-In"))); err == nil && seconds > 0 {
			return min(time.Duration(seconds)*time.Second, maxHold)
		}
	}
	return 0
}

// redactedAddress is an address without its query, which may hold a key.
func redactedAddress(address string) string {
	before, _, _ := strings.Cut(address, "?")
	return before
}

// entryKeys gives each entry its key: the source's own when it has one,
// else its ISRC, else its artist and title, folded; an entry found again
// in the same listing takes "#2", "#3" after its key. NUL characters,
// which a service's JSON may hold and PostgreSQL refuses, are dropped.
func entryKeys(entries []Entry) {
	seen := make(map[string]int, len(entries))
	for i := range entries {
		e := &entries[i]
		for _, field := range []*string{&e.Key, &e.Title, &e.Artist, &e.Album} {
			*field = strings.ReplaceAll(*field, "\x00", "")
		}
		switch {
		case e.Key != "":
		case e.ISRC != "":
			e.Key = "isrc:" + e.ISRC
		default:
			e.Key = "name:" + fold(e.Artist) + "|" + titleKey(e.Title)
		}
		seen[e.Key]++
		if n := seen[e.Key]; n > 1 {
			e.Key += "#" + strconv.Itoa(n)
		}
	}
}
