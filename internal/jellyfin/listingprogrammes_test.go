package jellyfin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// eventsAddon installs an addon whose TV catalog lists events, with
// Native EPG when epg is set (its guide days list no programme), and
// signs a member in.
func eventsAddon(t *testing.T, epg bool, events []stremio.Meta) (testServer, string, accounts.ID) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case path == "/manifest.json":
			manifest := stremio.Manifest{ID: "events", Name: "Events", Version: "1", Types: []string{"tv"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "stream"}},
				Catalogs:  []stremio.Catalog{{Type: "tv", ID: "events", Name: "Events"}}}
			if epg {
				manifest.Catalogs[0].Extra = []stremio.Extra{{Name: "date"}}
				manifest.BehaviorHints.EpgProvider = true
			}
			_ = json.NewEncoder(w).Encode(manifest)
		case path == "/catalog/tv/events.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": events})
		case strings.HasPrefix(path, "/catalog/tv/events/date="):
			_ = json.NewEncoder(w).Encode(map[string]any{"metasDetailed": events})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s := newTestServer(t, 10)
	s.user("member", nil)
	addon, err := s.addons.Install(t.Context(), addons.Shared(), server.URL+"/manifest.json", false)
	if err != nil {
		t.Fatal(err)
	}
	return s, s.signIn("member", "tv"), addon.ID
}

// An events addon without Native EPG lists each event as an entry of its
// TV catalog, its start in released or releaseInfo, or LIVE: each gives
// its channel a programme, in the guide, in what airs now and among the
// channel's programmes, as Native EPG programmes are. A year gives none,
// and neither does a start outside the days the guide reads.
func TestEventListingsGiveTheirChannelsAProgramme(t *testing.T) {
	t.Parallel()
	now := time.Now()
	events := []stremio.Meta{
		{ID: "ev:final", Type: "tv", Name: "Harbor vs Ridge", Released: now.Add(-30 * time.Minute).UTC().Format(time.RFC3339),
			Runtime: "105 min", Genres: []string{"Football"}},
		{ID: "ev:open", Type: "tv", Name: "Lantern Open", ReleaseInfo: stremio.Text(now.Add(3 * time.Hour).Format("2006-01-02 15:04"))},
		{ID: "ev:rally", Type: "tv", Name: "Quarry Rally", ReleaseInfo: "LIVE"},
		{ID: "ev:cup", Type: "tv", Name: "Ridge Cup", ReleaseInfo: stremio.Text(now.Add(5 * time.Hour).Format("02/01 15:04"))},
		{ID: "ev:season", Type: "tv", Name: "Harbor Season", ReleaseInfo: "2026"},
		{ID: "ev:later", Type: "tv", Name: "Lantern Later", Released: now.AddDate(0, 0, 30).UTC().Format(time.RFC3339)},
	}
	s, token, _ := eventsAddon(t, false, events)

	airingNow(t, s, token, "Harbor vs Ridge", "Quarry Rally")

	minEnd := url.QueryEscape(now.UTC().Format(time.RFC3339))
	maxStart := url.QueryEscape(now.AddDate(0, 0, 60).UTC().Format(time.RFC3339))
	var programs QueryResult
	s.get(t, "/LiveTv/Programs?MinEndDate="+minEnd+"&MaxStartDate="+maxStart+"&SortBy=StartDate", token, &programs)
	if got := programNames(programs); !slices.Equal(got, []string{"Harbor vs Ridge", "Quarry Rally", "Lantern Open", "Ridge Cup"}) {
		t.Fatalf("guide: %q", got)
	}
	length := func(p BaseItemDto) time.Duration { return time.Time(*p.EndDate).Sub(time.Time(*p.StartDate)) }
	final, open := programs.Items[0], programs.Items[2]
	if length(final) != 105*time.Minute || length(open) != 2*time.Hour ||
		!time.Time(*open.StartDate).Equal(now.Add(3*time.Hour).Truncate(time.Minute)) {
		t.Errorf("programme times: %v for %v, %v for %v", final.StartDate, length(final), open.StartDate, length(open))
	}

	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 6 {
		t.Fatalf("channels: %+v", channels.Items)
	}
	if current := channels.Items[0].CurrentProgram; current == nil || current.Name != "Harbor vs Ridge" {
		t.Errorf("Harbor vs Ridge airs now: %+v", current)
	}
	if current := channels.Items[4].CurrentProgram; current != nil {
		t.Errorf("a year gives no programme: %+v", current)
	}
	s.get(t, "/LiveTv/Programs?channelIds="+channels.Items[1].Id+"&MinEndDate="+minEnd, token, &programs)
	if got := programNames(programs); !slices.Equal(got, []string{"Lantern Open"}) {
		t.Errorf("Lantern Open's programmes: %q", got)
	}
	if status, body := s.call(http.MethodGet, "/LiveTv/Programs/"+programs.Items[0].Id, app("tv", token), nil); status != http.StatusOK {
		t.Errorf("programme: %d %s", status, body)
	}
}

// A channel mapped to an XMLTV guide shows that guide, whatever its
// listing says: LIVE, or a start long past, even when a limited read cuts
// its programmes. The programme of a listing fills a channel without a
// guide.
func TestXMLTVProgrammesComeBeforeListings(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	s, token, addon := eventsAddon(t, false, []stremio.Meta{
		{ID: "ev:harbor", Type: "tv", Name: "Harbor", ReleaseInfo: "LIVE"},
		{ID: "ev:stale", Type: "tv", Name: "Stale", Released: "2020-01-01T00:00:00.000Z"},
		{ID: "ev:ridge", Type: "tv", Name: "Ridge Final", Released: now.Add(-30 * time.Minute).Format(time.RFC3339)},
		{ID: "ev:lantern", Type: "tv", Name: "Lantern", Released: now.Add(-90 * time.Minute).Format(time.RFC3339)},
	})
	at := func(d time.Duration) string { return now.Add(d).Format("20060102150405 -0700") }
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="harbor-x"><display-name>Harbor</display-name></channel>
  <channel id="stale-x"><display-name>Stale</display-name></channel>
  <channel id="lantern-x"><display-name>Lantern</display-name></channel>
  <programme channel="harbor-x" start="%s" stop="%s"><title>Harbor Show</title></programme>
  <programme channel="stale-x" start="%s" stop="%s"><title>Stale Show</title></programme>
  <programme channel="lantern-x" start="%s" stop="%s"><title>Lantern Show</title></programme>
</tv>`, at(-time.Hour), at(time.Hour), at(-time.Hour), at(time.Hour), at(-30*time.Minute), at(time.Hour))
	guide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
	t.Cleanup(guide.Close)
	key := addons.LibraryKey{AddonID: addon, CatalogType: "tv", CatalogID: "events"}
	if _, err := s.addons.SetGuide(t.Context(), addons.Shared(), key, guide.URL+"/epg"); err != nil {
		t.Fatal(err)
	}
	if err := s.library.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	var current []string
	for _, channel := range channels.Items {
		name := ""
		if channel.CurrentProgram != nil {
			name = channel.CurrentProgram.Name
		}
		current = append(current, channel.Name+": "+name)
	}
	if want := []string{"Harbor: Harbor Show", "Stale: Stale Show", "Ridge Final: Ridge Final", "Lantern: Lantern Show"}; !slices.Equal(current, want) {
		t.Errorf("what the channels air: %q, want %q", current, want)
	}
	// A read limited to one programme reads the guide no further than the
	// first: Lantern's listing, earlier, still gives it nothing.
	var programs QueryResult
	minEnd := url.QueryEscape(now.Format(time.RFC3339))
	s.get(t, "/LiveTv/Programs?MinEndDate="+minEnd+"&SortBy=StartDate&Limit=1&EnableTotalRecordCount=false", token, &programs)
	if got := programNames(programs); len(got) != 1 || got[0] != "Harbor Show" && got[0] != "Stale Show" {
		t.Errorf("first programme: %q", got)
	}
}

// A catalog with Native EPG takes its programmes from its guide days
// alone: an entry's start gives it none.
func TestNativeEPGCatalogsTakeNoListingProgramme(t *testing.T) {
	t.Parallel()
	s, token, _ := eventsAddon(t, true, []stremio.Meta{
		{ID: "ev:quarry", Type: "tv", Name: "Quarry", Released: time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339)},
	})
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 1 || channels.Items[0].CurrentProgram != nil {
		t.Errorf("channels: %+v", channels.Items)
	}
	var programs QueryResult
	s.get(t, "/LiveTv/Programs", token, &programs)
	if len(programs.Items) != 0 {
		t.Errorf("programmes: %q", programNames(programs))
	}
}
