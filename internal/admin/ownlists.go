package admin

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/jellyfin"
	"github.com/moodiness/polyfin/internal/library"
)

// Watching is what My account shows of the user's lists and changes in
// them, as the Jellyfin API's Polyfin routes do: Continue Watching, whose
// titles can be taken off it, Next Up, whose series can be taken off it and
// put back, with the series dropped on a tracking service it leaves out,
// and the titles hidden from every list, which can be shown again.
type Watching interface {
	ResumeItems(ctx context.Context, user accounts.User) ([]jellyfin.ResumeItem, error)
	RemoveResume(ctx context.Context, user accounts.User, id accounts.ID) error
	NextUpItems(ctx context.Context, user accounts.User, count int) ([]library.Item, int, error)
	NextUpRemovals(ctx context.Context, user accounts.User) ([]jellyfin.NextUpRemoval, error)
	RemoveFromNextUp(ctx context.Context, user accounts.User, id accounts.ID) error
	NextUpDropped(ctx context.Context, user accounts.User) ([]jellyfin.DroppedSeries, error)
	PutBackOnNextUp(ctx context.Context, user accounts.User, id accounts.ID) error
	HiddenTitles(ctx context.Context, user accounts.User) ([]jellyfin.HiddenTitle, error)
	ShowTitle(ctx context.Context, user accounts.User, id accounts.ID) error
}

// resumeJSON is an item of Continue Watching: its resume point and the
// runtime it is measured against, in seconds, the runtime 0 when unknown.
type resumeJSON struct {
	Item         *liveItemJSON `json:"item"`
	Position     int64         `json:"position"`
	Runtime      int64         `json:"runtime"`
	Played       bool          `json:"played"`
	LastPlayedAt *time.Time    `json:"lastPlayedAt"`
}

// hiddenJSON is a title hidden from the user's lists, and when it was.
type hiddenJSON struct {
	Item     *liveItemJSON `json:"item"`
	HiddenAt time.Time     `json:"hiddenAt"`
}

// nextUpJSON is the user's Next Up: its first ownNextUpShown episodes and
// how many it has, the series they took off it and that are still off
// it, those they dropped on a tracking service, and their choices for
// the home screen and for removing a title from Continue Watching.
type nextUpJSON struct {
	Items                      []*liveItemJSON `json:"items"`
	Total                      int             `json:"total"`
	Removed                    []removedJSON   `json:"removed"`
	Dropped                    []droppedJSON   `json:"dropped"`
	WithResume                 bool            `json:"withResume"`
	CombineContinueWatching    bool            `json:"combineContinueWatching"`
	WatchingApps               string          `json:"watchingApps"`
	CombineWatchingAppsDefault bool            `json:"combineWatchingAppsDefault"`
}

// ownNextUpShown is how many episodes of their Next Up My account shows a
// user: the page tells how many more there are.
const ownNextUpShown = 100

// droppedJSON is a series dropped on tracking services, the services in
// the Tracking page's order, and the latest of their drop dates.
type droppedJSON struct {
	Item      *liveItemJSON `json:"item"`
	Services  []string      `json:"services"`
	DroppedAt time.Time     `json:"droppedAt"`
}

// removedJSON is a series taken off Next Up, and when it was.
type removedJSON struct {
	Item      *liveItemJSON `json:"item"`
	RemovedAt time.Time     `json:"removedAt"`
}

func (h *handler) ownResume(w http.ResponseWriter, r *http.Request) {
	if h.Watching == nil {
		writeJSON(w, http.StatusOK, []resumeJSON{})
		return
	}
	items, err := h.Watching.ResumeItems(r.Context(), sessionFrom(r.Context()).User)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	result := make([]resumeJSON, 0, len(items))
	for _, entry := range items {
		runtime := entry.Data.Runtime
		if runtime <= 0 {
			runtime = entry.Item.Runtime
		}
		result = append(result, resumeJSON{Item: newLiveItemJSON(entry.Item), Position: int64(entry.Data.Position.Seconds()),
			Runtime: int64(runtime.Seconds()), Played: entry.Data.Played, LastPlayedAt: entry.Data.LastPlayed})
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *handler) removeOwnResume(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if h.Watching == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	err := h.Watching.RemoveResume(r.Context(), sessionFrom(r.Context()).User, id)
	switch {
	case errors.Is(err, library.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case err != nil:
		h.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *handler) ownHidden(w http.ResponseWriter, r *http.Request) {
	if h.Watching == nil {
		writeJSON(w, http.StatusOK, []hiddenJSON{})
		return
	}
	titles, err := h.Watching.HiddenTitles(r.Context(), sessionFrom(r.Context()).User)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	result := make([]hiddenJSON, 0, len(titles))
	for _, title := range titles {
		result = append(result, hiddenJSON{Item: newLiveItemJSON(title.Item), HiddenAt: title.At})
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *handler) showOwnHidden(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if h.Watching == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := h.Watching.ShowTitle(r.Context(), sessionFrom(r.Context()).User, id); err != nil {
		h.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) ownNextUp(w http.ResponseWriter, r *http.Request) {
	user := sessionFrom(r.Context()).User
	result := nextUpJSON{Items: []*liveItemJSON{}, Removed: []removedJSON{}, Dropped: []droppedJSON{},
		WithResume: user.NextUpWithResume, CombineContinueWatching: user.CombineContinueWatching,
		WatchingApps: user.WatchingApps, CombineWatchingAppsDefault: h.Accounts.Settings().CombineWatchingApps}
	if h.Watching == nil {
		writeJSON(w, http.StatusOK, result)
		return
	}
	items, total, err := h.Watching.NextUpItems(r.Context(), user, ownNextUpShown)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	result.Total = total
	for _, item := range items {
		result.Items = append(result.Items, newLiveItemJSON(item))
	}
	removals, err := h.Watching.NextUpRemovals(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	for _, removal := range removals {
		result.Removed = append(result.Removed, removedJSON{Item: newLiveItemJSON(removal.Item), RemovedAt: removal.At})
	}
	dropped, err := h.Watching.NextUpDropped(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	for _, d := range dropped {
		result.Dropped = append(result.Dropped, droppedJSON{Item: newLiveItemJSON(d.Item), Services: d.Services, DroppedAt: d.At})
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *handler) removeOwnNextUp(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if h.Watching == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	err := h.Watching.RemoveFromNextUp(r.Context(), sessionFrom(r.Context()).User, id)
	switch {
	case errors.Is(err, library.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, jellyfin.ErrNoNextUp):
		writeError(w, http.StatusBadRequest, "invalid_request")
	case err != nil:
		h.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *handler) putBackOwnNextUp(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if h.Watching == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := h.Watching.PutBackOnNextUp(r.Context(), sessionFrom(r.Context()).User, id); err != nil {
		h.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Each switch changes only its own setting, including for clients that
// predate the combined row.
func (h *handler) setOwnNextUpSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WithResume              *bool   `json:"withResume"`
		CombineContinueWatching *bool   `json:"combineContinueWatching"`
		WatchingApps            *string `json:"watchingApps"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.WithResume == nil && body.CombineContinueWatching == nil && body.WatchingApps == nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	session := sessionFrom(r.Context())
	user, err := h.Accounts.UpdateUser(r.Context(), session.User.ID, accounts.UserChanges{
		NextUpWithResume: body.WithResume, CombineContinueWatching: body.CombineContinueWatching, WatchingApps: body.WatchingApps,
	}, session.TokenHash)
	if accountError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"withResume": user.NextUpWithResume, "combineContinueWatching": user.CombineContinueWatching, "watchingApps": user.WatchingApps,
	})
}
