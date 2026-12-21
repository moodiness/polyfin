package library

import (
	"context"
	"slices"
	"sync"

	"github.com/moodiness/polyfin/internal/accounts"
)

// WithPlayRecord shares the item's raw row between the opening, release
// check and lists of one PlaybackInfo. Each decodes its own copy and
// checks access as usual. An app may open a version instead of an item,
// in which case the regular lookup still finds its owner.
func (s *Service) WithPlayRecord(ctx context.Context, id accounts.ID) context.Context {
	if s.db == nil || isPreloaded(ctx, id) {
		return ctx
	}
	ahead, err := s.withPreloaded(ctx, []accounts.ID{id})
	if err != nil {
		return ctx
	}
	return ahead
}

// PlayLists holds the reads of one playback request. Versions and
// Subtitles can run together. Only a subtitle addon serving this title
// needs the video hash and file details (see WantsHints).
type PlayLists struct {
	Versions   func() ([]Version, bool, error)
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
			Versions:  func() ([]Version, bool, error) { return versions, true, nil },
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
		Versions: func() ([]Version, bool, error) {
			return s.resolvedVersions(ctx, user, t, v, staleNow)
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
