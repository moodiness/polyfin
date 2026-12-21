package jellyfin

import (
	"context"

	"github.com/moodiness/polyfin/internal/accounts"
)

// WithPlaybackDevice lets the administrator preview a device's ordering
// without writing a profile, opening media or creating a playback session.
func WithPlaybackDevice(ctx context.Context, user accounts.User, device accounts.Device, local bool) context.Context {
	return context.WithValue(ctx, callerKey{}, caller{User: user, Device: device, local: local, preview: true})
}

func networkPlayback(ctx context.Context, user accounts.User) accounts.NetworkPlayback {
	c := callerFrom(ctx)
	if c.APIKey != nil || c.Device.ID == (accounts.ID{}) || c.Device.UserID != user.ID {
		return accounts.NetworkPlayback{}
	}
	return c.Device.Playback.For(c.local)
}

// A configured maximum only lowers the limit the app and user already
// chose. Observed throughput changes ranking alone, never the limit.
func limitDevice(ctx context.Context, user accounts.User, request *playbackInfoRequest) {
	limit := int64(networkPlayback(ctx, user).MaxMbps) * 1_000_000
	if limit == 0 {
		return
	}
	if request.userLimit == 0 || limit < request.userLimit {
		request.userLimit = limit
	}
	current := appLimit(*request)
	if current <= 0 || limit < current {
		request.MaxStreamingBitrate = looseInt{value: limit, set: true}
	}
}

func appLimit(request playbackInfoRequest) int64 {
	if request.MaxStreamingBitrate.value <= 0 && request.DeviceProfile != nil && request.DeviceProfile.MaxStreamingBitrate != nil {
		return *request.DeviceProfile.MaxStreamingBitrate
	}
	return request.MaxStreamingBitrate.value
}

type PlaybackPreview struct {
	Target   int64 `json:"target"`
	Measured int64 `json:"measured"`
}

func (h *Handler) deviceBudget(ctx context.Context, user accounts.User) PlaybackPreview {
	network := networkPlayback(ctx, user)
	if network == (accounts.NetworkPlayback{}) {
		return PlaybackPreview{}
	}
	budget := PlaybackPreview{Target: int64(network.MaxMbps) * 1_000_000}
	lower := func(n int64) {
		if n > 0 && (budget.Target == 0 || n < budget.Target) {
			budget.Target = n
		}
	}
	lower(int64(user.MaxBitrate))
	c := callerFrom(ctx)
	if play, ok := h.devicePlayOf(ctx, c.Device.ID); ok {
		lower(appLimit(playbackInfoRequest{DeviceProfile: play.profile, MaxStreamingBitrate: play.bitrate}))
	}
	if network.Adaptive && h.History != nil {
		budget.Measured = h.History.DeviceRate(user.ID, c.Device.ID, c.local)
		lower(budget.Measured * 85 / 100)
	}
	return budget
}

// A title with missing metadata stays eligible. No estimate hides a
// version or overrides a pin, a named version or a local-first setting.
func bitrateRank(bitrate, target int64) int {
	if target == 0 {
		return 0
	}
	if bitrate <= 0 {
		return 1
	}
	if bitrate > target {
		return 2
	}
	return 0
}
