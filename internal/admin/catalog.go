package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/jellyfin"
	"github.com/moodiness/polyfin/internal/library"
)

type CatalogFinder func(context.Context, accounts.User, jellyfin.CatalogQuery) (jellyfin.CatalogPage, error)

func accountCatalogQuery(params url.Values) (jellyfin.CatalogQuery, bool) {
	var q jellyfin.CatalogQuery
	for key, values := range params {
		if len(values) != 1 {
			return q, false
		}
		value := values[0]
		switch key {
		case "search":
			q.Search = strings.TrimSpace(value)
			if q.Search == "" || utf8.RuneCountInString(q.Search) > 200 {
				return q, false
			}
		case "library", "series":
			id, err := accounts.ParseID(value)
			if err != nil || id == (accounts.ID{}) || id.String() != value {
				return q, false
			}
			if key == "series" {
				q.Series = id
			} else {
				q.Library = id
			}
		case "page", "season":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > 1000000 {
				return q, false
			}
			if key == "season" {
				q.Season = &n
			} else {
				q.Page = n
			}
		default:
			return q, false
		}
	}
	if q.Season != nil && !params.Has("series") {
		return q, false
	}
	modes := 0
	for _, key := range []string{"search", "library", "series"} {
		if params.Has(key) {
			modes++
		}
	}
	return q, len(params) == 0 || modes == 1
}

func (h *handler) accountCatalog(w http.ResponseWriter, r *http.Request) {
	q, ok := accountCatalogQuery(r.URL.Query())
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request_title")
		return
	}
	if h.Catalog == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	user := sessionFrom(r.Context()).User
	release, err := h.catalogs.take(r.Context(), user.ID, 2)
	if err != nil {
		return
	}
	defer release()
	q.TakeCheck = func(ctx context.Context) (func(), error) {
		return h.catalogChecks.take(ctx, user.ID, jellyfin.CatalogCheckLimit)
	}
	stream := r.Header.Get("Accept") == "application/x-ndjson"
	started := false
	send := func(page jellyfin.CatalogPage, done bool) error {
		if !started {
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Accel-Buffering", "no")
			started = true
		}
		if err := json.NewEncoder(w).Encode(struct {
			jellyfin.CatalogPage
			Done bool `json:"done"`
		}{page, done}); err != nil {
			return err
		}
		if !done {
			return http.NewResponseController(w).Flush()
		}
		return nil
	}
	if stream {
		q.Progress = func(page jellyfin.CatalogPage) error { return send(page, false) }
	}
	page, err := h.Catalog(r.Context(), user, q)
	if err != nil && started {
		// The missing final record prevents a partial page being cached.
		return
	}
	if errors.Is(err, library.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if stream {
		_ = send(page, true)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
