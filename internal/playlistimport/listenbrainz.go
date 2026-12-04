package playlistimport

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ListenBrainz: the public playlists of a user, and those ListenBrainz
// made for them, read without signing in through its API
// (https://listenbrainz.readthedocs.io/en/latest/users/api/playlist.html).
// Its answers tell how many requests remain (X-RateLimit-Remaining) and
// when they come back (X-RateLimit-Reset-In): Polyfin waits as long once
// none remain, and spaces its requests listenBrainzGap apart.

const (
	// listenBrainzURL is ListenBrainz's API.
	listenBrainzURL = "https://api.listenbrainz.org"
	// listenBrainzGap spaces Polyfin's requests to ListenBrainz.
	listenBrainzGap = 250 * time.Millisecond
	// listenBrainzPage is how many playlists a listing asks for at a time,
	// the most ListenBrainz gives; maxSourcePlaylists bounds a listing.
	listenBrainzPage   = 100
	maxSourcePlaylists = 1000
)

var (
	// mbidPattern is a MusicBrainz identifier, as ListenBrainz names its
	// playlists and recordings.
	mbidPattern = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	// userNamePattern is a ListenBrainz or Last.fm user name.
	userNamePattern = regexp.MustCompile(`^[\p{L}\p{N}._-]{1,64}$`)
)

// listenBrainzRef is the identifier of a ListenBrainz playlist, given as
// it is or by its address; empty when ref names none.
func listenBrainzRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if !strings.Contains(ref, "/") || strings.Contains(ref, "listenbrainz.org/playlist/") {
		if id := mbidPattern.FindString(ref); id != "" {
			return strings.ToLower(id)
		}
	}
	return ""
}

// jspf is a playlist as ListenBrainz gives it.
type jspf struct {
	Title      string `json:"title"`
	Identifier string `json:"identifier"`
	Creator    string `json:"creator"`
	Extension  map[string]struct {
		Public     *bool  `json:"public"`
		CreatedFor string `json:"created_for"`
		TrackCount *int   `json:"track_count"`
	} `json:"extension"`
	Track []struct {
		Title      string          `json:"title"`
		Creator    string          `json:"creator"`
		Album      string          `json:"album"`
		Duration   int64           `json:"duration"`
		Identifier json.RawMessage `json:"identifier"`
	} `json:"track"`
}

// public reports whether a playlist says it is public: one that does not
// say is, as ListenBrainz gives only public playlists without sign-in.
func (p jspf) public() bool {
	for _, e := range p.Extension {
		if e.Public != nil && !*e.Public {
			return false
		}
	}
	return true
}

func (p jspf) tracks() int {
	for _, e := range p.Extension {
		if e.TrackCount != nil {
			return *e.TrackCount
		}
	}
	return -1
}

// ListenBrainzPlaylists lists the public playlists of a ListenBrainz
// user, then those ListenBrainz made for them.
func (s *Service) ListenBrainzPlaylists(ctx context.Context, user string) ([]SourcePlaylist, error) {
	user = strings.TrimSpace(user)
	if !userNamePattern.MatchString(user) {
		return nil, failure(ProblemNotFound, "no such ListenBrainz user name")
	}
	var found []SourcePlaylist
	for _, kind := range []struct{ path, kind string }{{"playlists", "own"}, {"playlists/createdfor", "made_for"}} {
		for offset := 0; offset < maxSourcePlaylists; offset += listenBrainzPage {
			var page struct {
				PlaylistCount int `json:"playlist_count"`
				Playlists     []struct {
					Playlist jspf `json:"playlist"`
				} `json:"playlists"`
			}
			address := s.listenBrainzURL + "/1/user/" + url.PathEscape(user) + "/" + kind.path + "?" +
				url.Values{"count": {strconv.Itoa(listenBrainzPage)}, "offset": {strconv.Itoa(offset)}}.Encode()
			if err := s.fetch(ctx, &s.listenBrainzPace, address, nil, &page, nil); err != nil {
				return nil, err
			}
			for _, p := range page.Playlists {
				id := listenBrainzRef(p.Playlist.Identifier)
				if id == "" || !p.Playlist.public() {
					continue
				}
				found = append(found, SourcePlaylist{Ref: id, Name: p.Playlist.Title, Owner: p.Playlist.Creator, Tracks: p.Playlist.tracks(),
					Kind: kind.kind})
			}
			if len(page.Playlists) < listenBrainzPage || offset+listenBrainzPage >= page.PlaylistCount {
				break
			}
		}
	}
	return found, nil
}

// readListenBrainz reads a public ListenBrainz playlist, its songs keyed
// by their MusicBrainz recording. A private one, which ListenBrainz does
// not give without sign-in, is refused.
func (s *Service) readListenBrainz(ctx context.Context, ref string) (Listing, error) {
	id := listenBrainzRef(ref)
	if id == "" {
		return Listing{}, failure(ProblemNotFound, "no ListenBrainz playlist named")
	}
	var answer struct {
		Playlist jspf `json:"playlist"`
	}
	if err := s.fetch(ctx, &s.listenBrainzPace, s.listenBrainzURL+"/1/playlist/"+id, nil, &answer, nil); err != nil {
		return Listing{}, err
	}
	if !answer.Playlist.public() {
		return Listing{}, failure(ProblemPrivate, "the ListenBrainz playlist is private")
	}
	if len(answer.Playlist.Track) > MaxEntries {
		return Listing{}, ErrTooManyEntries
	}
	listing := Listing{Name: answer.Playlist.Title}
	for _, t := range answer.Playlist.Track {
		e := Entry{Title: strings.TrimSpace(t.Title), Artist: strings.TrimSpace(t.Creator), Album: strings.TrimSpace(t.Album),
			Duration: time.Duration(max(t.Duration, 0)) * time.Millisecond}
		// The identifier is a list of addresses, or one in older answers.
		var ids []string
		if err := json.Unmarshal(t.Identifier, &ids); err != nil {
			var one string
			_ = json.Unmarshal(t.Identifier, &one)
			ids = []string{one}
		}
		for _, address := range ids {
			if strings.Contains(address, "/recording/") {
				if recording := mbidPattern.FindString(address); recording != "" {
					e.Key = "mbid:" + strings.ToLower(recording)
				}
			}
		}
		if e.Title != "" {
			listing.Entries = append(listing.Entries, e)
		}
	}
	return listing, nil
}
