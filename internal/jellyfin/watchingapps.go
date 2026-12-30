package jellyfin

import (
	"context"
	"net/http"
	"slices"
	"time"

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

// watchingDates contains the previous play for suggestions on a single
// response. These dates never enter the episode's stored user data.
type watchingDates map[accounts.ID]*Time

// combinedPage merges the two newest-first lists before paging. Prefer
// resume points on ties and describe only the suggestions on this page.
func (h *Handler) combinedPage(ctx context.Context, user accounts.User, resumes []userdata.Entry, items []library.Item, q nextUpQuery, playing map[accounts.ID]bool, start, limit int) ([]library.Item, int, error) {
	q.byPlayDate = true
	next, err := h.nextUpEntries(ctx, user, q)
	if err != nil {
		return nil, 0, err
	}
	if len(next) == 0 {
		return window(items, start, limit), len(items), nil
	}
	// The visibility filters can leave gaps between resume points. Keep
	// every resumed series out of Next Up, even on a different page.
	seen := make(map[accounts.ID]bool, len(resumes))
	played := make(map[accounts.ID]*time.Time, len(resumes))
	for _, e := range resumes {
		seen[e.Series] = true
		played[e.Item] = e.LastPlayed
	}
	row := make([]nextUpEntry, 0, len(items)+len(next))
	i := 0
	for _, e := range next {
		if seen[e.series] || playing[e.episode] {
			continue
		}
		seen[e.series] = true
		for i < len(items) && !before(played[items[i].ID], e.date) {
			row = append(row, nextUpEntry{resume: &items[i]})
			i++
		}
		row = append(row, e)
	}
	for ; i < len(items); i++ {
		row = append(row, nextUpEntry{resume: &items[i]})
	}
	return h.describeNextUp(ctx, user, row, start, limit, q.dates)
}

// A stale card should not hide a different episode or a series in
// progress. Check both possible suggestions before deduplication: the
// app may have asked for the rewatch or just the next unplayed episode.
func (h *Handler) isWatchingSuggestion(ctx context.Context, user accounts.User, item library.Item) (bool, error) {
	counts, err := h.UserData.EpisodeCounts(ctx, user.ID, []accounts.ID{item.SeriesID})
	if err != nil || counts[item.SeriesID].Resumable > 0 {
		return false, err
	}
	entries, err := h.nextUpEntries(ctx, user, nextUpQuery{rewatching: true, byPlayDate: true})
	return slices.ContainsFunc(entries, func(e nextUpEntry) bool { return e.series == item.SeriesID && e.episode == item.ID }), err
}
