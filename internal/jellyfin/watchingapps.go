package jellyfin

import (
	"context"
	"net/http"
	"slices"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/userdata"
)

// The bundled web player already combines its two sections from HomeRows.
// It needs both lists for the full Next Up page and its own home settings.
func (h *Handler) combineHome(r *http.Request, user accounts.User) bool {
	return !webApp(r) && h.Accounts.Settings().CombineWatchingFor(user)
}

// A viewer can have several saved positions in one series. Show the most
// recent one and leave all of them intact in My account.
func oneResumePerSeries(entries []userdata.Entry) []userdata.Entry {
	seen := map[accounts.ID]bool{}
	return slices.DeleteFunc(entries, func(e userdata.Entry) bool {
		if e.Series == (accounts.ID{}) {
			return false
		}
		if seen[e.Series] {
			return true
		}
		seen[e.Series] = true
		return false
	})
}

// combinedPage fills the part of the page past the last resume point
// from the Next Up index. Only describe episodes that fit on the page.
func (h *Handler) combinedPage(ctx context.Context, user accounts.User, resumes []userdata.Entry, items []library.Item, q nextUpQuery, playing map[accounts.ID]bool, start, limit int) ([]library.Item, int, error) {
	next, err := h.nextUpEntries(ctx, user, q)
	if err != nil {
		return nil, 0, err
	}
	// Remove series already represented, even on a different page.
	seen := make(map[accounts.ID]bool, len(resumes))
	for _, e := range resumes {
		seen[e.Series] = true
	}
	next = slices.DeleteFunc(next, func(e nextUpEntry) bool {
		if seen[e.series] || playing[e.episode] {
			return true
		}
		seen[e.series] = true
		return false
	})
	page := window(items, start, limit)
	if limit >= 0 {
		limit -= len(page)
	}
	episodes, total, err := h.describeNextUp(ctx, user, next, max(0, start-len(items)), limit)
	return append(page, episodes...), len(items) + total, err
}

// A stale card should not hide a different episode or a series in
// progress. Check both possible suggestions before deduplication: the
// app may have asked for the rewatch or just the next unplayed episode.
func (h *Handler) isWatchingSuggestion(ctx context.Context, user accounts.User, item library.Item) (bool, error) {
	counts, err := h.UserData.EpisodeCounts(ctx, user.ID, []accounts.ID{item.SeriesID})
	if err != nil || counts[item.SeriesID].Resumable > 0 {
		return false, err
	}
	entries, err := h.nextUpEntries(ctx, user, nextUpQuery{rewatching: true})
	return slices.ContainsFunc(entries, func(e nextUpEntry) bool { return e.series == item.SeriesID && e.episode == item.ID }), err
}
