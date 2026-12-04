package library

import (
	"context"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/eclipse"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The songs a playlist import matches its entries to (see package
// playlistimport): those of the user's music folders, read from the
// database at once, then those the searches of their music addons find,
// one search at a time and paced as background work, as no one waits for
// them. Both are stored as listings store them, so that a playlist can
// hold the song chosen.

// LocalSongs lists the songs of the music folders user reaches that keep
// keeps by their title and ISRC: their titles read in one statement, then
// the songs kept read whole and described.
func (s *Service) LocalSongs(ctx context.Context, user accounts.User, keep func(title, isrc string) bool) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var folders []accounts.ID
	for _, entry := range v.addons {
		if s.localMusic(entry) && entry.addon.HasMusic() && entry.content() == eclipse.ContentMusic {
			folders = append(folders, entry.addon.ID)
		}
	}
	if len(folders) == 0 {
		return nil, nil
	}
	found, err := s.local.MusicTracksNamed(ctx, folders, keep)
	if err != nil {
		return nil, err
	}
	var records, named []record
	for _, id := range folders {
		entry, _ := v.addon(id)
		var list []record
		for _, t := range found[id] {
			list = append(list, musicRecord(entry, trackEntry(t, 0, entry.content()), nil))
		}
		records = append(records, list...)
		named = append(named, stubs(entry, list)...)
	}
	if len(records) == 0 {
		return nil, nil
	}
	return s.musicItems(ctx, v, records, named)
}

// AddonSongs searches term with the searches of the music addons user
// reaches, music folders aside, one addon after the other, and lists the
// songs they found, each addon's in its order. Each search waits for its
// turn with the addon's server, after the other background requests (see
// pacing), and an answer kept serves it at once (see musicSearch). An
// addon that fails is left out; the first failure is returned when every
// addon failed.
func (s *Service) AddonSongs(ctx context.Context, user accounts.User, term string) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	if shortTerm(term) {
		return nil, nil
	}
	var records, named []record
	var failed error
	asked := 0
	for _, entry := range v.addons {
		if s.localMusic(entry) || !entry.addon.HasMusic() || !entry.addon.Music.Has("search") || entry.content() != eclipse.ContentMusic {
			continue
		}
		asked++
		results, err := s.pacedMusicSearch(ctx, entry, term)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			failed = cmpOr(failed, err)
			continue
		}
		var list []record
		for _, t := range results.Tracks {
			if r := musicRecord(entry, trackEntry(t, 0, entry.content()), nil); r.Kind == KindTrack {
				list = append(list, r)
			}
		}
		records = append(records, list...)
		named = append(named, stubs(entry, list)...)
	}
	if failed != nil && len(records) == 0 && asked > 0 {
		return nil, failed
	}
	if len(records) == 0 {
		return nil, nil
	}
	return s.musicItems(ctx, v, records, named)
}

// pacedMusicSearch searches term with entry once the addon's server gives
// background work its turn, unless an answer kept serves it.
func (s *Service) pacedMusicSearch(ctx context.Context, entry installed, term string) (eclipse.Results, error) {
	key := entry.musicKey("search", musicName(term), 0)
	if kept, ok := s.musicCache.searches.answers.Get(key); ok {
		return kept.value, nil
	}
	release, err := s.pace.wait(ctx, stremio.HostOf(entry.addon.ManifestURL), paceMetas, true)
	if err != nil {
		return eclipse.Results{}, err
	}
	defer release()
	return s.musicSearch(ctx, entry, term)
}
