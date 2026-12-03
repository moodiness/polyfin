package jellyfin

import (
	"errors"
	"net/http"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Pre-rolls are the clips administrators choose for apps to play before
// movies and episodes (see package prerolls). Jellyfin apps ask for them as
// a title's intros, unless the user turned the app's cinema mode off:
// jellyfin-web before a video it plays from its start, full screen;
// Wholphin before any title played from its start; Jellyfin for Android
// TV before a movie played from its start. They queue the clips before the
// title and play each as an item of its own, through PlaybackInfo and the
// usual streams, conversion included, and report its playback. A clip's
// reports keep no user data, no history and no statistics, and the
// activity log does not record them;
// the session shows the clip playing.

// intros answers the clips the pre-roll rules choose for a play of an
// item, as Jellyfin answers its intro providers' videos: a QueryResult of
// the items to play first, empty for none. A movie or an episode is judged
// from what Polyfin keeps of it, asking no addon; other items get none.
// Each answer counts as a play for the rules' turns and waits (see
// prerolls.Store.Play): apps ask once a play starts.
func (h *Handler) intros(w http.ResponseWriter, r *http.Request) {
	id, ok := bindItem(w, r, func(bindErrors) {})
	if !ok {
		return
	}
	none := emptyResult{Items: []struct{}{}}
	if id == (accounts.ID{}) {
		// Jellyfin's user root folder, which has none.
		writeJSON(w, http.StatusOK, none)
		return
	}
	ctx := r.Context()
	user := callerFrom(ctx).User
	title, known, err := h.Library.IntroTitle(ctx, user, id)
	switch {
	case errors.Is(err, library.ErrNotFound):
		notFoundProblem(w)
		return
	case err != nil:
		h.internalError(w, r, err)
		return
	case !known:
		if h.itemExists(w, r, id) {
			writeJSON(w, http.StatusOK, none)
		}
		return
	}
	if h.Prerolls == nil || user.ID == (accounts.ID{}) {
		writeJSON(w, http.StatusOK, none)
		return
	}
	choice, err := h.Prerolls.Play(ctx, user, title)
	if err != nil {
		// The title plays without them.
		if ctx.Err() == nil {
			h.Logger.Warn("The pre-rolls of a play could not be chosen", "error", err)
		}
		writeJSON(w, http.StatusOK, none)
		return
	}
	// Jellyfin describes intros with all their fields, as an item's
	// details: apps play them from their media sources.
	dtos := make([]BaseItemDto, 0, len(choice.Clips))
	state := userState{reader: user.ID}
	for _, clip := range choice.Clips {
		item := library.PrerollItem(clip)
		dto := h.newItemDto(item, nil, true, state)
		h.addMediaSources(r, user, &dto, item, item.ID, true)
		dtos = append(dtos, dto)
	}
	writeJSON(w, http.StatusOK, QueryResult{Items: dtos, TotalRecordCount: len(dtos)})
}
