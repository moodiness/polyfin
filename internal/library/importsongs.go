package library

import (
	"context"
	"slices"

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
	count := 0
	for _, tracks := range found {
		count += len(tracks)
	}
	records := make([]record, 0, count)
	var named []record
	for _, id := range folders {
		entry, _ := v.addon(id)
		start := len(records)
		for _, t := range found[id] {
			records = append(records, musicRecord(entry, trackEntry(t, 0, entry.content()), nil))
		}
		named = append(named, stubs(entry, records[start:])...)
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
	return s.addonSongs(ctx, user, term, func(_ context.Context, entry installed, results eclipse.Results) ([]record, error) {
		return songRecords(entry, results.Tracks), nil
	})
}

// AddonAlbumSongs searches term as AddonSongs does, and lists the songs of
// the first album each addon's search finds that keep keeps, by its title
// and artist, read from the album's page: a song named after its album,
// say, is seldom among the songs a search finds. The page waits for its
// turn with the addon's server too, unless it is kept.
func (s *Service) AddonAlbumSongs(ctx context.Context, user accounts.User, term string, keep func(title, artist string) bool) ([]Item, error) {
	return s.addonSongs(ctx, user, term, func(ctx context.Context, entry installed, results eclipse.Results) ([]record, error) {
		i := slices.IndexFunc(results.Albums, func(a eclipse.Album) bool { return a.ID != "" && keep(a.Title, a.Artist) })
		if i < 0 {
			return nil, nil
		}
		album, err := s.pacedAlbumPage(ctx, entry, results.Albums[i].ID)
		if err != nil {
			return nil, err
		}
		tracks := slices.Clone(album.Tracks)
		for j := range tracks {
			tracks[j].Album, tracks[j].AlbumID = cmpOr(tracks[j].Album, album.Title), cmpOr(tracks[j].AlbumID, album.ID)
			tracks[j].Artist = cmpOr(tracks[j].Artist, album.Artist)
		}
		return songRecords(entry, tracks), nil
	})
}

// songRecords are the records of the tracks an addon found that are
// songs.
func songRecords(entry installed, tracks []eclipse.Track) []record {
	var list []record
	for _, t := range tracks {
		if r := musicRecord(entry, trackEntry(t, 0, entry.content()), nil); r.Kind == KindTrack {
			list = append(list, r)
		}
	}
	return list
}

// addonSongs searches term with the searches of the music addons user
// reaches, one addon after the other, and lists the songs songs makes of
// each addon's answer.
func (s *Service) addonSongs(ctx context.Context, user accounts.User, term string,
	songs func(context.Context, installed, eclipse.Results) ([]record, error)) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	if shortTerm(term) {
		return nil, nil
	}
	var records, named []record
	var failed error
	answered := false
	for _, entry := range v.addons {
		if s.localMusic(entry) || !entry.addon.HasMusic() || !entry.addon.Music.Has("search") || entry.content() != eclipse.ContentMusic {
			continue
		}
		results, err := s.pacedMusicSearch(ctx, entry, term)
		var list []record
		if err == nil {
			list, err = songs(ctx, entry, results)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			failed = cmpOr(failed, err)
			continue
		}
		answered = true
		records = append(records, list...)
		named = append(named, stubs(entry, list)...)
	}
	if !answered {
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

// pacedAlbumPage reads an album's page from entry once the addon's server
// gives background work its turn, unless the page is kept.
func (s *Service) pacedAlbumPage(ctx context.Context, entry installed, id string) (eclipse.Album, error) {
	if _, ok := s.musicCache.albums.answers.Get(entry.musicKey("album", id, 0)); !ok {
		release, err := s.pace.wait(ctx, stremio.HostOf(entry.addon.ManifestURL), paceMetas, true)
		if err != nil {
			return eclipse.Album{}, err
		}
		defer release()
	}
	return s.albumPage(ctx, entry, id)
}
