package playlistimport

import (
	"context"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Finding an entry's song by hand: while an import is checked, the user
// searches the songs of the playlist's user, in their music folders and
// music addons, as apps search music, with the words they choose, and
// picks one as an entry's song (see Choose). A song picked so joins the
// entry's candidates, as MatchSearched, after those matching found: the
// next song found so replaces it, and taking the match back chooses
// what matching found, as for any song picked.

const (
	// MatchSearched is the match of a candidate the user found by
	// searching.
	MatchSearched = "searched"
	// MaxSearchLength bounds the words of a search, in characters.
	MaxSearchLength = 200
	// maxSearchResults bounds the songs a search lists.
	maxSearchResults = 20
)

// Search searches term, for the entry at position of an import ready to
// save that by may change, among the songs the import's user reaches:
// those of their music folders and music addons, as their apps search
// music, podcasts and audiobooks aside.
func (s *Service) Search(ctx context.Context, by accounts.User, id accounts.ID, position int, term string) ([]Candidate, error) {
	imp, err := s.reach(ctx, by, id)
	if err != nil {
		return nil, err
	}
	if imp.State != StateReady {
		return nil, ErrState
	}
	rows, err := s.rows(ctx, id, position, 1, false)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0].Position != position {
		return nil, ErrNotFound
	}
	owner, err := s.accounts.User(ctx, imp.User)
	if err != nil {
		return nil, err
	}
	songs, err := s.songs.SearchMusic(ctx, owner, strings.TrimSpace(term), []library.Kind{library.KindTrack}, maxSearchResults)
	if err != nil {
		return nil, err
	}
	found := make([]Candidate, 0, len(songs))
	for _, song := range songs {
		if song.Kind == library.KindTrack && !song.Podcast {
			found = append(found, songCandidate(song))
		}
	}
	return found, nil
}

// searched describes item as a candidate the user found, when it is a
// song the import's user reaches; ErrNotFound otherwise.
func (s *Service) searched(ctx context.Context, imp Import, item accounts.ID) (Candidate, error) {
	owner, err := s.accounts.User(ctx, imp.User)
	if err != nil {
		return Candidate{}, err
	}
	songs, err := s.songs.ItemsOf(ctx, owner, []accounts.ID{item}, []library.Kind{library.KindTrack})
	if err != nil {
		return Candidate{}, err
	}
	if len(songs) == 0 || songs[0].ID != item || songs[0].Podcast {
		return Candidate{}, ErrNotFound
	}
	return songCandidate(songs[0]), nil
}

// songCandidate is a song found by searching, as a candidate.
func songCandidate(song library.Item) Candidate {
	artists := make([]string, len(song.Artists))
	for i, a := range song.Artists {
		artists[i] = a.Name
	}
	return Candidate{Item: song.ID, Title: song.Name, Artist: strings.Join(artists, ", "), Album: song.Album,
		DurationMS: song.Runtime.Milliseconds(), Local: song.LocalFolder, Match: MatchSearched}
}
