package admin

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// The addresses of an app link are under the path of its kind, followed by
// its token: /iptv/ for IPTV apps, /stremio/ for Stremio and Nuvio apps
// (see the jellyfin package's iptvoutput.go and stremiooutput.go).
const (
	iptvPath    = "/iptv/"
	stremioPath = "/stremio/"
)

// appLinkJSON is a link for an app as the account page lists it: its kind
// (for IPTV apps, iptv, a playlist link, or xtream, an Xtream sign-in), the
// device it was made for, when, and when it was last used.
type appLinkJSON struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func newAppLinkJSON(link accounts.AppLink) appLinkJSON {
	return appLinkJSON{ID: link.ID.String(), Kind: link.Kind, Name: link.Name, CreatedAt: link.CreatedAt, LastUsedAt: link.LastUsedAt}
}

// routeKinds are the kinds of the links the routes of kind serve: those of
// AppLinkIPTV serve Xtream sign-ins too, which take the same setting and
// permission (see accounts.Store.MayLinkApps).
func routeKinds(kind string) []string {
	if kind == accounts.AppLinkIPTV {
		return []string{accounts.AppLinkIPTV, accounts.AppLinkXtream}
	}
	return []string{kind}
}

// appLinkRoutes registers the routes of the links of kind under path, as
// in /admin/api/account/{path}: the user signed in lists, makes and
// revokes their own; administrators list and revoke any user's.
func (h *handler) appLinkRoutes(mux *http.ServeMux, kind, path string) {
	mux.Handle("GET /admin/api/account/"+path, h.signedIn(func(w http.ResponseWriter, r *http.Request) {
		h.writeAppLinks(w, r, sessionFrom(r.Context()).User, kind)
	}))
	mux.Handle("POST /admin/api/account/"+path, h.signedIn(func(w http.ResponseWriter, r *http.Request) {
		h.createAppLink(w, r, kind)
	}))
	mux.Handle("DELETE /admin/api/account/"+path+"/{id}", h.signedIn(func(w http.ResponseWriter, r *http.Request) {
		h.revokeLinkOf(w, r, kind, new(sessionFrom(r.Context()).User.ID))
	}))
	mux.Handle("GET /admin/api/users/{id}/"+path, h.administrator(func(w http.ResponseWriter, r *http.Request) {
		h.userAppLinks(w, r, kind)
	}))
	mux.Handle("DELETE /admin/api/"+path+"/{id}", h.administrator(func(w http.ResponseWriter, r *http.Request) {
		h.revokeLinkOf(w, r, kind, nil)
	}))
}

// userAppLinks lists a user's links of kind, for an administrator.
func (h *handler) userAppLinks(w http.ResponseWriter, r *http.Request, kind string) {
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
	h.writeAppLinks(w, r, user, kind)
}

// writeAppLinks answers user's links of the kinds of kind's routes (see
// routeKinds), with whether they may make one now (see
// accounts.Store.MayLinkApps), and the most they may keep of each kind.
func (h *handler) writeAppLinks(w http.ResponseWriter, r *http.Request, user accounts.User, kind string) {
	links, err := h.Accounts.AppLinks(r.Context(), user.ID, routeKinds(kind)...)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	result := make([]appLinkJSON, 0, len(links))
	for _, link := range links {
		result = append(result, newAppLinkJSON(link))
	}
	writeJSON(w, http.StatusOK, map[string]any{"allowed": h.Accounts.MayLinkApps(user, kind), "max": accounts.MaxAppLinks,
		"links": result})
}

// createAppLink makes a link of kind, named after its app's device; on the
// routes of IPTV apps, an Xtream sign-in when the body's kind is xtream.
// The answer holds the link's token, given this once. When the server's
// public address is set (null otherwise: the admin app completes them),
// it holds the addresses of the playlist and guide for an IPTV app; of
// the manifest for a Stremio app, and the stremio:// address that
// installs it, which only an https:// public address has, as Stremio
// apps install addons over HTTPS only, but from the device they run on;
// and for a Subsonic app, the user name it signs in with, the token
// being its password, and the server's address. That of an Xtream
// sign-in holds its user name and password, given this once, and the
// server's address apps sign in at, the public address, null without one.
func (h *handler) createAppLink(w http.ResponseWriter, r *http.Request, kind string) {
	var body struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Kind != "" {
		if !slices.Contains(routeKinds(kind), body.Kind) {
			writeError(w, http.StatusBadRequest, "invalid_app_link_kind")
			return
		}
		kind = body.Kind
	}
	user := sessionFrom(r.Context()).User
	link, token, err := h.Accounts.CreateAppLink(r.Context(), user.ID, kind, body.Name)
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
	base := h.Accounts.Settings().PublicAddress
	var server *string
	if base != "" {
		server = &base
	}
	switch kind {
	case accounts.AppLinkStremio:
		// The addon's address for Stremio apps, the one for Nuvio apps (see
		// the jellyfin package's stremioNuvioPath), and the collections
		// Nuvio apps import, with their install links when https://.
		var manifest, install, nuvio, nuvioInstall, collections *string
		if base != "" {
			manifest = new(base + stremioPath + token + "/manifest.json")
			nuvio = new(base + stremioPath + token + "/nuvio/manifest.json")
			collections = new(base + stremioPath + token + "/nuvio-collections.json")
			if rest, ok := strings.CutPrefix(*manifest, "https://"); ok {
				install = new("stremio://" + rest)
				nuvioInstall = new("nuvio://" + strings.TrimPrefix(*nuvio, "https://"))
			}
		}
		writeJSON(w, http.StatusCreated, struct {
			appLinkJSON
			Token        string  `json:"token"`
			Manifest     *string `json:"manifestUrl"`
			Install      *string `json:"installUrl"`
			Nuvio        *string `json:"nuvioManifestUrl"`
			NuvioInstall *string `json:"nuvioInstallUrl"`
			Collections  *string `json:"nuvioCollectionsUrl"`
		}{newAppLinkJSON(link), token, manifest, install, nuvio, nuvioInstall, collections})
		return
	case accounts.AppLinkSubsonic:
		writeJSON(w, http.StatusCreated, struct {
			appLinkJSON
			Token    string  `json:"token"`
			UserName string  `json:"userName"`
			Server   *string `json:"serverUrl"`
		}{newAppLinkJSON(link), token, user.Name, server})
		return
	case accounts.AppLinkXtream:
		writeJSON(w, http.StatusCreated, struct {
			appLinkJSON
			Server   *string `json:"serverUrl"`
			UserName string  `json:"userName"`
			Password string  `json:"password"`
		}{newAppLinkJSON(link), server, link.UserName, token})
		return
	}
	var playlist, guide *string
	if base != "" {
		playlist, guide = new(base+iptvPath+token+"/playlist.m3u"), new(base+iptvPath+token+"/guide.xml")
	}
	writeJSON(w, http.StatusCreated, struct {
		appLinkJSON
		Token    string  `json:"token"`
		Playlist *string `json:"playlistUrl"`
		Guide    *string `json:"guideUrl"`
	}{newAppLinkJSON(link), token, playlist, guide})
}

// revokeLinkOf deletes a link of the kinds of kind's routes (see
// routeKinds), of's only unless nil: its next request is refused, and a
// stream it plays ends within a recheck.
func (h *handler) revokeLinkOf(w http.ResponseWriter, r *http.Request, kind string, of *accounts.ID) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var link accounts.AppLink
	err := accounts.ErrNotFound
	for _, each := range routeKinds(kind) {
		if link, err = h.Accounts.RevokeAppLink(r.Context(), id, each, of); !errors.Is(err, accounts.ErrNotFound) {
			break
		}
	}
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
