package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
)

// channelSources tells the admin app how the sources of linked channels
// stand, held back or without a connection or tuner free, and tests them
// with the streams the library lists.
type channelSources struct {
	player   *playback.Service
	lib      *library.Service
	settings func() accounts.Settings
}

func (c channelSources) SourceState(ctx context.Context, source accounts.ID, channel string) (*time.Time, bool) {
	var held *time.Time
	if until, ok := c.player.HeldBack(channel); ok {
		held = &until
	}
	room := c.player.HasRoom(ctx, library.Version{Origin: library.Origin{Addon: source, Type: "tv", ID: channel}}, accounts.ID{})
	return held, !room
}

func (c channelSources) TestSource(ctx context.Context, user accounts.User, item accounts.ID, channel string) (string, error) {
	// A channel linked to another plays for the recordings alone.
	versions, err := c.lib.Versions(library.ForRecordings(ctx), user, item)
	if errors.Is(err, library.ErrNotFound) {
		return "", addons.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	// The channel's own streams, not those of the channels linked to it.
	versions = slices.DeleteFunc(versions, func(v library.Version) bool { return v.Origin.ID != channel })
	failure := playback.LiveDead
	for _, v := range versions[:min(len(versions), max(c.settings().VersionAttempts, 1))] {
		err := c.player.TestLive(playback.ForUser(ctx, user.ID), v)
		switch {
		case err == nil:
			return "", nil
		case errors.Is(err, playback.ErrSlotsInUse), errors.Is(err, playback.ErrTunersBusy):
			failure = "busy"
		default:
			failure = cmp.Or(playback.LiveFailure(err), playback.LiveDead)
		}
	}
	return failure, nil
}
