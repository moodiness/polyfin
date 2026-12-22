package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/plays"
)

// attemptJSON is one PlaybackInfo, including those that never become a
// playback. Times are milliseconds from the request, except the durations
// of each preparation step and the media request's own wait. Missing
// observations are null: zero is a valid sub-millisecond measurement.
type attemptJSON struct {
	ID            uint64    `json:"id"`
	Started       time.Time `json:"started"`
	Name          string    `json:"name"`
	User          string    `json:"user"`
	UserID        string    `json:"userId"`
	TitleID       string    `json:"titleId,omitempty"`
	App           string    `json:"app"`
	Device        string    `json:"device"`
	Source        string    `json:"source"`
	Tries         int       `json:"tries"`
	Delivery      string    `json:"delivery"`
	Reasons       []string  `json:"reasons"`
	Failure       string    `json:"failure"`
	Switched      bool      `json:"switched"`
	LookupMS      int64     `json:"lookupMs"`
	SourcesMS     *int64    `json:"sourcesMs"`
	SelectionMS   *int64    `json:"selectionMs"`
	AnalysisMS    *int64    `json:"analysisMs"`
	PreparationMS int64     `json:"preparationMs"`
	MediaWaitMS   *int64    `json:"mediaWaitMs"`
	FirstByteMS   *int64    `json:"firstByteMs"`
	ReportedMS    *int64    `json:"reportedMs"`
	StoppedMS     *int64    `json:"stoppedMs"`
}

func attemptDetails(a plays.Attempt, user string) attemptJSON {
	duration := func(d time.Duration) *int64 {
		if d == 0 {
			return nil
		}
		return new(d.Milliseconds())
	}
	offset := func(at time.Time) *int64 {
		if at.IsZero() {
			return nil
		}
		return new(at.Sub(a.Started).Milliseconds())
	}
	d := attemptJSON{ID: a.ID, Started: a.Started, Name: a.Name, User: user, UserID: a.User.String(), App: a.App, Device: a.DeviceName,
		Source: a.Source, Tries: a.Tries, Delivery: a.Delivery, Reasons: []string{}, Failure: a.Failure, Switched: a.Switched,
		LookupMS: a.Lookup.Milliseconds(), SourcesMS: duration(a.Sources), SelectionMS: duration(a.Selection),
		AnalysisMS: duration(a.Analysis), PreparationMS: a.Preparation.Milliseconds(),
		FirstByteMS: offset(a.FirstByte), ReportedMS: offset(a.Reported), StoppedMS: offset(a.Stopped)}
	if a.HasVersions {
		d.TitleID = a.Item.String()
	}
	if !a.FirstByte.IsZero() {
		d.MediaWaitMS = new(a.MediaWait.Milliseconds())
	}
	if a.Reasons != "" {
		d.Reasons = strings.Split(a.Reasons, ",")
	}
	return d
}

func (s statisticsRoutes) attempts(w http.ResponseWriter, r *http.Request) {
	if s.h.Plays == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	f, _, ok := s.filter(w, r)
	if !ok {
		return
	}
	attempts := s.h.Plays.Attempts(f.User)
	items := make([]attemptJSON, 0, len(attempts))
	if s.scope(r) != nil {
		// Members choose a request by its title, date and app. Keep source
		// names, version links and server-wide sequence numbers private.
		for i, a := range attempts {
			d := attemptDetails(a, "")
			d.UserID, d.TitleID, d.Source, d.Device = "", "", "", ""
			d.ID = uint64(i + 1)
			items = append(items, d)
		}
	} else if len(attempts) > 0 {
		users, err := s.h.Accounts.Users(r.Context())
		if err != nil {
			s.h.internalError(w, r, err)
			return
		}
		names := make(map[accounts.ID]string, len(users))
		for _, user := range users {
			names[user.ID] = user.Name
		}
		for _, a := range attempts {
			if name, ok := names[a.User]; ok {
				items = append(items, attemptDetails(a, name))
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "historyEnabled": s.h.Accounts.Settings().PlaybackHistory, "limit": plays.AttemptLimit})
}
