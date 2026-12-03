package admin

import (
	"errors"
	"net/http"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// iptvPath is where the addresses of a link for IPTV apps are, followed by
// its token (see the jellyfin package's iptvoutput.go).
const iptvPath = "/iptv/"

// appLinkJSON is a link for an IPTV app as the account page lists it: the
// device it was made for, when, and when it was last used.
type appLinkJSON struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func newAppLinkJSON(link accounts.AppLink) appLinkJSON {
	return appLinkJSON{ID: link.ID.String(), Name: link.Name, CreatedAt: link.CreatedAt, LastUsedAt: link.LastUsedAt}
}

// ownAppLinks lists the links for IPTV apps of the user signed in (see
// writeAppLinks).
func (h *handler) ownAppLinks(w http.ResponseWriter, r *http.Request) {
	h.writeAppLinks(w, r, sessionFrom(r.Context()).User)
}

// userAppLinks lists a user's links for IPTV apps, for an administrator.
func (h *handler) userAppLinks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	user, err := h.Accounts.User(r.Context(), id)
	if accountError(w, err) {
		return
	} else if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.writeAppLinks(w, r, user)
}

// writeAppLinks answers user's links for IPTV apps, with whether they may
// make one now (see accounts.Store.MayLinkApps), and the most they may
// keep.
func (h *handler) writeAppLinks(w http.ResponseWriter, r *http.Request, user accounts.User) {
	links, err := h.Accounts.AppLinks(r.Context(), user.ID, accounts.AppLinkIPTV)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	result := make([]appLinkJSON, 0, len(links))
	for _, link := range links {
		result = append(result, newAppLinkJSON(link))
	}
	writeJSON(w, http.StatusOK, map[string]any{"allowed": h.Accounts.MayLinkApps(user, accounts.AppLinkIPTV), "max": accounts.MaxAppLinks,
		"links": result})
}

// createAppLink makes a link for an IPTV app, named after its device. The
// answer holds the link's token, given this once, and the addresses of
// its playlist and guide when the server's public address is set (null
// otherwise: the admin app completes them).
func (h *handler) createAppLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	user := sessionFrom(r.Context()).User
	link, token, err := h.Accounts.CreateAppLink(r.Context(), user.ID, accounts.AppLinkIPTV, body.Name)
	switch {
	case errors.Is(err, accounts.ErrInvalidAppLink):
		writeError(w, http.StatusBadRequest, "invalid_app_link_name")
		return
	case errors.Is(err, accounts.ErrAppLinksOff):
		writeError(w, http.StatusForbidden, "app_links_off")
		return
	case errors.Is(err, accounts.ErrTooManyAppLinks):
		writeError(w, http.StatusConflict, "too_many_app_links")
		return
	case err != nil:
		h.internalError(w, r, err)
		return
	}
	h.Activity.AppLinkMade(r.Context(), user, link)
	var playlist, guide *string
	if base := h.Accounts.Settings().PublicAddress; base != "" {
		playlist, guide = new(base+iptvPath+token+"/playlist.m3u"), new(base+iptvPath+token+"/guide.xml")
	}
	writeJSON(w, http.StatusCreated, struct {
		appLinkJSON
		Token    string  `json:"token"`
		Playlist *string `json:"playlistUrl"`
		Guide    *string `json:"guideUrl"`
	}{newAppLinkJSON(link), token, playlist, guide})
}

// revokeAppLink deletes a link of the user signed in: its next request is
// refused, and a stream it plays ends within a recheck.
func (h *handler) revokeAppLink(w http.ResponseWriter, r *http.Request) {
	h.revokeLinkOf(w, r, new(sessionFrom(r.Context()).User.ID))
}

// revokeAnyAppLink deletes any user's link, for an administrator.
func (h *handler) revokeAnyAppLink(w http.ResponseWriter, r *http.Request) {
	h.revokeLinkOf(w, r, nil)
}

// revokeLinkOf deletes a link for IPTV apps, of's only unless nil.
func (h *handler) revokeLinkOf(w http.ResponseWriter, r *http.Request, of *accounts.ID) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	link, err := h.Accounts.RevokeAppLink(r.Context(), id, of)
	if errors.Is(err, accounts.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.Activity.AppLinkRevokedBy(r.Context(), link, sessionFrom(r.Context()).User)
	w.WriteHeader(http.StatusNoContent)
}
