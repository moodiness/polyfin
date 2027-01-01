package library

import (
	"context"
	"slices"
	"sync"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// FreshVersions lists the viewer's current files without asking addons.
// Neither a stale list nor an expired link confirms a previous choice.
func (s *Service) FreshVersions(ctx context.Context, user accounts.User, id accounts.ID) []Version {
	versions, _, err := s.versionsOf(ctx, user, id, freshOnly)
	if err != nil {
		return nil
	}
	now := s.now()
	return slices.DeleteFunc(versions, func(v Version) bool { return !v.fresh(now) })
}

// WithRecords reads raw rows for one details or playback request, or batch of posters.
// Each caller decodes its own copy and checks access as usual. Unknown
// IDs (including a version instead of its owner) use the regular lookup.
func (s *Service) WithRecords(ctx context.Context, ids ...accounts.ID) context.Context {
	if s.db == nil || len(ids) == 1 && isPreloaded(ctx, ids[0]) {
		return ctx
	}
	ahead, err := s.withPreloaded(ctx, ids)
	if err != nil {
		return ctx
	}
	return ahead
}

// PlayLists holds the reads of one playback request. Versions and
// Subtitles can run together. Only a subtitle addon serving this title
// needs the video hash and file details (see WantsHints). For an explicit
// pick, Versions can return before the other addons answer if the file
// is already eligible on its own. A partial list remains incomplete.
type PlayLists struct {
	Versions   func(pick accounts.ID, eligible func(Version) bool) ([]Version, bool, error)
	Subtitles  func(SubtitleHints) ([]ExternalSubtitle, error)
	WantsHints bool
}

// ListsToPlay resolves the title and its user's access once for both the
// streams and the subtitles. No other request inherits the user's view,
// allowed addons or files. The two subtitle searches share the local
// files, but each appends its own addon's answers to a separate slice.
func (s *Service) ListsToPlay(ctx context.Context, user accounts.User, id accounts.ID) (PlayLists, error) {
	if versions, ok, err := s.fixedVersions(ctx, user, id); ok || err != nil {
		return PlayLists{
			Versions:  func(accounts.ID, func(Version) bool) ([]Version, bool, error) { return versions, true, nil },
			Subtitles: func(SubtitleHints) ([]ExternalSubtitle, error) { return nil, nil },
		}, err
	}
	t, v, err := s.target(ctx, user, id)
	if err != nil {
		return PlayLists{}, err
	}
	serving := subtitleAddons(t, v)
	files := sync.OnceValues(func() ([]ExternalSubtitle, error) { return s.keptFiles(ctx, id) })
	return PlayLists{
		Versions: func(pick accounts.ID, eligible func(Version) bool) ([]Version, bool, error) {
			playing := t
			if pick != (accounts.ID{}) && pick != id && eligible != nil {
				playing.pick = &playPick{pick, eligible}
			}
			versions, state, err := s.resolvedVersions(ctx, user, playing, v, staleNow)
			return versions, err == nil && state == VersionsReady, err
		},
		Subtitles: func(hints SubtitleHints) ([]ExternalSubtitle, error) {
			result, _, err := s.resolvedSubtitles(ctx, t, serving, hints, waitAll, func() ([]ExternalSubtitle, error) {
				kept, err := files()
				return slices.Clone(kept), err
			})
			return result, err
		},
		WantsHints: len(serving) != 0,
	}, nil
}

type playPick struct {
	id       accounts.ID
	eligible func(Version) bool
}

// Check the incoming list for a match before reading labels. Preview
// just that file and its duplicates to apply the usual ownership, mirror,
// torrent and block rules without publishing a partial set of links.
func (s *Service) pickReady(ctx context.Context, t target, serving []streamSource, lists [][]stremio.Stream, torrents bool, index int) bool {
	source := serving[index]
	for _, stream := range lists[index] {
		if !listable(stream) {
			continue
		}
		identity := streamIdentity(stream)
		var id accounts.ID
		if source.owner != (accounts.ID{}) {
			id = ownVersionID(t.item, source.owner, identity)
		} else {
			id = versionID(t.item, identity)
		}
		if id != t.pick.id {
			continue
		}
		matching := func(streams []stremio.Stream) []stremio.Stream {
			var matches []stremio.Stream
			for _, candidate := range streams {
				if streamIdentity(candidate) == identity {
					matches = append(matches, candidate)
				}
			}
			return matches
		}
		t.embedded = matching(t.embedded)
		selected := make([][]stremio.Stream, len(lists))
		for i, list := range lists {
			selected[i] = matching(list)
		}
		versions := s.buildVersions(t, serving, selected, torrents, s.versionChoices(ctx), true, nil)
		for _, v := range versions {
			if v.ID == id {
				return v.Origin.Addon == source.addon.ID && v.fresh(s.now()) && t.pick.eligible(v)
			}
		}
		return false
	}
	return false
}
