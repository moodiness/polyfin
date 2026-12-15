package jellyfin

import (
	"net/http"
	"slices"
	"strings"
)

// addressToken reports whether r's address carries a token: a value in
// ApiKey or api_key, in any letter case, as the media routes read them
// (see readCredentials), whether or not the request is served for it, as
// a grant or a play session in the same address stands first (see
// streamAccess). A player sent to the source from such an address is
// sent through a ticket (see playback.Service.SendAway): one following a
// redirect may send the address it left on as its Referer, as Go's HTTP
// client does, and the token opens the whole API as its user.
func addressToken(r *http.Request) bool {
	for name, values := range r.URL.Query() {
		if (strings.EqualFold(name, "ApiKey") || strings.EqualFold(name, "api_key")) &&
			slices.ContainsFunc(values, func(value string) bool { return value != "" }) {
			return true
		}
	}
	return false
}

// hop answers /r/{ticket}, the address a player is sent to on its way to a
// source (see playback.Service.ServeHop): it needs no credentials, as the
// ticket stands for the request that was sent there.
func (h *Handler) hop(w http.ResponseWriter, r *http.Request) {
	h.Playback.ServeHop(w, r, r.PathValue("ticket"))
}
