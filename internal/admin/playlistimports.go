package admin

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playlistimport"
)

// The routes of My account › Playlists: the imports of playlists from
// music services and files, their preview, and the syncs of those that
// follow their source (see package playlistimport), and the user's own
// playlists, which they delete there. Each user reaches the imports of
// their own playlists and those they started; an administrator any, and
// may import as another user's playlist.

func (h *handler) playlistImportRoutes(mux *http.ServeMux) {
	const base = "/admin/api/account/playlist-imports"
	mux.Handle("GET "+base, h.signedIn(h.playlistImports))
	mux.Handle("POST "+base, h.signedIn(h.startPlaylistImport))
	mux.Handle("POST "+base+"/file", h.signedIn(h.startPlaylistFileImport))
	mux.Handle("GET "+base+"/listenbrainz/{user}", h.signedIn(h.listenBrainzPlaylists))
	mux.Handle("GET "+base+"/spotify/playlists", h.signedIn(h.spotifyPlaylists))
	mux.Handle("POST "+base+"/spotify/sign-in", h.signedIn(h.startSpotifySignIn))
	mux.Handle("POST "+base+"/spotify/code", h.signedIn(h.finishSpotifySignIn))
	mux.Handle("DELETE "+base+"/spotify", h.signedIn(h.disconnectSpotify))
	mux.Handle("GET "+base+"/{id}", h.signedIn(h.playlistImport))
	mux.Handle("DELETE "+base+"/{id}", h.signedIn(h.deletePlaylistImport))
	mux.Handle("PUT "+base+"/{id}/entries/{position}", h.signedIn(h.choosePlaylistImportEntry))
	mux.Handle("GET "+base+"/{id}/entries/{position}/songs", h.signedIn(h.searchPlaylistImportSongs))
	mux.Handle("POST "+base+"/{id}/save", h.signedIn(h.savePlaylistImport))
	mux.Handle("PUT "+base+"/{id}/follow", h.signedIn(h.followPlaylistImport))
	mux.Handle("POST "+base+"/{id}/sync", h.signedIn(h.syncPlaylistImport))
	mux.Handle("DELETE /admin/api/account/playlists/{id}", h.signedIn(h.deleteOwnPlaylist))
}

// ownPlaylistJSON is a playlist of the user's own, as My account ›
// Playlists lists it.
type ownPlaylistJSON struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt"`
	HasEntries bool      `json:"hasEntries"`
}

type playlistImportJSON struct {
	ID       string `json:"id"`
	UserID   string `json:"userId"`
	UserName string `json:"userName"`
	// StartedBy is null once that account is gone.
	StartedBy     *playlistImportStarterJSON `json:"startedBy"`
	Source        string                     `json:"source"`
	Ref           string                     `json:"ref"`
	Name          string                     `json:"name"`
	State         string                     `json:"state"`
	Problem       *string                    `json:"problem"`
	Total         int                        `json:"total"`
	Done          int                        `json:"done"`
	PlaylistID    *string                    `json:"playlistId"`
	Follow        string                     `json:"follow"`
	SyncedAt      *time.Time                 `json:"syncedAt"`
	SyncAdded     int                        `json:"syncAdded"`
	SyncRemoved   int                        `json:"syncRemoved"`
	SyncUnmatched int                        `json:"syncUnmatched"`
	SyncProblem   *string                    `json:"syncProblem"`
	NextSyncAt    *time.Time                 `json:"nextSyncAt"`
	CreatedAt     time.Time                  `json:"createdAt"`
	Matched       int                        `json:"matched"`
	Likely        int                        `json:"likely"`
	NotFound      int                        `json:"notFound"`
	LeftOut       int                        `json:"leftOut"`
	Syncing       bool                       `json:"syncing"`
}

type playlistImportStarterJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func playlistImportOf(i playlistimport.Import) playlistImportJSON {
	j := playlistImportJSON{ID: i.ID.String(), UserID: i.User.String(), UserName: i.UserName, Source: i.Source, Ref: i.Ref, Name: i.Name,
		State: i.State, Total: i.Total, Done: i.Done, Follow: i.Follow, SyncedAt: i.SyncedAt, SyncAdded: i.SyncAdded,
		SyncRemoved: i.SyncRemoved, SyncUnmatched: i.SyncUnmatched, NextSyncAt: i.NextSyncAt, CreatedAt: i.CreatedAt,
		Matched: i.Counts.Matched, Likely: i.Counts.Likely, NotFound: i.Counts.NotFound, LeftOut: i.Counts.LeftOut, Syncing: i.Syncing}
	if i.Problem != "" {
		j.Problem = &i.Problem
	}
	if i.SyncProblem != "" {
		j.SyncProblem = &i.SyncProblem
	}
	if i.Playlist != nil {
		j.PlaylistID = new(i.Playlist.String())
	}
	if i.StartedBy != nil && i.StartedByName != nil {
		j.StartedBy = &playlistImportStarterJSON{ID: i.StartedBy.String(), Name: *i.StartedByName}
	}
	return j
}

type spotifyStatusJSON struct {
	Available   bool       `json:"available"`
	Connected   bool       `json:"connected"`
	Account     *string    `json:"account"`
	ConnectedAt *time.Time `json:"connectedAt"`
	Problem     *string    `json:"problem"`
}

func spotifyStatusOf(s playlistimport.SpotifyStatus) spotifyStatusJSON {
	j := spotifyStatusJSON{Available: s.Available, Connected: s.Connected, ConnectedAt: s.ConnectedAt}
	if s.Account != "" {
		j.Account = &s.Account
	}
	if s.Problem != "" {
		j.Problem = &s.Problem
	}
	return j
}

// playlistImportProblem answers a failure of the playlist imports.
func (h *handler) playlistImportProblem(w http.ResponseWriter, r *http.Request, err error) {
	if problem, ok := playlistimport.ProblemOf(err); ok {
		status := http.StatusBadRequest
		if problem == playlistimport.ProblemUnreachable {
			status = http.StatusBadGateway
		}
		writeError(w, status, "source_"+problem)
		return
	}
	switch {
	case errors.Is(err, playlistimport.ErrNotFound), errors.Is(err, accounts.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, playlistimport.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, playlistimport.ErrState):
		writeError(w, http.StatusConflict, "invalid_state")
	case errors.Is(err, playlistimport.ErrTooManyPending):
		writeError(w, http.StatusConflict, "too_many_imports")
	case errors.Is(err, playlistimport.ErrUnreadableFile):
		writeError(w, http.StatusBadRequest, "unreadable_file")
	case errors.Is(err, playlistimport.ErrTooManyEntries):
		writeError(w, http.StatusBadRequest, "too_many_entries")
	case errors.Is(err, playlistimport.ErrSpotifyUnavailable):
		writeError(w, http.StatusNotFound, "spotify_unavailable")
	case errors.Is(err, playlistimport.ErrInvalidRedirect):
		writeError(w, http.StatusBadRequest, "invalid_redirect")
	case errors.Is(err, playlistimport.ErrInvalidCode):
		writeError(w, http.StatusBadRequest, "invalid_code")
	default:
		h.internalError(w, r, err)
	}
}

// available answers 404 when the server offers no playlist imports.
func (h *handler) playlistImportsOffered(w http.ResponseWriter) bool {
	if h.PlaylistImports == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return false
	}
	return true
}

func (h *handler) playlistImports(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	user := sessionFrom(r.Context()).User
	list, err := h.PlaylistImports.List(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	spotify, err := h.PlaylistImports.SpotifyStatus(r.Context(), user.ID)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	own, err := h.PlaylistImports.Playlists(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	result := struct {
		Imports []playlistImportJSON `json:"imports"`
		// Playlists are the user's own, imported or not.
		Playlists     []ownPlaylistJSON `json:"playlists"`
		LastFM        bool              `json:"lastFm"`
		Spotify       spotifyStatusJSON `json:"spotify"`
		LastFMPeriods []string          `json:"lastFmPeriods"`
		MaxFileBytes  int               `json:"maxFileBytes"`
	}{Imports: make([]playlistImportJSON, len(list)), Playlists: make([]ownPlaylistJSON, len(own)), LastFM: h.Accounts.Settings().LastFMAPIKey != "",
		Spotify: spotifyStatusOf(spotify), LastFMPeriods: playlistimport.LastFMPeriods, MaxFileBytes: playlistimport.MaxFileBytes}
	for i, imp := range list {
		result.Imports[i] = playlistImportOf(imp)
	}
	for i, p := range own {
		result.Playlists[i] = ownPlaylistJSON{ID: p.ID.String(), Name: p.Name, CreatedAt: p.Created, HasEntries: p.HasEntries}
	}
	writeJSON(w, http.StatusOK, result)
}

// deleteOwnPlaylist deletes a playlist of the user's own, imported or
// not, or one an administrator reaches the import of (see
// playlistimport.Service.DeletePlaylist).
func (h *handler) deleteOwnPlaylist(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.PlaylistImports.DeletePlaylist(r.Context(), sessionFrom(r.Context()).User, id); err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// importOwner reads the user an import is for: the zero identifier for
// the user signed in.
func importOwner(w http.ResponseWriter, value string) (accounts.ID, bool) {
	if value == "" {
		return accounts.ID{}, true
	}
	id, err := accounts.ParseID(value)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return id, false
	}
	return id, true
}

func (h *handler) startPlaylistImport(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	var body struct {
		Source string `json:"source"`
		Ref    string `json:"ref"`
		Name   string `json:"name"`
		UserID string `json:"userId"`
		// Period and Count choose a Last.fm user's top tracks: Period
		// empty imports their loved tracks.
		Period string `json:"period"`
		Count  int    `json:"count"`
	}
	if !decode(w, r, &body) {
		return
	}
	owner, ok := importOwner(w, body.UserID)
	if !ok {
		return
	}
	ref := body.Ref
	if body.Source == playlistimport.SourceLastFM {
		ref = playlistimport.LastFMRef(body.Ref, body.Period, body.Count)
	}
	if body.Source == playlistimport.SourceFile {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	imp, err := h.PlaylistImports.Begin(r.Context(), sessionFrom(r.Context()).User,
		playlistimport.Request{Source: body.Source, Ref: ref, Name: body.Name, User: owner})
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, playlistImportOf(imp))
}

// startPlaylistFileImport imports the file the body holds, named by the
// name parameter.
func (h *handler) startPlaylistFileImport(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	owner, ok := importOwner(w, r.URL.Query().Get("userId"))
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, playlistimport.MaxFileBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large")
		return
	}
	imp, err := h.PlaylistImports.Begin(r.Context(), sessionFrom(r.Context()).User, playlistimport.Request{Source: playlistimport.SourceFile,
		FileName: r.URL.Query().Get("name"), Name: r.URL.Query().Get("playlist"), User: owner, File: data})
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, playlistImportOf(imp))
}

type sourcePlaylistJSON struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Owner  string `json:"owner"`
	Tracks *int   `json:"tracks"`
	Kind   string `json:"kind"`
}

func sourcePlaylistsOf(list []playlistimport.SourcePlaylist) []sourcePlaylistJSON {
	result := make([]sourcePlaylistJSON, len(list))
	for i, p := range list {
		result[i] = sourcePlaylistJSON{Ref: p.Ref, Name: p.Name, Owner: p.Owner, Kind: p.Kind}
		if p.Tracks >= 0 {
			result[i].Tracks = &p.Tracks
		}
	}
	return result
}

func (h *handler) listenBrainzPlaylists(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	list, err := h.PlaylistImports.ListenBrainzPlaylists(r.Context(), r.PathValue("user"))
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"playlists": sourcePlaylistsOf(list)})
}

func (h *handler) spotifyPlaylists(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	list, err := h.PlaylistImports.SpotifyPlaylists(r.Context(), sessionFrom(r.Context()).User.ID)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"playlists": sourcePlaylistsOf(list)})
}

func (h *handler) startSpotifySignIn(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	var body struct {
		Redirect string `json:"redirect"`
	}
	if !decode(w, r, &body) {
		return
	}
	// Spotify sends the browser back to the public address, as Settings
	// shows it to register; the browser's own serves only without one.
	redirect := body.Redirect
	if public := h.Accounts.Settings().PublicAddress; public != "" {
		redirect = public + "/admin" + playlistimport.SpotifyReturnPath
	}
	address, err := h.PlaylistImports.StartSpotify(sessionFrom(r.Context()).User.ID, redirect)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": address})
}

func (h *handler) finishSpotifySignIn(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	var body struct {
		Code  string `json:"code"`
		State string `json:"state"`
	}
	if !decode(w, r, &body) {
		return
	}
	status, err := h.PlaylistImports.FinishSpotify(r.Context(), sessionFrom(r.Context()).User, body.Code, body.State)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, spotifyStatusOf(status))
}

func (h *handler) disconnectSpotify(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	if err := h.PlaylistImports.DisconnectSpotify(r.Context(), sessionFrom(r.Context()).User.ID); err != nil {
		h.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type playlistImportEntryJSON struct {
	Position   int                     `json:"position"`
	Title      string                  `json:"title"`
	Artist     string                  `json:"artist"`
	Album      string                  `json:"album"`
	DurationMS int64                   `json:"durationMs"`
	ISRC       string                  `json:"isrc"`
	Status     *string                 `json:"status"`
	ItemID     *string                 `json:"itemId"`
	Choice     string                  `json:"choice"`
	Candidates []playlistCandidateJSON `json:"candidates"`
}

// playlistCandidateJSON is a song an entry may be matched to, its ID
// written as the other IDs of the admin API.
type playlistCandidateJSON struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist,omitempty"`
	Album      string `json:"album,omitempty"`
	DurationMS int64  `json:"durationMs,omitempty"`
	Local      bool   `json:"local,omitempty"`
	Match      string `json:"match"`
}

func playlistCandidateOf(c playlistimport.Candidate) playlistCandidateJSON {
	return playlistCandidateJSON{ID: c.Item.String(), Title: c.Title, Artist: c.Artist, Album: c.Album, DurationMS: c.DurationMS,
		Local: c.Local, Match: c.Match}
}

func playlistImportEntryOf(r playlistimport.Row) playlistImportEntryJSON {
	j := playlistImportEntryJSON{Position: r.Position, Title: r.Entry.Title, Artist: r.Entry.Artist, Album: r.Entry.Album,
		DurationMS: r.Entry.Duration.Milliseconds(), ISRC: r.Entry.ISRC, Choice: r.Choice,
		Candidates: make([]playlistCandidateJSON, len(r.Candidates))}
	if r.Status != "" {
		j.Status = &r.Status
	}
	if r.Item != nil {
		j.ItemID = new(r.Item.String())
	}
	for i, c := range r.Candidates {
		j.Candidates[i] = playlistCandidateOf(c)
	}
	return j
}

// playlistEntryPath rejects positions outside a playlist before binding
// them to the database's integer column, even on 64-bit servers.
func playlistEntryPath(w http.ResponseWriter, r *http.Request) (accounts.ID, int, bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return id, 0, false
	}
	position, err := strconv.Atoi(r.PathValue("position"))
	if err != nil || position < 0 || position >= playlistimport.MaxEntries {
		writeError(w, http.StatusNotFound, "not_found")
		return id, 0, false
	}
	return id, position, true
}

// searchPlaylistImportSongs answers the songs a search (q) finds for the
// user of an import being checked, for them to pick one as an entry's.
func (h *handler) searchPlaylistImportSongs(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, position, ok := playlistEntryPath(w, r)
	if !ok {
		return
	}
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if term == "" || utf8.RuneCountInString(term) > playlistimport.MaxSearchLength {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	found, err := h.PlaylistImports.Search(r.Context(), sessionFrom(r.Context()).User, id, position, term)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	songs := make([]playlistCandidateJSON, len(found))
	for i, c := range found {
		songs[i] = playlistCandidateOf(c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"songs": songs})
}

// maxEntriesPage bounds the entries a page of an import lists.
const maxEntriesPage = 500

func (h *handler) playlistImport(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	query := r.URL.Query()
	offset, _ := strconv.Atoi(query.Get("offset"))
	limit, err := strconv.Atoi(query.Get("limit"))
	if err != nil || limit <= 0 {
		limit = 100
	}
	user := sessionFrom(r.Context()).User
	imp, err := h.PlaylistImports.Get(r.Context(), user, id)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	rows, total, err := h.PlaylistImports.Entries(r.Context(), user, id, query.Get("filter"), offset, min(limit, maxEntriesPage))
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	entries := make([]playlistImportEntryJSON, len(rows))
	for i, row := range rows {
		entries[i] = playlistImportEntryOf(row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"import": playlistImportOf(imp), "entries": entries, "total": total})
}

func (h *handler) deletePlaylistImport(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.PlaylistImports.Delete(r.Context(), sessionFrom(r.Context()).User, id); err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) choosePlaylistImportEntry(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, position, ok := playlistEntryPath(w, r)
	if !ok {
		return
	}
	var body struct {
		ItemID  *string `json:"itemId"`
		LeftOut bool    `json:"leftOut"`
	}
	if !decode(w, r, &body) {
		return
	}
	choice := playlistimport.Choice{LeftOut: body.LeftOut}
	if body.ItemID != nil {
		item, err := accounts.ParseID(*body.ItemID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		choice.Item = &item
	}
	row, err := h.PlaylistImports.Choose(r.Context(), sessionFrom(r.Context()).User, id, position, choice)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, playlistImportEntryOf(row))
}

func (h *handler) savePlaylistImport(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Name   string `json:"name"`
		Follow string `json:"follow"`
	}
	if !decode(w, r, &body) {
		return
	}
	imp, err := h.PlaylistImports.Save(r.Context(), sessionFrom(r.Context()).User, id, body.Name, body.Follow)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, playlistImportOf(imp))
}

func (h *handler) followPlaylistImport(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Follow string `json:"follow"`
	}
	if !decode(w, r, &body) {
		return
	}
	imp, err := h.PlaylistImports.Follow(r.Context(), sessionFrom(r.Context()).User, id, body.Follow)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, playlistImportOf(imp))
}

func (h *handler) syncPlaylistImport(w http.ResponseWriter, r *http.Request) {
	if !h.playlistImportsOffered(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	imp, err := h.PlaylistImports.SyncNow(r.Context(), sessionFrom(r.Context()).User, id)
	if err != nil {
		h.playlistImportProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, playlistImportOf(imp))
}
