package playlistimport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Last.fm: a user's loved tracks and top tracks, public on their profile,
// read with the server's Last.fm API key
// (https://www.last.fm/api/show/user.getLovedTracks,
// https://www.last.fm/api/show/user.getTopTracks). Its terms allow 2
// requests a second on average over 5 minutes and 50,000 a month: Polyfin
// sends one a second at most, and reads lastFMPage songs a request.

const (
	// lastFMURL is Last.fm's API.
	lastFMURL = "https://ws.audioscrobbler.com/2.0/"
	// lastFMGap spaces Polyfin's requests to Last.fm.
	lastFMGap = time.Second
	// lastFMPage is how many songs a request reads, the most Last.fm
	// gives.
	lastFMPage = 1000
	// DefaultTopTracks is how many top tracks an import reads unless told,
	// MaxTopTracks the most.
	DefaultTopTracks = 100
	MaxTopTracks     = 1000
)

// LastFMPeriods are the periods of a user's top tracks, as Last.fm names
// them.
var LastFMPeriods = []string{"overall", "7day", "1month", "3month", "6month", "12month"}

// The errors of Last.fm's API Polyfin tells apart
// (https://www.last.fm/api/errorcodes).
const (
	lastFMInvalidParameters = 6
	lastFMInvalidKey        = 10
	lastFMSuspendedKey      = 26
	lastFMRateLimited       = 29
	lastFMLoginRequired     = 17
)

// lastFMRef is what a Last.fm import reads: a user's loved tracks, or
// their count top tracks of period.
type lastFMRef struct {
	user, period string
	count        int
	loved        bool
}

// parseLastFMRef reads a ref: "loved:<user>" or
// "top:<period>:<count>:<user>"; ok is false for any other.
func parseLastFMRef(ref string) (r lastFMRef, ok bool) {
	kind, rest, _ := strings.Cut(ref, ":")
	switch kind {
	case "loved":
		r = lastFMRef{user: rest, loved: true}
	case "top":
		parts := strings.SplitN(rest, ":", 3)
		if len(parts) != 3 {
			return r, false
		}
		count, err := strconv.Atoi(parts[1])
		if err != nil || count < 1 || count > MaxTopTracks || !validPeriod(parts[0]) {
			return r, false
		}
		r = lastFMRef{user: parts[2], period: parts[0], count: count}
	default:
		return r, false
	}
	return r, userNamePattern.MatchString(r.user)
}

func validPeriod(period string) bool {
	for _, p := range LastFMPeriods {
		if p == period {
			return true
		}
	}
	return false
}

// LastFMRef is the ref of a Last.fm user's loved tracks (period empty),
// or of their count top tracks of period, DefaultTopTracks when count is
// 0 or less.
func LastFMRef(user, period string, count int) string {
	user = strings.TrimSpace(user)
	if period == "" {
		return "loved:" + user
	}
	if count <= 0 {
		count = DefaultTopTracks
	}
	return "top:" + period + ":" + strconv.Itoa(count) + ":" + user
}

// lastFMTracks is a page of Last.fm's songs: a list, or one song alone.
type lastFMTracks struct {
	Track json.RawMessage `json:"track"`
	Attr  struct {
		TotalPages string `json:"totalPages"`
	} `json:"@attr"`
}

type lastFMTrack struct {
	Name     string `json:"name"`
	MBID     string `json:"mbid"`
	Duration string `json:"duration"`
	Artist   struct {
		Name string `json:"name"`
	} `json:"artist"`
}

// readLastFM reads a user's loved tracks, or top tracks, with the
// server's API key: songs keyed by their artist and title, as Last.fm
// names them. A user whose listening is private is refused.
func (s *Service) readLastFM(ctx context.Context, ref string) (Listing, error) {
	r, ok := parseLastFMRef(ref)
	if !ok {
		return Listing{}, failure(ProblemNotFound, "no Last.fm user named")
	}
	key := s.settings().LastFMAPIKey
	if key == "" {
		return Listing{}, failure(ProblemNoKey, "the server has no Last.fm API key")
	}
	method, root, limit := "user.getlovedtracks", "lovedtracks", lastFMPage
	if !r.loved {
		method, root, limit = "user.gettoptracks", "toptracks", min(r.count, lastFMPage)
	}
	listing := Listing{Name: r.user}
	for page := 1; ; page++ {
		query := url.Values{"method": {method}, "user": {r.user}, "api_key": {key}, "format": {"json"},
			"limit": {strconv.Itoa(limit)}, "page": {strconv.Itoa(page)}}
		if !r.loved {
			query.Set("period", r.period)
		}
		var answer map[string]json.RawMessage
		if err := s.fetch(ctx, &s.lastFMPace, s.lastFMURL+"?"+query.Encode(), nil, &answer, s.lastFMError); err != nil {
			return Listing{}, err
		}
		var tracks lastFMTracks
		if err := json.Unmarshal(answer[root], &tracks); err != nil {
			return Listing{}, failure(ProblemUnreachable, "Last.fm answered what Polyfin cannot read: %w", err)
		}
		var list []lastFMTrack
		if trimmed := bytes.TrimSpace(tracks.Track); len(trimmed) > 0 && trimmed[0] == '{' {
			var one lastFMTrack
			if err := json.Unmarshal(trimmed, &one); err == nil {
				list = []lastFMTrack{one}
			}
		} else if len(trimmed) > 0 {
			if err := json.Unmarshal(trimmed, &list); err != nil {
				return Listing{}, failure(ProblemUnreachable, "Last.fm answered what Polyfin cannot read: %w", err)
			}
		}
		for _, t := range list {
			seconds, _ := strconv.Atoi(t.Duration)
			e := Entry{Title: strings.TrimSpace(t.Name), Artist: strings.TrimSpace(t.Artist.Name), Duration: time.Duration(seconds) * time.Second}
			if e.Title != "" {
				listing.Entries = append(listing.Entries, e)
			}
		}
		pages, _ := strconv.Atoi(tracks.Attr.TotalPages)
		if !r.loved && len(listing.Entries) >= r.count {
			listing.Entries = listing.Entries[:r.count]
			break
		}
		if len(listing.Entries) > MaxEntries {
			return Listing{}, ErrTooManyEntries
		}
		if page >= pages || len(list) == 0 {
			break
		}
	}
	return listing, nil
}

// lastFMError reads the error an answer of Last.fm tells in its body,
// which it may send with a success status.
func (s *Service) lastFMError(_ int, body []byte) error {
	var e struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) != nil || e.Error == 0 {
		return nil
	}
	switch e.Error {
	case lastFMInvalidParameters:
		return failure(ProblemNotFound, "Last.fm: %s", e.Message)
	case lastFMLoginRequired:
		return failure(ProblemPrivate, "Last.fm: %s", e.Message)
	case lastFMInvalidKey, lastFMSuspendedKey:
		return failure(ProblemInvalidKey, "Last.fm: %s", e.Message)
	case lastFMRateLimited:
		s.lastFMPace.hold(defaultHold)
	}
	return failure(ProblemUnreachable, "Last.fm: error %d: %s", e.Error, e.Message)
}
