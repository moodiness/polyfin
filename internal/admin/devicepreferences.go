package admin

import (
	"net/http"

	"github.com/moodiness/polyfin/internal/accounts"
)

func (h *handler) setDevicePlayback(w http.ResponseWriter, r *http.Request) {
	user := sessionFrom(r.Context()).User.ID
	if r.PathValue("id") != "" {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		user = id
	}
	device, ok := pathID(w, r, "deviceId")
	if !ok {
		return
	}
	var body struct {
		Home   *accounts.NetworkPlayback `json:"home"`
		Remote *accounts.NetworkPlayback `json:"remote"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Home == nil || body.Remote == nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	p := accounts.DevicePlayback{Home: *body.Home, Remote: *body.Remote}
	if !p.Valid() {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.Accounts.SetDevicePlayback(r.Context(), user, device, p); accountError(w, err) {
		return
	} else if err != nil {
		h.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
