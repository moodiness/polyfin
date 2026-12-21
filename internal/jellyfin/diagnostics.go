package jellyfin

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/plays"
)

// A playTrace lives on the PlaybackInfo handler's goroutine. Candidate
// workers return their own timings to it. Only a snapshot is published,
// before writing the answer that lets the app start fetching the media.
type playTrace struct {
	plays.Attempt
	history *plays.History
	learn   bool
	sources plays.AttemptSources
}

func (h *Handler) newPlayTrace(r *http.Request, user accounts.User, item library.Item, arrived time.Time) *playTrace {
	// Keep the same exclusions as playback statistics. Pre-rolls in
	// particular must leave no trace of the titles they introduce.
	switch item.Kind {
	case library.KindPreroll, library.KindAudiobook, library.KindThemeSong:
		return &playTrace{Attempt: plays.Attempt{Started: arrived}}
	}
	device := callerFrom(r.Context()).Device
	name := item.Name
	if item.SeriesName != "" {
		name = item.SeriesName + " · " + name
	}
	learn := false
	if h.History != nil && h.Accounts != nil && (item.Kind == library.KindMovie || item.Kind == library.KindEpisode) {
		settings := h.Accounts.Settings()
		learn = settings.PlaybackHistory && slices.Contains(settings.VersionOrder, "reliability")
	}
	return &playTrace{history: h.History, learn: learn, Attempt: plays.Attempt{
		Started: arrived, Local: callerFrom(r.Context()).local, Lookup: time.Since(arrived), User: user.ID, Item: item.ID, Device: device.ID,
		Name: name, App: device.Client, DeviceName: device.DeviceName,
		HasVersions: item.Kind == library.KindMovie || item.Kind == library.KindEpisode,
	}}
}

func (p *playTrace) ready(session string, d playback.Decision) {
	p.Delivery = delivery(d)
	p.Reasons = strings.Join(d.Reasons, ",")
	p.save(session)
}

func (p *playTrace) save(session string) {
	if p.history == nil {
		return
	}
	p.Preparation = time.Since(p.Started)
	if p.Failure != "" && p.Failure != plays.FailedNoStream {
		p.sources = plays.AttemptSources{}
	}
	p.history.RecordSourceAttempt(p.Attempt, session, p.sources)
	p.history = nil
}

// An app closing a request is different from the server refusing a play.
func (p *playTrace) finish(ctx context.Context) {
	if p.history == nil {
		return
	}
	if ctx.Err() == context.DeadlineExceeded {
		p.Failure = "timeout"
	} else if ctx.Err() != nil {
		p.Failure = "cancelled"
	} else if p.Failure == "" {
		p.Failure = "request_error"
	}
	p.save("")
}
