package library

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/workfolder"
	"github.com/moodiness/polyfin/internal/xmltv"
)

// guideServer serves an XMLTV guide, compressed, counting downloads; status
// replaces it with an error while set.
type guideServer struct {
	mu        sync.Mutex
	body      string
	status    int
	downloads atomic.Int32
	url       string
}

func newGuideServer(t *testing.T, body string) *guideServer {
	t.Helper()
	g := &guideServer{body: body}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		g.downloads.Add(1)
		g.mu.Lock()
		body, status := g.body, g.status
		g.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		writer := gzip.NewWriter(w)
		_, _ = writer.Write([]byte(body))
		_ = writer.Close()
	}))
	t.Cleanup(server.Close)
	// The name says nothing of the compression: it is told by content.
	g.url = server.URL + "/guide.xml?token=secret"
	return g
}

func (g *guideServer) set(body string, status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.body, g.status = body, status
}

// xmltvTime formats a time as XMLTV does, in a zone of its own.
func xmltvTime(at time.Time) string {
	return at.In(time.FixedZone("", 3600)).Format("20060102150405 -0700")
}

func programme(channel string, start, stop time.Time, title string) string {
	return fmt.Sprintf(`<programme channel="%s" start="%s" stop="%s"><title>%s</title></programme>`, channel, xmltvTime(start), xmltvTime(stop), title)
}

// tvCatalog installs, in the server's addons, an addon whose live TV
// catalog lists channels, without a Native EPG guide.
func (e env) tvCatalog(scope addons.Scope, channels ...stremio.Meta) addons.LibraryKey {
	e.t.Helper()
	addon := &fakeAddon{
		manifest: stremio.Manifest{ID: "iptv", Name: "IPTV", Version: "1", Types: []string{"tv"},
			Resources: []stremio.Resource{{Name: "catalog"}}, Catalogs: []stremio.Catalog{{Type: "tv", ID: "channels", Name: "Channels"}}},
		catalogs: map[string][]stremio.Meta{"tv/channels": channels},
	}
	e.install(scope, addon)
	list, err := e.addons.Addons(e.t.Context(), scope)
	if err != nil || len(list) == 0 {
		e.t.Fatal(list, err)
	}
	return addons.LibraryKey{AddonID: list[len(list)-1].ID, CatalogType: "tv", CatalogID: "channels"}
}

// guideStatus is a catalog's first guide, zero without one, and how many
// of the catalog's channels are mapped.
type guideStatus struct {
	addons.Guide
	Matched int
}

func (e env) guideOf(scope addons.Scope, key addons.LibraryKey) guideStatus {
	e.t.Helper()
	libraries, err := e.addons.Libraries(e.t.Context(), scope)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, l := range libraries {
		if l.AddonID == key.AddonID && l.Catalog.ID == key.CatalogID && l.Guides != nil {
			status := guideStatus{Matched: l.GuideMapped}
			if len(l.Guides) > 0 {
				status.Guide = l.Guides[0]
			}
			return status
		}
	}
	e.t.Fatalf("no live TV catalog %v", key)
	return guideStatus{}
}

func programTitles(programs []Item) []string {
	result := make([]string, 0, len(programs))
	for _, p := range programs {
		result = append(result, p.Channel.Name+": "+p.Name)
	}
	return result
}

// A large grid and a limited listing read in several time windows must
// agree on channel order and list each start just once, even across a
// block boundary or when a programme spans two windows.
func TestGuideKeepsChannelOrderAcrossTheDay(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	const channels, hours = 47, 24
	e.searchedGuide(t, channels, hours, now, nil)
	if _, err := e.service.db.Exec(t.Context(), `INSERT INTO live_guide_programmes
		SELECT * FROM live_guide_programmes WHERE xmltv_id = 'tv:ch012'`); err != nil {
		t.Fatal(err)
	}
	q := GuideQuery{From: now, To: now.Add(hours * time.Hour)}
	all, err := e.service.Guide(t.Context(), e.member, q)
	if err != nil || len(all) != channels*hours {
		t.Fatalf("whole grid: %d programmes, %v", len(all), err)
	}
	for i := range all {
		if want := fmt.Sprintf("Show %d of ch%03d", i/channels, i%channels); all[i].Name != want {
			t.Fatalf("programme %d: got %q, want %q", i, all[i].Name, want)
		}
	}
	q.Limit = len(all) - 1
	page, err := e.service.Guide(t.Context(), e.member, q)
	if err != nil || !slices.Equal(programKeys(page), programKeys(all[:q.Limit])) {
		t.Fatalf("limited grid: %d programmes, %v", len(page), err)
	}
}

func TestGuideItemKeepsTheWholeSecondIdentifier(t *testing.T) {
	t.Parallel()
	channel := &Item{StremioID: "tv:one"}
	start := time.Date(2026, 12, 31, 1, 0, 0, 500_000_000, time.FixedZone("CET", 3600))
	p := xmltv.Programme{Start: start, Stop: start.Add(time.Minute), Title: "News", SubTitle: "Local", New: true}
	got, ok := guideItem(channel, p)
	want := itemID(programKey(channel.StremioID, "2026-12-31T00:00:00Z"))
	if !ok || got.ID != want || got.StartDate.Format(time.RFC3339Nano) != "2026-12-31T00:00:00Z" ||
		got.EndDate.Format(time.RFC3339Nano) != "2026-12-31T00:01:00Z" || got.Runtime != time.Minute ||
		got.EpisodeTitle != p.SubTitle || !got.New {
		t.Fatalf("programme: %+v", got)
	}
	p.Stop = start.Add(time.Millisecond)
	if _, ok := guideItem(channel, p); ok {
		t.Fatal("listing retained a programme with no duration at whole seconds")
	}
}

// A guide's channels match the catalog's by Stremio ID first, else by
// name once dressing is folded away; only the programmes of a day ago to
// eight days ahead are kept, and they feed the programme listings.
func TestXMLTVGuideFeedsTheCatalogsChannels(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	key := e.tvCatalog(addons.Shared(),
		stremio.Meta{ID: "tv:one", Type: "tv", Name: "FR: Une ᴴᴰ"},
		stremio.Meta{ID: "two.fr", Type: "tv", Name: "Deux"},
		stremio.Meta{ID: "tv:three", Type: "tv", Name: "Trois"},
	)
	guide := newGuideServer(t, `<?xml version="1.0" encoding="UTF-8"?><tv>
		<channel id="une"><display-name>Une</display-name></channel>
		<channel id="deux-by-name"><display-name>DEUX</display-name></channel>
		<channel id="other"><display-name>Autre</display-name></channel>`+
		programme("une", now.Add(-30*time.Minute), now.Add(30*time.Minute), "Le Journal")+
		programme("une", now.Add(30*time.Minute), now.Add(2*time.Hour), "Le Film")+
		programme("une", now.Add(-50*time.Hour), now.Add(-49*time.Hour), "Too old")+
		programme("une", now.Add(9*24*time.Hour), now.Add(9*24*time.Hour+time.Hour), "Too far")+
		programme("deux-by-name", now.Add(-time.Hour), now.Add(time.Hour), "By name")+
		// Declared nowhere, but the channel's Stremio ID: it wins, and
		// counts as a channel of the guide.
		programme("two.fr", now.Add(-time.Hour), now.Add(time.Hour), "By id")+
		programme("other", now.Add(-time.Hour), now.Add(time.Hour), "Unmatched")+
		`</tv>`)
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	status := e.guideOf(addons.Shared(), key)
	if status.Error != "" || status.FetchedAt == nil || !status.FetchedAt.Equal(now) || status.Channels != 4 || status.Matched != 2 {
		t.Fatalf("guide status: %+v", status)
	}

	programs, err := e.service.Programs(t.Context(), e.member, now.Add(-3*24*time.Hour), now.Add(10*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Deux: By id", "FR: Une ᴴᴰ: Le Journal", "FR: Une ᴴᴰ: Le Film"}
	if got := programTitles(programs); !slices.Equal(got, want) {
		t.Errorf("programmes %q, want %q", got, want)
	}
	airing, err := e.service.Programs(t.Context(), e.member, now, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if got := programTitles(airing); !slices.Equal(got, []string{"Deux: By id", "FR: Une ᴴᴰ: Le Journal"}) {
		t.Errorf("airing now: %q", got)
	}
	// A programme is found again by its identifier.
	item, err := e.service.Item(t.Context(), e.member, airing[1].ID)
	if err != nil || item.Name != "Le Journal" || item.Kind != KindProgram || item.Channel.Name != "FR: Une ᴴᴰ" {
		t.Errorf("programme by id: %+v %v", item, err)
	}
	// A user without Live TV reaches none of it.
	member, err := e.users.UpdateUser(t.Context(), e.member.ID, accounts.UserChanges{LiveTv: new(false)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if programs, _ := e.service.Programs(t.Context(), member, now, now.Add(time.Second)); len(programs) != 0 {
		t.Errorf("programmes of a user without Live TV: %q", programTitles(programs))
	}
}

// Guides are fetched again every 12 hours; a failed fetch keeps the last
// programmes and tells why it failed.
func TestXMLTVGuidesAreRefreshed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := &clock{now: time.Now().UTC().Truncate(time.Minute)}
	e.service.SetClock(at.Now)
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	first := `<tv><channel id="1"><display-name>One</display-name></channel>` + programme("1", at.Now().Add(-time.Hour), at.Now().Add(24*time.Hour), "First") + `</tv>`
	guide := newGuideServer(t, first)
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	airing := func() []string {
		t.Helper()
		now := at.Now()
		programs, err := e.service.Programs(t.Context(), e.member, now, now.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return programTitles(programs)
	}
	if err := e.service.RefreshGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if got := airing(); !slices.Equal(got, []string{"One: First"}) || guide.downloads.Load() != 1 {
		t.Fatalf("first fetch: %q after %d downloads", got, guide.downloads.Load())
	}

	guide.set(strings.Replace(first, "First", "Second", 1), 0)
	at.advance(11 * time.Hour)
	if err := e.service.RefreshGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if guide.downloads.Load() != 1 {
		t.Errorf("a guide fetched 11 hours ago was fetched again")
	}
	at.advance(time.Hour)
	if err := e.service.RefreshGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	at.advance(-12 * time.Hour)
	if got := airing(); !slices.Equal(got, []string{"One: Second"}) || guide.downloads.Load() != 2 {
		t.Errorf("after 12 hours: %q after %d downloads", got, guide.downloads.Load())
	}
	// Run by hand, every guide is fetched, due or not.
	if err := e.service.RefreshGuides(t.Context(), true); err != nil || guide.downloads.Load() != 3 {
		t.Errorf("by hand: %v after %d downloads", err, guide.downloads.Load())
	}
	fetched := e.guideOf(addons.Shared(), key).FetchedAt

	// The button fetches at once, due or not.
	mappings := e.service.guideMapChanges.Load()
	guide.set("", http.StatusInternalServerError)
	if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	status := e.guideOf(addons.Shared(), key)
	if status.Error != "unreachable" || !status.FetchedAt.Equal(*fetched) || !status.CheckedAt.Equal(at.Now()) {
		t.Errorf("failed fetch: %+v", status)
	}
	if got := airing(); !slices.Equal(got, []string{"One: Second"}) {
		t.Errorf("programmes after a failed fetch: %q", got)
	}
	for body, code := range map[string]string{"<html>Sign in</html>": "malformed", "<tv></tv>": "empty"} {
		guide.set(body, 0)
		if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
			t.Fatal(err)
		}
		if status := e.guideOf(addons.Shared(), key); status.Error != code {
			t.Errorf("%s: error %q, want %q", body, status.Error, code)
		}
	}
	if got := airing(); !slices.Equal(got, []string{"One: Second"}) {
		t.Errorf("programmes after an empty guide: %q", got)
	}
	if e.service.guideMapChanges.Load() != mappings {
		t.Error("failed downloads unnecessarily rebuilt channel mappings")
	}
}

// A valid guide without programmes, such as <tv/>, does not replace a
// guide that had some: the last one stays, and the fetch fails as empty,
// told in the guide's error and tried again sooner. A guide that never
// had programmes is fetched empty without failing, and a guide with
// programmes again replaces the last one and clears the error.
func TestAnEmptyGuideKeepsTheLastOne(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := &clock{now: time.Now().UTC().Truncate(time.Minute)}
	e.service.SetClock(at.Now)
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	channel := `<channel id="1"><display-name>One</display-name></channel>`
	guide := newGuideServer(t, "<tv/>")
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	airing := func() []string {
		t.Helper()
		now := at.Now()
		programs, err := e.service.Programs(t.Context(), e.member, now, now.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return programTitles(programs)
	}
	refresh := func(body string) guideStatus {
		t.Helper()
		guide.set(body, 0)
		if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
			t.Fatal(err)
		}
		return e.guideOf(addons.Shared(), key)
	}
	if status := refresh("<tv/>"); status.Error != "" || status.FetchedAt == nil {
		t.Fatalf("a guide that never had programmes, fetched empty: %+v", status)
	}
	full := `<tv>` + channel + programme("1", at.Now().Add(-time.Hour), at.Now().Add(time.Hour), "First") + `</tv>`
	if status := refresh(full); status.Error != "" || status.Programmes != 1 || !slices.Equal(airing(), []string{"One: First"}) {
		t.Fatalf("first guide: %+v, %q", status, airing())
	}
	fetched := e.guideOf(addons.Shared(), key).FetchedAt
	for _, empty := range []string{"<tv/>", `<tv>` + channel + `</tv>`,
		`<tv>` + channel + programme("1", at.Now().Add(-time.Hour), at.Now(), "Just ended") + `</tv>`,
		`<tv>` + channel + programme("1", at.Now().Add(-72*time.Hour), at.Now().Add(-71*time.Hour), "Long gone") + `</tv>`} {
		at.advance(time.Minute)
		status := refresh(empty)
		if status.Error != "empty" || status.Programmes != 1 || !status.FetchedAt.Equal(*fetched) || !status.CheckedAt.Equal(at.Now()) {
			t.Errorf("%s: %+v", empty, status)
		}
		if retry := status.RetryAt; retry == nil || !retry.After(at.Now()) {
			t.Errorf("%s: tried again at %v", empty, retry)
		}
		if got := airing(); !slices.Equal(got, []string{"One: First"}) {
			t.Errorf("%s: programmes %q", empty, got)
		}
	}
	second := strings.Replace(full, "First", "Second", 1)
	if status := refresh(second); status.Error != "" || !slices.Equal(airing(), []string{"One: Second"}) {
		t.Errorf("a guide with programmes again: %+v, %q", status, airing())
	}
}

// A short guide gets a chance to extend its listings before the last
// programme ends. A longer guide in the same catalog keeps its own time.
func TestShortGuideRefreshesBeforeItRunsOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	base := time.Now().UTC().Truncate(time.Hour)
	at := &clock{now: base}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 12 })
	key := e.tvCatalog(scope, stremio.Meta{ID: "one", Type: "tv", Name: "One"})
	listings := func(name string, end time.Time) string {
		return "<tv>" + programme("one", base, end, name) + "</tv>"
	}
	short := newGuideServer(t, listings("First", base.Add(time.Hour)))
	long := newGuideServer(t, listings("Second", base.Add(24*time.Hour)))
	if _, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: short.url}, {URL: long.url}}); err != nil {
		t.Fatal(err)
	}
	short.set(listings("Extended", base.Add(16*time.Hour)), 0)
	for _, step := range []struct {
		after time.Duration
		want  int32
	}{{45 * time.Minute, 1}, {5 * time.Minute, 2}, {time.Hour, 2}} {
		at.advance(step.after)
		if err := e.service.RefreshGuides(ctx, false); err != nil {
			t.Fatal(err)
		}
		if a, b := short.downloads.Load(), long.downloads.Load(); a != step.want || b != 1 {
			t.Errorf("at %v: downloads %d and %d, want %d and 1", at.Now().Sub(base), a, b, step.want)
		}
	}
	got, err := e.service.Programs(ctx, e.member, at.Now(), at.Now().Add(time.Hour))
	if err != nil || !slices.Equal(programTitles(got), []string{"One: Extended"}) {
		t.Fatalf("after the first hour: %v, %v", programTitles(got), err)
	}
}

// A provider can publish a week for some channels but only an hour for
// another. Check the mapped schedules, ignoring short unrelated listings.
func TestGuideRefreshFollowsMappedChannels(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	base := time.Now().UTC().Truncate(time.Hour)
	at := &clock{now: base}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 12 })
	key := e.tvCatalog(scope, stremio.Meta{ID: "one", Type: "tv", Name: "One"}, stremio.Meta{ID: "two", Type: "tv", Name: "Two"})
	listings := func(end time.Time) string {
		return "<tv>" + programme("one", base, base.Add(24*time.Hour), "Long") +
			programme("two", base.Add(20*time.Minute), end, "Next") +
			programme("two", base, base.Add(20*time.Minute), "First") +
			programme("unused", base, base.Add(35*time.Minute), "Other") + "</tv>"
	}
	guide := newGuideServer(t, listings(base.Add(time.Hour)))
	info, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil || info.Mapped != 2 {
		t.Fatalf("mapped %d: %v", info.Mapped, err)
	}
	guide.set(listings(base.Add(24*time.Hour)), 0)
	for _, step := range []struct {
		after time.Duration
		want  int32
	}{{45 * time.Minute, 1}, {5 * time.Minute, 2}, {time.Hour, 2}} {
		at.advance(step.after)
		if err := e.service.RefreshGuides(ctx, false); err != nil {
			t.Fatal(err)
		}
		if n := guide.downloads.Load(); n != step.want {
			t.Errorf("at %v: downloads %d, want %d", at.Now().Sub(base), n, step.want)
		}
	}
	got, err := e.service.GuideCoverage(ctx, scope, key, e.member)
	if err != nil || got.OnGuide != 2 {
		t.Fatalf("after the first hour: %+v, %v", got, err)
	}
}

// After a short guide runs out, there need not be a download due for
// the same channel in another guide to be on air. A manual mapping and
// an unrelated channel with the same name must both stay put.
func TestExpiredGuideUsesTheSameXMLTVChannel(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	base := time.Now().UTC().Truncate(time.Hour)
	at := &clock{now: base}
	e.service.SetClock(at.Now)
	key := e.tvCatalog(scope, stremio.Meta{ID: "one", Type: "tv", Name: "One"},
		stremio.Meta{ID: "two", Type: "tv", Name: "Two"}, stremio.Meta{ID: "three", Type: "tv", Name: "Three"})
	listings := func(name string, end time.Time) string {
		return "<tv>" + programme("one", base, end, name) + programme("two", base, end, name) +
			programme("three", base, end, name) + "</tv>"
	}
	first := newGuideServer(t, listings("First", base.Add(time.Hour)))
	later := base.Add(24 * time.Hour)
	second := newGuideServer(t, `<tv><channel id="other"><display-name>Three</display-name></channel>`+
		programme("one", base, later, "Second")+programme("two", base, later, "Manual")+
		programme("other", base, later, "Unrelated")+"</tv>")
	third := newGuideServer(t, "<tv>"+programme("one", base, later, "Third")+"</tv>")
	info, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: first.url}, {URL: second.url}, {URL: third.url}})
	if err != nil || len(info.Guides) != 3 || info.Mapped != 3 {
		t.Fatalf("guides %d, mapped %d: %v", len(info.Guides), info.Mapped, err)
	}
	if _, err = e.service.SetMapping(ctx, scope, key, itemID(channelKey("two")), &info.Guides[0].ID, new("two")); err != nil {
		t.Fatal(err)
	}
	check := func(want ...string) {
		t.Helper()
		now := at.Now()
		grid, err := e.service.Programs(ctx, e.member, now, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		airing, err := e.service.Guide(ctx, e.member, GuideQuery{From: now, To: now.Add(time.Second), ByChannel: true, Limit: 12})
		if err != nil {
			t.Fatal(err)
		}
		for name, titles := range map[string][]string{"grid": programTitles(grid), "on now": programTitles(airing)} {
			slices.Sort(titles)
			if !slices.Equal(titles, want) {
				t.Errorf("%s at %s: %v, want %v", name, now.Sub(base), titles, want)
			}
		}
	}
	check("One: First", "Three: First", "Two: First")
	checkSwitch := func() {
		t.Helper()
		// Both listings start at the same time. The current one must
		// keep its identifier through the scheduled mapping change.
		id := itemID(programKey("one", base.Format(time.RFC3339)))
		items, err := e.service.Guide(ctx, e.member, GuideQuery{From: base, To: later, Channels: []accounts.ID{itemID(channelKey("one"))}})
		if err != nil || len(items) != 1 || items[0].Name != "Second" || items[0].ID != id || !items[0].EndDate.Equal(later) {
			t.Fatalf("switching guide: %q, %v", programTitles(items), err)
		}
		e.service.programRefs.Delete(id)
		p, err := e.service.Item(ctx, e.member, id)
		if err != nil || p.Name != "Second" || !p.StartDate.Equal(base) || !p.EndDate.Equal(later) {
			t.Fatalf("opening the current programme by ID: %q, %v", p.Name, err)
		}
	}
	for i := 1; i <= 25; i++ {
		at.advance(GuideCheck)
		if i == 12 {
			// Even if loading channels takes longer than the one-second
			// window, On Now and the channel list use the request's instant.
			now := at.Now()
			at.advance(2 * time.Second)
			for _, byChannel := range []bool{false, true} {
				q := GuideQuery{Now: now, From: now, To: now.Add(time.Second), ByChannel: byChannel, Limit: 12}
				items, err := e.service.Guide(ctx, e.member, q)
				if err != nil || len(items) != 1 || items[0].Name != "Second" {
					t.Errorf("delayed listing by channel %t: %v, %v", byChannel, programTitles(items), err)
				}
				// An explicitly past window must not borrow a current show.
				q.Now = time.Time{}
				if past, err := e.service.Guide(ctx, e.member, q); err != nil || len(past) != 0 {
					t.Errorf("past listing: %v, %v", programTitles(past), err)
				}
			}
			// A viewer can open Home before the next scheduled check.
			report, err := e.service.GuideCoverage(ctx, scope, key, e.member)
			if err != nil || report.Mapped != 3 || report.OnGuide != 0 || report.OnOtherGuide != 1 ||
				report.NoNext != 2 || report.GapBeforeNext != 0 || report.ManualGaps != 1 || report.ManualMissingIDs != 0 {
				t.Fatalf("coverage at the end of the guide: %+v, %v", report, err)
			}
			// Only the two holes still visible after fallback need attention.
			// A manual mapping remains selectable, in catalog order.
			total, page, err := e.service.Mappings(ctx, scope, key, "missing", "", 1, 1)
			if err != nil || total != 2 || len(page) != 1 || page[0].Name != "Three" {
				t.Fatalf("missing page: %d %v %v", total, page, err)
			}
			total, page, err = e.service.Mappings(ctx, scope, key, "missing", "tWo", 0, 1)
			if err != nil || total != 1 || len(page) != 1 || page[0].Name != "Two" || !page[0].Mapping.Manual {
				t.Fatalf("manual gap: %d %v %v", total, page, err)
			}
			check("One: Second")
			checkSwitch()
		}
		if err := e.service.RefreshGuides(ctx, false); err != nil {
			t.Fatal(err)
		}
		switch i {
		case 11:
			check("One: First", "Three: First", "Two: First")
		case 12, 13, 25:
			check("One: Second")
			checkSwitch()
		}
	}
	if second.downloads.Load() != 1 || third.downloads.Load() != 1 {
		t.Error("switching guides downloaded the other guides again")
	}
	first.set(listings("Restored", later), 0)
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	check("One: Restored", "Three: Restored", "Two: Restored")
}

// Guides are due again after the hours the settings give.
func TestGuidesFollowTheRefreshSetting(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := &clock{now: time.Now().UTC().Truncate(time.Minute)}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 2 })
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	guide := newGuideServer(t, `<tv><channel id="1"><display-name>One</display-name></channel></tv>`)
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		after     time.Duration
		downloads int32
	}{{0, 1}, {119 * time.Minute, 1}, {time.Minute, 2}} {
		at.advance(step.after)
		if err := e.service.RefreshGuides(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if got := guide.downloads.Load(); got != step.downloads {
			t.Errorf("after %v more: %d downloads, want %d", step.after, got, step.downloads)
		}
	}
}

// A guide whose server asks to slow down is tried again after 5 minutes,
// then 15, then hourly, not at the next refresh, and tells it was rate
// limited; a success clears it.
func TestRateLimitedGuidesAreTriedAgainSooner(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := &clock{now: time.Now().UTC().Truncate(time.Minute)}
	e.service.SetClock(at.Now)
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	guide := newGuideServer(t, `<tv><channel id="1"><display-name>One</display-name></channel></tv>`)
	guide.set("", http.StatusTooManyRequests)
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		after     time.Duration
		downloads int32
	}{{0, 1}, {4 * time.Minute, 1}, {time.Minute, 2}, {14 * time.Minute, 2}, {time.Minute, 3}, {59 * time.Minute, 3}, {time.Minute, 4}} {
		at.advance(step.after)
		if err := e.service.RefreshGuides(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if got := guide.downloads.Load(); got != step.downloads {
			t.Fatalf("after %v more: %d downloads, want %d", step.after, got, step.downloads)
		}
	}
	status := e.guideOf(addons.Shared(), key)
	if next := status.RetryAt; status.Error != guideRateLimited || status.Failures != 4 || next == nil || !next.Equal(at.Now().Add(time.Hour)) {
		t.Errorf("a rate-limited guide: %q, failures %d, next try %v", status.Error, status.Failures, next)
	}
	guide.set(`<tv><channel id="1"><display-name>One</display-name></channel></tv>`, 0)
	at.advance(time.Hour)
	if err := e.service.RefreshGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	status = e.guideOf(addons.Shared(), key)
	if status.Error != "" || status.Failures != 0 || status.RetryAt != nil {
		t.Errorf("after a success: %q, failures %d, retry %v", status.Error, status.Failures, status.RetryAt)
	}
}

// A guide published as a ZIP archive is spooled in the cache folder while
// it is read, then removed, after a success as after a failure.
func TestXMLTVGuidesInZIPArchives(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	dir := filepath.Join(t.TempDir(), "guides")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "guide-123456.zip"), []byte("left by a crash"), 0o600)
	if err := e.service.SpoolGuidesIn(dir); err != nil {
		t.Fatal(err)
	}
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	w, _ := writer.Create("epg.xml")
	_, _ = io.WriteString(w, `<tv><channel id="1"><display-name>One</display-name></channel>`+
		programme("1", now.Add(-time.Hour), now.Add(time.Hour), "Zipped")+`</tv>`)
	_ = writer.Close()
	var body atomic.Pointer[[]byte]
	body.Store(new(archive.Bytes()))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(*body.Load()) }))
	t.Cleanup(server.Close)
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, server.URL+"/epg"); err != nil {
		t.Fatal(err)
	}
	empty := func(when string) {
		t.Helper()
		if left, err := os.ReadDir(dir); err != nil || len(left) != 1 || left[0].Name() != workfolder.Marker {
			t.Errorf("%s: left in the cache folder: %v %v", when, left, err)
		}
	}
	empty("before")
	if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	empty("after a success")
	programs, err := e.service.Programs(t.Context(), e.member, now, now.Add(time.Second))
	if err != nil || !slices.Equal(programTitles(programs), []string{"One: Zipped"}) {
		t.Errorf("programmes of a zipped guide: %q %v", programTitles(programs), err)
	}
	body.Store(new(archive.Bytes()[:archive.Len()/2]))
	if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	if status := e.guideOf(addons.Shared(), key); status.Error != "malformed" {
		t.Errorf("truncated archive: %+v", status)
	}
	empty("after a failure")
}

// Saving the libraries keeps the guides of those kept; a new address, or
// none, forgets the programmes of the previous one.
func TestGuidesFollowTheirCatalog(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	guide := newGuideServer(t, `<tv><channel id="1"><display-name>One</display-name></channel>`+
		programme("1", now.Add(-time.Hour), now.Add(time.Hour), "News")+`</tv>`)
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	if _, err := e.addons.SetLibraries(t.Context(), addons.Shared(), []addons.LibraryChoice{{AddonID: key.AddonID, CatalogType: "tv", CatalogID: "channels"}}); err != nil {
		t.Fatal(err)
	}
	if status := e.guideOf(addons.Shared(), key); status.URL != guide.url || status.Matched != 1 {
		t.Errorf("guide after saving the libraries: %+v", status)
	}
	if programs, _ := e.service.Programs(t.Context(), e.member, now, now.Add(time.Second)); len(programs) != 1 {
		t.Errorf("programmes after saving the libraries: %q", programTitles(programs))
	}
	for _, bad := range []string{"ftp://guide.example/a.xml", "guide.xml", "https://", "https://x/" + strings.Repeat("a", 4096)} {
		if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, bad); err != addons.ErrInvalidGuideURL {
			t.Errorf("%.30q: %v", bad, err)
		}
	}
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), addons.LibraryKey{AddonID: key.AddonID, CatalogType: "movie", CatalogID: "channels"}, guide.url); err != addons.ErrInvalidLibrary {
		t.Errorf("a guide for another catalog: %v", err)
	}
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, ""); err != nil {
		t.Fatal(err)
	}
	if programs, _ := e.service.Programs(t.Context(), e.member, now, now.Add(time.Second)); len(programs) != 0 {
		t.Errorf("programmes of a removed guide: %q", programTitles(programs))
	}
	if status := e.guideOf(addons.Shared(), key); status != (guideStatus{}) {
		t.Errorf("status of a removed guide: %+v", status)
	}
}

// A user's own guide, like their addons, may only reach public addresses
// unless they are an administrator.
func TestUsersGuidesStayOnPublicAddresses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	body := `<tv><channel id="1"><display-name>One</display-name></channel>` + programme("1", now.Add(-time.Hour), now.Add(time.Hour), "News") + `</tv>`
	for _, user := range []accounts.User{e.member, e.admin} {
		scope := addons.Personal(user.ID)
		channels := []stremio.Meta{{ID: "tv:one", Type: "tv", Name: "One"}}
		key := e.tvCatalog(scope, channels...)
		// The test addon is on this machine too: its channels are listed
		// already.
		e.service.pages.Put(pageKey{addon: key.AddonID, catalogType: "tv", catalogID: "channels"}, fetched[[]stremio.Meta]{channels, now})
		guide := newGuideServer(t, body)
		if _, err := e.addons.SetGuide(t.Context(), scope, key, guide.url); err != nil {
			t.Fatal(err)
		}
		if err := e.service.RefreshGuide(t.Context(), scope, key); err != nil {
			t.Fatal(err)
		}
		want := "private_network"
		if user.IsAdministrator {
			want = ""
		}
		if status := e.guideOf(scope, key); status.Error != want {
			t.Errorf("%s: %+v, want error %q", user.Name, status, want)
		}
	}
	// One's own catalog is not another scope's.
	key := e.tvCatalog(addons.Personal(e.admin.ID), stremio.Meta{ID: "tv:x", Type: "tv", Name: "X"})
	if _, err := e.addons.SetGuide(t.Context(), addons.Personal(e.member.ID), key, "https://guide.example/x.xml"); err != addons.ErrInvalidLibrary {
		t.Errorf("a guide set on another user's catalog: %v", err)
	}
}

// A second failure has a longer wait than a first failure, even when both
// providers answered the same catalog at the same time.
func TestGuidesRetryIndependently(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := &clock{now: time.Now().UTC().Truncate(time.Minute)}
	e.service.SetClock(at.Now)
	ctx, scope := t.Context(), addons.Shared()
	key := e.tvCatalog(scope)
	first, second := newGuideServer(t, ""), newGuideServer(t, "")
	first.set("", http.StatusServiceUnavailable)
	second.set("", http.StatusServiceUnavailable)
	if _, err := e.addons.SetGuide(ctx, scope, key, first.url); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	if _, err := e.addons.SetGuides(ctx, scope, key, []addons.GuideAddress{{URL: first.url}, {URL: second.url}}); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	second.set("<tv/>", 0)
	for _, step := range []struct {
		after         time.Duration
		first, second int32
	}{{5 * time.Minute, 2, 2}, {9 * time.Minute, 2, 2}, {time.Minute, 3, 2}} {
		at.advance(step.after)
		if err := e.service.RefreshGuides(ctx, false); err != nil {
			t.Fatal(err)
		}
		if a, b := first.downloads.Load(), second.downloads.Load(); a != step.first || b != step.second {
			t.Fatalf("after %v more: downloads %d and %d, want %d and %d", step.after, a, b, step.first, step.second)
		}
	}
}

// A scheduled run may still be fetching an earlier catalog when an
// administrator updates this one. Its old work list must never delete
// the new programmes, even when the provider has since gone offline.
func TestQueuedGuideKeepsNewerDownload(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	key := e.tvCatalog(scope, stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	guide := newGuideServer(t, `<tv><channel id="1"><display-name>One</display-name></channel>`+
		programme("1", now.Add(-time.Hour), now.Add(time.Hour), "News")+"</tv>")
	if _, err := e.addons.SetGuide(ctx, scope, key, guide.url); err != nil {
		t.Fatal(err)
	}
	queued, err := e.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	guide.set("", http.StatusServiceUnavailable)
	if err := e.service.refreshCatalog(ctx, queued, queued.Guides, false); err != nil {
		t.Fatal(err)
	}
	programs, err := e.service.Programs(ctx, e.member, now, now.Add(time.Minute))
	if err != nil || !slices.Equal(programTitles(programs), []string{"One: News"}) || guide.downloads.Load() != 1 {
		t.Errorf("programmes %q after %d downloads: %v", programTitles(programs), guide.downloads.Load(), err)
	}
}

func TestGuideRetryStartsWithTheRefusal(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := &clock{now: time.Now().UTC().Truncate(time.Minute)}
	e.service.SetClock(at.Now)
	ctx, scope := t.Context(), addons.Shared()
	key := e.tvCatalog(scope)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		at.advance(20 * time.Second)
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(server.Close)
	if _, err := e.addons.SetGuide(ctx, scope, key, server.URL); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	status := e.guideOf(scope, key)
	if next := status.RetryAt; next == nil || !next.Equal(at.Now().Add(time.Hour)) {
		t.Errorf("refused at %v, retry %v", at.Now(), next)
	}
}

// Removing a catalog while the scheduler works through an earlier
// provider must not stop downloads of the remaining catalogs.
func TestQueuedGuideSkipsARemovedCatalog(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	key := e.tvCatalog(scope)
	guide := newGuideServer(t, "<tv/>")
	if _, err := e.addons.SetGuide(ctx, scope, key, guide.url); err != nil {
		t.Fatal(err)
	}
	queued, err := e.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.addons.Remove(ctx, scope, key.AddonID); err != nil {
		t.Fatal(err)
	}
	if err := e.service.refreshCatalog(ctx, queued, queued.Guides, false); err != nil || guide.downloads.Load() != 0 {
		t.Errorf("removed provider: %v, %d downloads", err, guide.downloads.Load())
	}
}

// Saving a replacement guide deletes the old ID. Even a download
// already sending its programmes cannot put the old guide back.
func TestGuideRemovedDuringDownload(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	key := e.tvCatalog(scope)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := e.addons.SetGuide(ctx, scope, key, ""); err != nil {
			t.Error(err)
		}
		now := time.Now()
		_, _ = io.WriteString(w, "<tv>"+programme("1", now.Add(-time.Hour), now.Add(time.Hour), "News")+"</tv>")
	}))
	t.Cleanup(server.Close)
	if _, err := e.addons.SetGuide(ctx, scope, key, server.URL); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuides(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n := e.count("SELECT count(*) FROM live_guide_programmes"); n != 0 {
		t.Errorf("the deleted guide left %d programmes", n)
	}
}

func TestGuideRefreshHonorsIntervalAndRetryAfter(t *testing.T) {
	t.Parallel()
	now := time.Now()
	download := guideDownload{until: now.Add(3 * time.Hour)}
	g := addons.Guide{CheckedAt: &now, RetryAt: download.refreshAt(now, 12)}
	check := func(hours int, wait time.Duration) {
		t.Helper()
		if next := g.NextFetch(hours); next == nil || !next.Equal(now.Add(wait)) {
			t.Errorf("refresh in %v, got %v", wait, next)
		}
	}
	check(12, 3*time.Hour-2*GuideCheck)
	check(1, time.Hour)
	if download.refreshAt(now, 1) != nil {
		t.Error("a full schedule stored a retry later than the normal fetch")
	}
	g.Failures = 1
	check(1, 3*time.Hour-2*GuideCheck)
	g.Failures = 0
	download.until = now.Add(time.Minute)
	g.RetryAt = download.refreshAt(now, 12)
	check(12, 30*time.Minute)
	download.until = now
	g.RetryAt = download.refreshAt(now, 12)
	check(12, 12*time.Hour)
}

func TestGuideGapKeepsUpcomingProgrammes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	base := time.Now().UTC().Truncate(time.Hour)
	e.service.SetClock(func() time.Time { return base })
	key := e.tvCatalog(scope, stremio.Meta{ID: "one", Type: "tv", Name: "One"})
	end := base.Add(2 * time.Hour)
	first := newGuideServer(t, "<tv>"+programme("one", base.Add(time.Hour), end, "Next")+"</tv>")
	second := newGuideServer(t, "<tv>"+programme("one", base, end, "Other")+"</tv>")
	if _, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: first.url}, {URL: second.url}}); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuides(ctx, false); err != nil {
		t.Fatal(err)
	}
	items, err := e.service.Programs(ctx, e.member, base, end)
	if err != nil || !slices.Equal(programTitles(items), []string{"One: Other", "One: Next"}) ||
		!items[0].EndDate.Equal(*items[1].StartDate) || !items[1].EndDate.Equal(end) {
		t.Fatalf("future schedule replaced: %v, %v", programTitles(items), err)
	}
}

func TestGuideCoverageFollowsTheClockWithoutRefreshing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	base := time.Now().UTC().Truncate(time.Hour)
	at := &clock{now: base}
	e.service.SetClock(at.Now)
	key := e.tvCatalog(scope, stremio.Meta{ID: "one", Type: "tv", Name: "One"})
	guide := newGuideServer(t, "<tv>"+programme("one", base.Add(time.Hour), base.Add(2*time.Hour), "Next")+"</tv>")
	if _, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ current, gap, expired int }{{0, 1, 0}, {1, 0, 0}, {0, 0, 1}} {
		c, err := e.service.GuideCoverage(ctx, scope, key, e.member)
		if err != nil || c.Profile == nil || *c.Profile != (GuideProfile{Channels: 1, Mapped: 1, OnNow: step.current}) ||
			c.OnGuide != step.current || c.GapBeforeNext != step.gap || c.NoNext != step.expired ||
			c.Mapped != 1 || c.OnOtherGuide != 0 || c.ManualGaps != 0 || c.ReplayGaps != 0 {
			t.Fatalf("at %v: %+v, %v", at.Now(), c, err)
		}
		total, page, err := e.service.Mappings(ctx, scope, key, "missing", "", 0, 100)
		if err != nil || total != step.gap+step.expired || len(page) != total {
			t.Fatalf("missing at %v: %d %v %v", at.Now(), total, page, err)
		}
		at.advance(time.Hour)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("one")), nil, nil); err != nil {
		t.Fatal(err)
	}
	if total, _, err := e.service.Mappings(ctx, scope, key, "missing", "", 0, 100); err != nil || total != 0 {
		t.Fatalf("explicit no guide counted as missing: %d, %v", total, err)
	}
	c, err := e.service.GuideCoverage(ctx, scope, key, e.member)
	if err != nil || c.Manual != 1 || c.Mapped != 0 || c.ManualGaps != 0 || c.NoNext != 0 || guide.downloads.Load() != 1 {
		t.Fatalf("explicit no guide: %+v, %v, downloads %d", c, err, guide.downloads.Load())
	}
}

// The other guide lists one long show over a break between two shows on
// the preferred guide. Only the gap is available, even if the request
// does not include either neighbour. No download or remap is needed.
func TestGuideFillsOnlyTheCurrentGap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	base := time.Now().UTC().Truncate(time.Hour)
	at := &clock{now: base}
	e.service.SetClock(at.Now)
	key := e.tvCatalog(scope, stremio.Meta{ID: "one", Type: "tv", Name: "One"})
	next := base.Add(20 * time.Minute)
	last := base.Add(2 * time.Hour)
	first := newGuideServer(t, "<tv>"+programme("one", base.Add(-time.Hour), base, "Before")+
		programme("one", next, last, "Next")+"</tv>")
	other := newGuideServer(t, "<tv>"+programme("one", base.Add(-time.Hour), last, "Backup")+"</tv>")
	info, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: first.url}, {URL: other.url}})
	if err != nil {
		t.Fatal(err)
	}
	list := func(q GuideQuery, want ...string) []Item {
		t.Helper()
		items, err := e.service.Guide(ctx, e.member, q)
		if err != nil || !slices.Equal(programTitles(items), want) {
			t.Fatalf("got %q, %v, want %q", programTitles(items), err, want)
		}
		return items
	}
	all := GuideQuery{From: base.Add(-time.Hour), To: last}
	grid := list(all, "One: Before", "One: Backup", "One: Next")
	onNow := GuideQuery{From: base, To: base.Add(time.Second), ByChannel: true, Limit: 1, OneTwin: true}
	current := list(onNow, "One: Backup")[0]
	if current.ID != grid[1].ID || !current.StartDate.Equal(base) || !current.EndDate.Equal(next) || current.Runtime != next.Sub(base) {
		t.Fatal("the current show must occupy the same gap in the grid and on Home")
	}
	for _, cold := range []bool{false, true} {
		if cold {
			e.service.programRefs.Delete(current.ID)
		}
		p, err := e.service.Item(ctx, e.member, current.ID)
		if err != nil || p.Name != current.Name || !p.StartDate.Equal(base) || !p.EndDate.Equal(next) {
			t.Fatalf("opened by ID (cold %t): %q, %v", cold, p.Name, err)
		}
	}
	list(GuideQuery{From: base, To: last, Limit: 1}, "One: Backup")
	list(GuideQuery{From: next, To: last}, "One: Next")
	list(GuideQuery{From: all.From, To: base}, "One: Before")
	at.advance(next.Sub(base))
	list(GuideQuery{From: next, To: next.Add(time.Second)}, "One: Next")
	list(all, "One: Before", "One: Next")
	list(GuideQuery{From: next, To: last, Keep: func(p Item) bool { return p.Name == "Backup" }})
	mapping, err := e.service.catalogMaps(ctx, key)
	if err != nil || len(mapping) != 1 || mapping[current.Channel.ID].guide == nil || *mapping[current.Channel.ID].guide != info.Guides[0].ID ||
		first.downloads.Load() != 1 || other.downloads.Load() != 1 {
		t.Fatalf("reading the guide changed a mapping or downloaded a guide: %v", err)
	}
}

// The first two results on a page can both be superseded by one long
// show. The page must still include the next channel's programme.
func TestGuideGapAcrossAPage(t *testing.T) {
	t.Parallel()
	g := newIndexedGuide(t, "")
	ctx, now := t.Context(), g.now
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	next, last := now.Add(2*time.Hour), now.Add(3*time.Hour)
	g.download(t, programme("one", start, now, "First")+programme("one", now, end, "Second")+programme("two", next, last, "Next"))
	other := newGuideServer(t, g.xmltv(programme("one", start, last, "Long")))
	if _, err := g.service.SetCatalogGuides(ctx, addons.Shared(), g.key, []addons.GuideAddress{{URL: g.guide.url}, {URL: other.url}}); err != nil {
		t.Fatal(err)
	}
	g.service.SetClock(func() time.Time { return end })
	for _, limit := range []int{0, 1, 2} {
		items, err := g.service.Guide(ctx, g.member, GuideQuery{From: start, To: last, Limit: limit})
		want := []string{"Index One: Long", "Index Two: Next"}
		if limit > 0 {
			want = want[:limit]
		}
		if err != nil || !slices.Equal(programTitles(items), want) {
			t.Fatalf("limit %d: %q, %v, want %q", limit, programTitles(items), err, want)
		}
		p, err := g.service.Item(ctx, g.member, items[0].ID)
		if err != nil || p.Name != "Long" {
			t.Errorf("limit %d opened %q, %v", limit, p.Name, err)
		}
	}
}

// Several channels losing their listings at once take one extra query.
// A complete schedule and a request outside the current slot take none.
func TestGuideGapReadsOnlyMissingChannels(t *testing.T) {
	t.Parallel()
	g := newIndexedGuide(t, "")
	ctx, scope := t.Context(), addons.Shared()
	now := g.now
	schedule := func(title string, end time.Time) string {
		return programme("one", now.Add(-time.Hour), end, title) + programme("two", now.Add(-time.Hour), end, title)
	}
	g.download(t, schedule("First", now.Add(time.Hour)))
	other := newGuideServer(t, g.xmltv(schedule("Other", now.Add(3*time.Hour))))
	if _, err := g.service.SetCatalogGuides(ctx, scope, g.key, []addons.GuideAddress{{URL: g.guide.url}, {URL: other.url}}); err != nil {
		t.Fatal(err)
	}
	at := &clock{now: now}
	g.service.SetClock(at.Now)
	check := func(from time.Time, gaps int, title string) {
		t.Helper()
		var items []Item
		var err error
		seen := g.traced.run(func() { items, err = g.service.Programs(ctx, g.member, from, from.Add(time.Second)) })
		if err != nil || len(items) != 2 || items[0].Name != title || items[1].Name != title {
			t.Fatalf("programmes: %q, %v", programTitles(items), err)
		}
		if _, reads, _ := lookups(seen); reads != 1+gaps {
			t.Fatalf("read programmes %d times, want %d", reads, 1+gaps)
		}
	}
	if _, err := g.service.Programs(ctx, g.member, now, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	check(now, 0, "First")
	at.advance(time.Hour)
	check(at.Now(), 1, "Other")
	check(now, 0, "First")
}
