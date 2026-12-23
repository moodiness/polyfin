package admin

import (
	"context"
	"net/http"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/preferences"
)

// VersionChoices controls which version choices the caller's devices share.
type VersionChoices interface {
	VersionSettings(context.Context, accounts.ID) (preferences.VersionSettings, error)
	SetVersionSettings(context.Context, accounts.ID, bool, *bool) (preferences.VersionSettings, error)
}

func (h *handler) ownVersionChoice(w http.ResponseWriter, r *http.Request) {
	if h.VersionChoices == nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	user := sessionFrom(ctx).User.ID
	var settings preferences.VersionSettings
	var err error
	if r.Method == http.MethodPut {
		var body struct {
			Enabled      *bool `json:"enabled"`
			SeriesGroups *bool `json:"seriesGroups"`
		}
		if !decode(w, r, &body) {
			return
		}
		if body.Enabled == nil || (!*body.Enabled && body.SeriesGroups != nil && *body.SeriesGroups) {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		settings, err = h.VersionChoices.SetVersionSettings(ctx, user, *body.Enabled, body.SeriesGroups)
	} else {
		settings, err = h.VersionChoices.VersionSettings(ctx, user)
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}
