package admin

import (
	"context"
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
	release, err := h.catalogs.take(r.Context(), user.ID, 1)
	if err != nil {
		return
	}
	defer release()
	page, err := h.Catalog(r.Context(), user, q)
	if errors.Is(err, library.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, page)
}
