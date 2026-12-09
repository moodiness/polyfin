package admin

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/activity"
)

// Recent activity lists the entries about one user, and searches the whole
// log as the admin app reads it, in the language asked: the total counts
// the matches, which are paged among themselves, and the search narrows
// the type and user filters. A malformed user and an overlong search are
// refused; an unknown user has no entry.
func TestActivityIsFilteredByUserAndSearched(t *testing.T) {
	t.Parallel()
	var log *activity.Store
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { log = o.Activity })
	admin := api.signedIn("root", true)
	_, created, _ := admin.call(http.MethodPost, "/users", map[string]any{"name": "bob", "password": "correct horse"})
	bobID, err := accounts.ParseID(created["id"].(string))
	if err != nil {
		t.Fatalf("bob: %v", created)
	}
	bob := accounts.User{ID: bobID, Name: "bob"}
	for _, title := range []string{"Harbor Lights", "Élodie au jardin", "Harbor Lights 2", "Harbor Lights 3"} {
		log.PlaybackStarted(t.Context(), bob, title, accounts.ID{9}.String(), "TV")
	}
	// Newer than bob's: a search reaches past the first entries.
	for range 3 {
		log.SettingsSaved(t.Context(), "root")
	}

	list := func(query string) (int, []string, int, string) {
		t.Helper()
		var page struct {
			Items []activityEntryJSON `json:"items"`
			Total int                 `json:"total"`
			Error string              `json:"error"`
		}
		status := admin.raw(http.MethodGet, "/activity?"+query, "", &page)
		names := []string{}
		for _, e := range page.Items {
			names = append(names, e.Name)
		}
		return status, names, page.Total, page.Error
	}
	for _, c := range []struct {
		query string
		want  []string
		total int
	}{
		{"user=" + bobID.String(), []string{"bob is playing Harbor Lights 3 on TV", "bob is playing Harbor Lights 2 on TV", "bob is playing Élodie au jardin on TV",
			"bob is playing Harbor Lights on TV", "User bob was created"}, 5},
		{"user=" + accounts.ID{7}.String(), []string{}, 0},
		{"search=regarde+%C3%A9lodie&language=fr", []string{"bob regarde Élodie au jardin sur TV"}, 1},
		{"search=regarde&language=en", []string{}, 0},
		{"search=HARBOR&limit=1", []string{"bob is playing Harbor Lights 3 on TV"}, 3},
		{"search=harbor&limit=2&start=1", []string{"bob is playing Harbor Lights 2 on TV", "bob is playing Harbor Lights on TV"}, 3},
		{"search=bob&type=UserCreated&user=" + bobID.String(), []string{"User bob was created"}, 1},
		{"search=harbor&type=UserCreated&user=" + bobID.String(), []string{}, 0},
		{"search=" + url.QueryEscape(strings.Repeat("é", maxActivitySearch)), []string{}, 0},
	} {
		status, names, total, _ := list(c.query)
		if status != http.StatusOK || !slices.Equal(names, c.want) || total != c.total {
			t.Errorf("%.80s: %d %q of %d, want %q of %d", c.query, status, names, total, c.want, c.total)
		}
	}
	for query, code := range map[string]string{
		"user=bob": "invalid_user",
		"search=" + strings.Repeat("a", maxActivitySearch+1): "invalid_search",
	} {
		if status, _, _, got := list(query); status != http.StatusBadRequest || got != code {
			t.Errorf("%.20s: %d %q", query, status, got)
		}
	}
}
