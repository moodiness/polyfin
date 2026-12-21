package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
)

type Discovery interface {
	WatchlistWaiting(context.Context, accounts.User, int, int, bool) (library.Page, error)
	FamilyCandidates(context.Context, accounts.User) ([]library.Item, error)
}

func (h *handler) requests(all bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page := 0
		if query.Has("page") {
			n, err := strconv.Atoi(query.Get("page"))
			if err != nil || n < 0 || n > 1000000 {
				writeError(w, http.StatusBadRequest, "invalid_page")
				return
			}
			page = n
		}
		var owner *accounts.ID
		if !all {
			user := sessionFrom(r.Context()).User.ID
			owner = &user
		}
		items, more, err := h.Accounts.ContentRequests(r.Context(), owner, query.Get("closed") == "true", page*accounts.RequestPageSize)
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "more": more})
	}
}

func (h *handler) requestResult(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, accounts.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request_title")
	case errors.Is(err, accounts.ErrOpenRequest):
		writeError(w, http.StatusConflict, "request_already_open")
	case errors.Is(err, accounts.ErrRequestChanged):
		writeError(w, http.StatusConflict, "request_changed")
	case errors.Is(err, accounts.ErrRequestLimit):
		writeError(w, http.StatusTooManyRequests, "request_limit")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusNotFound, "not_found")
	default:
		h.internalError(w, r, err)
	}
}

// Requesters need only the language choices, never the administrator's
// list of libraries or genres.
func (h *handler) requestLanguages(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Languages    []languageChoiceJSON `json:"languages"`
		AudioRegions []string             `json:"audioRegions"`
	}{languageChoices(), localization.AudioVariants})
}

func (h *handler) requestTitles(w http.ResponseWriter, r *http.Request) {
	if h.Sharing == nil || h.FindRequest == nil {
		writeJSON(w, http.StatusOK, []*liveItemJSON{})
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(r.URL.Query().Get("search"))) > 200 {
		h.requestResult(w, r, accounts.ErrInvalidRequest)
		return
	}
	h.searchAccountTitles(w, r, sessionFrom(r.Context()).User)
}

func (h *handler) requestContent(w http.ResponseWriter, r *http.Request) {
	var body accounts.RequestTitle
	if !decode(w, r, &body) {
		return
	}
	user := sessionFrom(r.Context()).User
	var item accounts.ContentRequest
	var err error
	if body.Match == nil {
		item, err = h.Accounts.RequestContent(r.Context(), user.ID, body)
	} else if strings.TrimSpace(body.Details) != "" {
		// Free-form requirements cannot be verified automatically.
		err = accounts.ErrInvalidRequest
	} else {
		item, err = h.Accounts.RequestFromCatalog(r.Context(), user, *body.Match, h.FindRequest)
	}
	if err != nil {
		h.requestResult(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *handler) cancelRequest(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		h.requestResult(w, r, h.Accounts.CancelRequest(r.Context(), sessionFrom(r.Context()).User.ID, id))
	}
}

func (h *handler) reviewRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		From   string `json:"from"`
		Status string `json:"status"`
		Reply  string `json:"reply"`
	}
	if decode(w, r, &body) {
		h.requestResult(w, r, h.Accounts.ReviewRequest(r.Context(), id, body.From, body.Status, body.Reply))
	}
}

func (h *handler) requestGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := h.Accounts.RequestGroups(r.Context())
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (h *handler) setRequestGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Automatic *bool `json:"automatic"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Automatic == nil {
		writeError(w, http.StatusBadRequest, "invalid_automatic")
		return
	}
	h.requestResult(w, r, h.Accounts.SetRequestGroup(r.Context(), id, *body.Automatic))
}

// Picking a title never changes the playlist or the user's tracking services.
func (h *handler) waitingTitles(w http.ResponseWriter, r *http.Request) {
	items := []*liveItemJSON{}
	if h.Discovery != nil {
		page, err := h.Discovery.WatchlistWaiting(r.Context(), sessionFrom(r.Context()).User, 0, 20, true)
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		for _, item := range page.Items {
			items = append(items, newLiveItemJSON(item))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
