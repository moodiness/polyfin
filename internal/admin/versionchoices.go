package admin

import (
	"context"
	"net/http"

	"github.com/moodiness/polyfin/internal/accounts"
)

// VersionChoices controls whether the caller's devices share a preferred
// version for each movie and episode.
type VersionChoices interface {
	RememberVersions(context.Context, accounts.ID) (bool, error)
	SetRememberVersions(context.Context, accounts.ID, bool) error
}

func (h *handler) ownVersionChoice(w http.ResponseWriter, r *http.Request) {
	if h.VersionChoices == nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	user := sessionFrom(ctx).User.ID
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if r.Method == http.MethodPut {
		if !decode(w, r, &body) {
			return
		}
		if body.Enabled == nil {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		if err := h.VersionChoices.SetRememberVersions(ctx, user, *body.Enabled); err != nil {
			h.internalError(w, r, err)
			return
		}
	} else {
		enabled, err := h.VersionChoices.RememberVersions(ctx, user)
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		body.Enabled = &enabled
	}
	writeJSON(w, http.StatusOK, body)
}
