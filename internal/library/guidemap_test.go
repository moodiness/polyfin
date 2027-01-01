package library

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// mappingsOf tells each channel of a catalog's mapping, as
// "Name=guide position:guide channel", "*" marking a manual one.
func (e env) mappingsOf(key addons.LibraryKey, guides []addons.Guide) []string {
	e.t.Helper()
	_, mappings, err := e.service.Mappings(e.t.Context(), addons.Shared(), key, MappingAll, "", 0, 100)
	if err != nil {
		e.t.Fatal(err)
	}
	var result []string
	for _, m := range mappings {
		described := m.Name + "="
		if m.Mapping != nil && m.Mapping.Guide != nil {
			position := slices.IndexFunc(guides, func(g addons.Guide) bool { return g.ID == *m.Mapping.Guide }) + 1
			described += string(rune('0'+position)) + ":" + *m.Mapping.GuideChannel
		}
		if m.Mapping != nil && m.Mapping.Manual {
			described += "*"
		}
		result = append(result, described)
	}
	return result
}

func TestGuideMappingRecoversWithoutAnotherDownload(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	channels := []stremio.Meta{tvChannel("news", "News")}
	addon := newSectionsAddon(nil, false, map[string][]stremio.Meta{wholeLive: channels})
	addon.status[wholeLive] = 503
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, `<tv><channel id="local"><display-name>News</display-name></channel>`+
		programme("local", now.Add(-time.Hour), now.Add(time.Hour), "Local")+`</tv>`)
	other := newGuideServer(t, "")
	other.set("", 503)
	before, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}, {URL: other.url}})
	if err != nil {
		t.Fatal(err)
	}
	if g := before.Guides[0]; g.Error != GuideChannelsUnreachable || g.FetchedAt == nil || g.Programmes != 1 || g.Failures != 0 {
		t.Fatalf("guide saved while the channels were unavailable: %q, %d programmes, %d failures", g.Error, g.Programmes, g.Failures)
	}
	c, err := e.service.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.mapChannels(ctx, c, mappingPlan{mode: automapAutomatic}, channels, false); err != nil {
		t.Fatal(err)
	}
	partial, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil || partial.Guides[0].Error != GuideChannelsUnreachable {
		t.Fatalf("a partial list cleared the warning: %v", err)
	}
	addon.set(func(a *sectionsAddon) { delete(a.status, wholeLive) })
	if _, err := e.service.MarkAddonStale(ctx, key.AddonID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.Automap(withRefreshing(ctx), scope, key, AutomapUnmapped); err != nil {
		t.Fatal(err)
	}
	after, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if g := after.Guides[0]; g.Error != "" || after.Mapped != 1 || g.Generation != before.Guides[0].Generation || guide.downloads.Load() != 1 {
		t.Errorf("recovered guide: %q, %d mapped, %d downloads", g.Error, after.Mapped, guide.downloads.Load())
	}
	if g := after.Guides[1]; g.Error != guideUnreachable || g.Failures != 1 || g.RetryAt == nil ||
		before.Guides[1].RetryAt == nil || !g.RetryAt.Equal(*before.Guides[1].RetryAt) {
		t.Errorf("failed guide: %q, %d failures, next attempt %v", g.Error, g.Failures, g.RetryAt)
	}
}

func TestGuideRetriesMissingChannelsOnSchedule(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	at := &clock{now: now}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 12 })
	addon := newSectionsAddon(nil, false, map[string][]stremio.Meta{wholeLive: {tvChannel("news", "News")}})
	addon.status[wholeLive] = 503
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, `<tv><channel id="local"><display-name>News</display-name></channel>`+
		programme("local", now.Add(-time.Hour), now.Add(24*time.Hour), "Local")+`</tv>`)
	saved, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil || saved.Guides[0].Error != GuideChannelsUnreachable {
		t.Fatalf("saving the guide while the addon was down: %v", err)
	}
	check := func(after time.Duration, requests int, warning string) {
		t.Helper()
		at.advance(after)
		if err := e.service.RefreshGuides(ctx, false); err != nil {
			t.Fatal(err)
		}
		status, err := e.service.CatalogGuides(ctx, scope, key)
		if err != nil {
			t.Fatal(err)
		}
		g := status.Guides[0]
		if got := addon.asked()[wholeLive]; got != requests || g.Error != warning || warning == "" && status.Mapped != 1 {
			t.Fatalf("after %v: %d channel requests, warning %q, %d mapped", at.Now().Sub(now), got, g.Error, status.Mapped)
		}
		if g.Generation != saved.Guides[0].Generation || g.Failures != 0 || !g.CheckedAt.Equal(now) ||
			g.RetryAt != nil || guide.downloads.Load() != 1 {
			t.Fatal("retrying the channels changed the XMLTV download or its schedule")
		}
	}
	check(0, 1, GuideChannelsUnreachable)
	check(5*time.Minute, 2, GuideChannelsUnreachable)
	check(10*time.Minute, 2, GuideChannelsUnreachable)
	check(5*time.Minute, 3, GuideChannelsUnreachable)
	addon.set(func(a *sectionsAddon) { delete(a.status, wholeLive) })
	check(55*time.Minute, 3, GuideChannelsUnreachable)
	check(5*time.Minute, 4, "")
	check(2*time.Hour, 4, "")
}

func TestGuideChannelRetrySurvivesAnotherGuidesDownloadFailure(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	at := &clock{now: now}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 12 })
	addon := newSectionsAddon(nil, false, map[string][]stremio.Meta{wholeLive: {tvChannel("news", "News")}})
	addon.status[wholeLive] = 503
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, `<tv><channel id="local"><display-name>News</display-name></channel>`+
		programme("local", now.Add(-time.Hour), now.Add(24*time.Hour), "Local")+`</tv>`)
	broken := newGuideServer(t, "")
	broken.set("", 503)
	before, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}, {URL: broken.url}})
	if err != nil || before.Guides[0].Error != GuideChannelsUnreachable || before.Guides[1].Failures != 1 {
		t.Fatalf("initial guides: %v, %v", before.Guides, err)
	}
	addon.set(func(a *sectionsAddon) { delete(a.status, wholeLive) })
	at.advance(GuideCheck)
	if err := e.service.RefreshGuides(ctx, false); err != nil {
		t.Fatal(err)
	}
	after, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if g := after.Guides[0]; g.Error != "" || after.Mapped != 1 || g.Generation != before.Guides[0].Generation || guide.downloads.Load() != 1 {
		t.Errorf("saved guide: %q, %d mapped, %d downloads", g.Error, after.Mapped, guide.downloads.Load())
	}
	if g := after.Guides[1]; g.Error != guideUnreachable || g.Failures != 2 || g.RetryAt == nil || !g.RetryAt.Equal(at.Now().Add(15*time.Minute)) {
		t.Errorf("other guide: %q, %d failures, next %v", g.Error, g.Failures, g.RetryAt)
	}
}

func TestGuideRetryKeepsMatchesUntilAllSectionsReturn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Personal(e.admin.ID)
	at := &clock{now: time.Now().UTC().Truncate(time.Minute)}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours, s.CatalogRefreshMinutes = 12, 180 })
	const news, sports = wholeLive + "/genre=News", wholeLive + "/genre=Sports"
	addon := newSectionsAddon([]string{"News", "Sports"}, false, map[string][]stremio.Meta{
		news: {tvChannel("a", "One")}, sports: {tvChannel("b", "Two")},
	})
	addon.manifest.Catalogs[0].Extra[0].IsRequired = true
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, `<tv><channel id="one"><display-name>One</display-name></channel>
		<channel id="two"><display-name>Two</display-name></channel></tv>`)
	saved, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil || saved.Mapped != 2 {
		t.Fatalf("initial matches: %d, %v", saved.Mapped, err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("b")), nil, nil); err != nil {
		t.Fatal(err)
	}
	e.service.pages.DeleteFunc(func(pageKey, fetched[[]stremio.Meta]) bool { return true })
	if _, err := e.service.db.Exec(ctx, "DELETE FROM catalog_pages WHERE addon_id = $1", key.AddonID); err != nil {
		t.Fatal(err)
	}
	addon.set(func(a *sectionsAddon) { a.status[news], a.status[sports] = 503, 503 })
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	check := func(wait time.Duration, warning, automatic string) {
		t.Helper()
		at.advance(wait)
		if err := e.service.RefreshGuides(ctx, false); err != nil {
			t.Fatal(err)
		}
		report, err := e.service.CatalogGuides(ctx, scope, key)
		if err != nil || report.Guides[0].Error != warning || report.Manual != 1 || report.Mapped != 1 ||
			report.Channels != 2 || guide.downloads.Load() != 2 {
			t.Fatalf("retry after %v: %d channels, %d mapped, %d manual, %d guide downloads, %v",
				wait, report.Channels, report.Mapped, report.Manual, guide.downloads.Load(), err)
		}
		got, err := e.service.catalogMaps(ctx, key)
		if err != nil || got[itemID(channelKey(automatic))].guide == nil || !got[itemID(channelKey("b"))].manual {
			t.Fatalf("matches after %v: %v, %v", wait, got, err)
		}
	}
	addon.set(func(a *sectionsAddon) {
		clear(a.status)
		a.pages[news], a.pages[sports] = nil, nil
	})
	check(5*time.Minute, GuideChannelsUnreachable, "a")
	addon.set(func(a *sectionsAddon) {
		a.pages[news] = []stremio.Meta{tvChannel("new", "One")}
		a.status[sports] = 503
	})
	check(15*time.Minute, GuideChannelsUnreachable, "a")
	addon.set(func(a *sectionsAddon) {
		delete(a.status, sports)
		a.pages[sports] = []stremio.Meta{tvChannel("b", "Two")}
	})
	check(time.Hour, "", "new")
}

// A guide can change the XMLTV IDs of channels in a section the addon
// temporarily cannot list. The addon IDs themselves never change.
func TestGuideFollowsReturningSectionWithoutAnotherDownload(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.SetClock(func() time.Time { return now })
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 12 })
	const sports = wholeLive + "/genre=Sports"
	addon := newSectionsAddon([]string{"News", "Sports"}, false, map[string][]stremio.Meta{
		wholeLive + "/genre=News": {tvChannel("n", "News")},
		sports:                    {tvChannel("s", "Sport")},
	})
	addon.manifest.Catalogs[0].Extra[0].IsRequired = true
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	listings := func(id string) string {
		return `<tv><channel id="local"><display-name>News</display-name></channel>` +
			`<channel id="` + id + `"><display-name>Sport</display-name></channel>` +
			programme("local", now.Add(-time.Hour), now.Add(24*time.Hour), "Local") +
			programme(id, now.Add(-time.Hour), now.Add(time.Hour), "Match") + `</tv>`
	}
	guide := newGuideServer(t, listings("old"))
	saved, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil || saved.Mapped != 2 {
		t.Fatalf("initial mapping: %d, %v", saved.Mapped, err)
	}
	// Only News has a usable page while the next guide arrives.
	e.service.pages.DeleteFunc(func(pageKey, fetched[[]stremio.Meta]) bool { return true })
	if _, err := e.service.db.Exec(ctx, "DELETE FROM catalog_pages WHERE addon_id = $1 AND genre = 'Sports'", key.AddonID); err != nil {
		t.Fatal(err)
	}
	addon.set(func(a *sectionsAddon) { a.status[sports] = 503 })
	guide.set(listings("new"), 0)
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	partial, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil || partial.Channels != 2 || partial.Mapped != 2 {
		t.Errorf("while Sports is missing: %d mapped of %d, %v", partial.Mapped, partial.Channels, err)
	}
	addon.set(func(a *sectionsAddon) { delete(a.status, sports) })
	asked := addon.asked()
	coverage, err := e.service.GuideCoverage(ctx, scope, key, e.member)
	if err != nil || coverage.Profile != nil || coverage.Mapped != 2 || coverage.OnGuide != 1 || !maps.Equal(asked, addon.asked()) {
		t.Errorf("partial report: profile %+v, %d mapped, %d airing, requests %v -> %v, %v",
			coverage.Profile, coverage.Mapped, coverage.OnGuide, asked, addon.asked(), err)
	}
	programs, err := e.service.Programs(withRefreshing(ctx), e.member, now, now.Add(time.Second))
	if got := programTitles(programs); err != nil || !slices.Equal(got, []string{"News: Local", "Sport: Match"}) {
		t.Errorf("after Sports returned: %v, %v", got, err)
	}
	// The long News schedule must not hide the returning channel's
	// one-hour schedule until the next regular download.
	restored, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if next := restored.Guides[0].NextFetch(12); next == nil || !next.Equal(now.Add(50*time.Minute)) {
		t.Errorf("after Sports returned, next refresh at %v, want %v", next, now.Add(50*time.Minute))
	}
	if _, err := e.service.MarkAddonStale(ctx, key.AddonID); err != nil {
		t.Fatal(err)
	}
	asked = addon.asked()
	writes := e.service.guideMapChanges.Load()
	limited := e.member
	limited.LiveTvChannels = accounts.ChannelRule{Mode: accounts.ChannelsOnly, Channels: []string{"s"}}
	denied := e.member
	denied.LiveTv = false
	for _, step := range []struct {
		user accounts.User
		want int
	}{{e.member, 2}, {limited, 1}, {denied, 0}} {
		report, err := e.service.GuideCoverage(withRefreshing(ctx), scope, key, step.user)
		want := GuideProfile{Channels: step.want, Mapped: step.want, OnNow: step.want}
		if err != nil || report.Profile == nil || *report.Profile != want || report.Channels != 2 || report.OnGuide != 2 {
			t.Errorf("profile %+v, want %+v, whole catalog %d current of %d, %v",
				report.Profile, want, report.OnGuide, report.Channels, err)
		}
	}
	if e.service.guideMapChanges.Load() != writes {
		t.Error("reading profile coverage changed the mappings")
	}
	if guide.downloads.Load() != 2 || !maps.Equal(asked, addon.asked()) {
		t.Errorf("XMLTV downloads: %d, catalog requests: %v -> %v", guide.downloads.Load(), asked, addon.asked())
	}
}

func TestReturningChannelsUseTheGuideSavedDuringAnOutage(t *testing.T) {
	t.Parallel()
	for _, step := range []struct {
		name                  string
		mapFirst, failedRetry bool
	}{
		{name: "viewer"},
		{name: "map missing first", mapFirst: true},
		{name: "guide retry failed", mapFirst: true, failedRetry: true},
	} {
		t.Run(step.name, func(t *testing.T) {
			t.Parallel()
			checkReturningChannels(t, step.mapFirst, step.failedRetry)
		})
	}
}

func checkReturningChannels(t *testing.T, mapFirst, failedRetry bool) {
	t.Helper()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	addon := newSectionsAddon(nil, false, map[string][]stremio.Meta{wholeLive: {
		tvChannel("news", "News"), tvChannel("pinned", "Regional"), tvChannel("off", "Other"),
	}})
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	listings := func(id string) string {
		return `<tv><channel id="` + id + `"><display-name>News</display-name></channel>` +
			programme(id, now.Add(-time.Hour), now.Add(time.Hour), id) + `</tv>`
	}
	guide := newGuideServer(t, listings("old"))
	saved, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil || saved.Mapped != 1 {
		t.Fatalf("initial mapping: %d, %v", saved.Mapped, err)
	}
	pinned, off := itemID(channelKey("pinned")), itemID(channelKey("off"))
	if _, err := e.service.SetMapping(ctx, scope, key, pinned, &saved.Guides[0].ID, new("old")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, off, nil, nil); err != nil {
		t.Fatal(err)
	}
	// No retained catalog page can answer while the addon is down.
	e.service.pages.DeleteFunc(func(pageKey, fetched[[]stremio.Meta]) bool { return true })
	if _, err := e.service.db.Exec(ctx, "DELETE FROM catalog_pages WHERE addon_id = $1", key.AddonID); err != nil {
		t.Fatal(err)
	}
	addon.set(func(a *sectionsAddon) { a.status[wholeLive] = 503 })
	guide.set(listings("new"), 0)
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	down, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil || down.Guides[0].Error != GuideChannelsUnreachable {
		t.Fatalf("expected the new guide to await its channels: %v", err)
	}
	downloads := int32(2)
	if failedRetry {
		// A later download error replaces the channel error. The saved
		// generation still needs mapping and its retry must be preserved.
		guide.set("", 503)
		if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
			t.Fatal(err)
		}
		downloads++
		down, err = e.service.CatalogGuides(ctx, scope, key)
		if err != nil || down.Guides[0].Error != guideUnreachable || down.Guides[0].RetryAt == nil {
			t.Fatalf("expected a pending guide retry: %v", err)
		}
	}
	addon.set(func(a *sectionsAddon) { delete(a.status, wholeLive) })
	if mapFirst {
		if got, err := e.service.Automap(withRefreshing(ctx), scope, key, AutomapUnmapped); err != nil || got.Changed != 1 {
			t.Fatalf("expected just the obsolete automatic mapping to change: %+v, %v", got, err)
		}
	}
	programs, err := e.service.Programs(withRefreshing(ctx), e.member, now, now.Add(time.Second))
	if got := programTitles(programs); err != nil || !slices.Equal(got, []string{"News: new"}) {
		t.Fatalf("programmes after recovery: %v, %v", got, err)
	}
	after, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil || guide.downloads.Load() != downloads {
		t.Fatalf("expected recovery without a new download, got %d downloads, %v", guide.downloads.Load(), err)
	}
	g := after.Guides[0]
	if failedRetry {
		if g.Error != guideUnreachable || g.Failures != 1 || g.RetryAt == nil || !g.RetryAt.Equal(*down.Guides[0].RetryAt) {
			t.Errorf("retry changed: %q, %d failures, next attempt %v", g.Error, g.Failures, g.RetryAt)
		}
	} else if g.Error != "" {
		t.Errorf("guide error after recovery: %q", g.Error)
	}
	maps, err := e.service.catalogMaps(ctx, key)
	if err != nil || !maps[pinned].manual || maps[pinned].xmltv == nil || *maps[pinned].xmltv != "old" ||
		!maps[off].manual || maps[off].guide != nil {
		t.Errorf("manual choices changed during recovery: %v", err)
	}
	report, err := e.service.GuideCoverage(ctx, scope, key, e.member)
	if err != nil || report.Manual != 2 || report.ManualGaps != 1 || report.ManualMissingIDs != 1 || guide.downloads.Load() != downloads {
		t.Errorf("manual assignments after the XMLTV ID changed: %d kept, %d gaps, %d missing IDs, %d downloads, %v",
			report.Manual, report.ManualGaps, report.ManualMissingIDs, guide.downloads.Load(), err)
	}
}

func TestAddonGuideFollowsNewChannelIDsWithoutDownloading(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	channels := func(id string) []stremio.Meta {
		return []stremio.Meta{tvChannel(id, "News"), tvChannel("sport", "Sport"), tvChannel("off", "Other")}
	}
	addon := newSectionsAddon(nil, false, map[string][]stremio.Meta{wholeLive: channels("old")})
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, `<tv><channel id="local"><display-name>News</display-name></channel>
		<channel id="national"><display-name>National</display-name></channel>
		<channel id="other"><display-name>Other</display-name></channel>
		<channel id="sport"><display-name>Sport</display-name></channel>`+
		programme("local", now.Add(-time.Hour), now.Add(time.Hour), "Local")+
		programme("national", now.Add(-time.Hour), now.Add(time.Hour), "National")+
		programme("sport", now.Add(-time.Hour), now.Add(time.Hour), "Match")+`</tv>`)
	g, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("old")), &g.Guides[0].ID, new("national")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("off")), nil, nil); err != nil {
		t.Fatal(err)
	}
	check := func(title string, manual int) {
		t.Helper()
		programs, err := e.service.Programs(withRefreshing(ctx), e.member, now, now.Add(time.Second))
		if got := programTitles(programs); err != nil || !slices.Equal(got, []string{"News: " + title, "Sport: Match"}) {
			t.Errorf("programmes: %v, %v", got, err)
		}
		report, err := e.service.GuideCoverage(ctx, scope, key, e.member)
		if err != nil || report.Channels != 3 || report.Mapped != 2 || report.Manual != manual || report.OnGuide != 2 {
			t.Errorf("coverage: %d channels, %d mapped, %d manual, %d current, %v",
				report.Channels, report.Mapped, report.Manual, report.OnGuide, err)
		}
		status, err := e.service.CatalogGuides(ctx, scope, key)
		if err != nil || status.Channels != 3 || status.Mapped != 2 || status.Manual != manual {
			t.Errorf("mapping counts: %d channels, %d mapped, %d manual, %v", status.Channels, status.Mapped, status.Manual, err)
		}
	}
	refresh := func(id string) {
		t.Helper()
		addon.set(func(a *sectionsAddon) { a.pages[wholeLive] = channels(id) })
		if _, err := e.service.MarkAddonStale(ctx, key.AddonID); err != nil {
			t.Fatal(err)
		}
	}
	check("National", 2)
	refresh("new")
	check("Local", 1)
	writes := e.service.guideMapChanges.Load()
	refresh("new")
	check("Local", 1)
	if e.service.guideMapChanges.Load() != writes {
		t.Error("unchanged channels rebuilt the mappings")
	}
	e = e.restarted()
	check("Local", 1)
	refresh("old")
	check("National", 2)
	if guide.downloads.Load() != 1 || addon.asked()[wholeLive] != 4 {
		t.Errorf("guide downloads: %d, catalog requests: %v", guide.downloads.Load(), addon.asked())
	}
}

// A manual mapping can start using a short schedule between downloads,
// both when it is first saved and when the addon lists the channel again.
func TestManualGuideRefreshFollowsTheListedChannel(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	at := &clock{now: now}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 12 })
	channels := []stremio.Meta{tvChannel("one", "News"), tvChannel("two", "Regional")}
	addon := newSectionsAddon(nil, false, map[string][]stremio.Meta{wholeLive: channels})
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, "<tv>"+programme("one", now, now.Add(24*time.Hour), "News")+
		programme("local", now, now.Add(time.Hour), "Local")+"</tv>")
	saved, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil || saved.Mapped != 1 {
		t.Fatalf("initial matches: %d, %v", saved.Mapped, err)
	}
	check := func(stage string, delay time.Duration, downloads int32) {
		t.Helper()
		c, err := e.service.CatalogGuides(ctx, scope, key)
		if err != nil {
			t.Fatal(err)
		}
		if next := c.Guides[0].NextFetch(12); next == nil || !next.Equal(now.Add(delay)) || guide.downloads.Load() != downloads {
			t.Errorf("%s: next download %v, want %v, downloads %d, want %d", stage, next, now.Add(delay), guide.downloads.Load(), downloads)
		}
	}
	check("before assignment", 12*time.Hour, 1)
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("two")), &saved.Guides[0].ID, new("local")); err != nil {
		t.Fatal(err)
	}
	check("assigned", 50*time.Minute, 1)
	list := func(n int) {
		t.Helper()
		addon.set(func(a *sectionsAddon) { a.pages[wholeLive] = channels[:n] })
		if _, err := e.service.MarkAddonStale(ctx, key.AddonID); err != nil {
			t.Fatal(err)
		}
		if got, err := e.service.Programs(withRefreshing(ctx), e.member, now, now.Add(time.Second)); err != nil || len(got) != n {
			t.Fatalf("programmes: %v, %v", programTitles(got), err)
		}
	}
	list(1)
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	check("absent on download", 12*time.Hour, 2)
	list(2)
	check("returned", 50*time.Minute, 2)

	// A failed refresh takes precedence over the stored schedule.
	at.advance(48 * time.Minute)
	guide.set("", 503)
	if err := e.service.RefreshGuide(ctx, scope, key); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("two")), &saved.Guides[0].ID, new("local")); err != nil {
		t.Fatal(err)
	}
	check("waiting to retry", 53*time.Minute, 3)
}

// An addon can correct a placeholder or replace the station behind an
// existing ID while both the old and new stations still have listings.
func TestAddonGuideFollowsRenamedChannelsWithoutDownloading(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"viewer", "map missing first", "restart"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			checkRenamedChannels(t, step)
		})
	}
}

func checkRenamedChannels(t *testing.T, step string) {
	t.Helper()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	addon := newSectionsAddon(nil, false, map[string][]stremio.Meta{wholeLive: {
		tvChannel("a", "Unknown"), tvChannel("b", "News"), tvChannel("c", "Sport"),
		tvChannel("pin", "Regional"), tvChannel("off", "Other"),
	}})
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, `<tv><channel id="local"><display-name>News</display-name></channel>
		<channel id="stadium"><display-name>Sport</display-name></channel>`+
		programme("local", now.Add(-time.Hour), now.Add(time.Hour), "Local")+
		programme("stadium", now.Add(-time.Hour), now.Add(time.Hour), "Match")+`</tv>`)
	g, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil || g.Mapped != 2 {
		t.Fatalf("initial matches: %d, %v", g.Mapped, err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("pin")), &g.Guides[0].ID, new("local")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("off")), nil, nil); err != nil {
		t.Fatal(err)
	}
	refresh := func(channels ...stremio.Meta) {
		t.Helper()
		addon.set(func(a *sectionsAddon) { a.pages[wholeLive] = channels })
		if _, err := e.service.MarkAddonStale(ctx, key.AddonID); err != nil {
			t.Fatal(err)
		}
	}
	refresh(tvChannel("a", "News"), tvChannel("b", "Sport"), tvChannel("c", "Cinema"),
		tvChannel("pin", "Indie"), tvChannel("off", "News HD"), tvChannel("b", "News"))
	switch step {
	case "map missing first":
		if got, err := e.service.Automap(withRefreshing(ctx), scope, key, AutomapUnmapped); err != nil || got.Changed != 1 {
			t.Fatalf("map missing: %+v, %v", got, err)
		}
	case "restart":
		e = e.restarted()
	}
	check := func() {
		t.Helper()
		programs, err := e.service.Programs(withRefreshing(ctx), e.member, now, now.Add(time.Second))
		got := programTitles(programs)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, []string{"Indie: Local", "News: Local", "Sport: Match"}) {
			t.Errorf("programmes: %v, %v", got, err)
		}
		status, err := e.service.CatalogGuides(ctx, scope, key)
		if err != nil || status.Channels != 5 || status.Mapped != 3 || status.Manual != 2 {
			t.Errorf("mapping counts: %d channels, %d mapped, %d manual, %v", status.Channels, status.Mapped, status.Manual, err)
		}
	}
	check()
	if step == "map missing first" {
		if got, err := e.service.Automap(ctx, scope, key, AutomapUnmapped); err != nil || got.Changed != 0 {
			t.Fatalf("map missing after rename: %+v, %v", got, err)
		}
	}
	writes := e.service.guideMapChanges.Load()
	// A new order and a change to an ignored duplicate have no effect.
	refresh(tvChannel("b", "Sport"), tvChannel("c", "Cinema"), tvChannel("a", "News"),
		tvChannel("pin", "Indie"), tvChannel("off", "News HD"), tvChannel("b", "Other"))
	check()
	if e.service.guideMapChanges.Load() != writes || guide.downloads.Load() != 1 || addon.asked()[wholeLive] != 3 {
		t.Errorf("writes %d -> %d, guide downloads %d, catalog requests %v", writes, e.service.guideMapChanges.Load(), guide.downloads.Load(), addon.asked())
	}
}

// Channels sharing a station can follow the same replacement, except
// those the administrator assigned by hand.
func TestExpiredGuideSwitchesAllAutomaticStreamsOfAStation(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	now := time.Now().UTC().Truncate(time.Minute)
	at := &clock{now: now}
	e.service.SetClock(at.Now)
	e.setting(func(s *accounts.Settings) { s.LiveTvRefreshHours = 12 })
	key := e.tvCatalog(scope, tvChannel("one", "News"), tvChannel("two", "News HD"), tvChannel("pin", "News"))
	first := newGuideServer(t, `<tv><channel id="local"><display-name>News</display-name></channel>`+
		programme("local", now.Add(-time.Hour), now.Add(time.Hour), "Local")+
		programme("local", now, now.Add(30*time.Minute), "Bulletin")+`</tv>`)
	second := newGuideServer(t, `<tv><channel id="local"><display-name>News</display-name></channel>`+
		programme("local", now, now.Add(3*time.Hour), "Afternoon")+
		programme("other", now, now.Add(24*time.Hour), "Other")+`</tv>`)
	saved, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: first.url}, {URL: second.url}})
	if err != nil || saved.Mapped != 3 {
		t.Fatalf("initial matches: %d, %v", saved.Mapped, err)
	}
	if _, err := e.service.SetMapping(ctx, scope, key, itemID(channelKey("pin")), &saved.Guides[0].ID, new("local")); err != nil {
		t.Fatal(err)
	}
	// The bulletin ended, but the earlier local programme is still on air.
	c, err := e.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := useAvailableGuide(ctx, e.service.db, c, now.Add(30*time.Minute)); err != nil || len(changed) != 0 {
		t.Fatalf("overlapping programmes: changed %v, %v", changed, err)
	}
	at.advance(2 * time.Hour)
	for _, want := range []bool{true, false} {
		before := e.service.guideMapChanges.Load()
		if err := e.service.RefreshGuides(ctx, false); err != nil {
			t.Fatal(err)
		}
		if changed := e.service.guideMapChanges.Load() != before; changed != want {
			t.Fatalf("guide changed: %t, want %t", changed, want)
		}
	}
	after, err := e.service.CatalogGuides(ctx, scope, key)
	if err != nil {
		t.Fatal(err)
	}
	if next := after.Guides[1].NextFetch(12); next == nil || !next.Equal(now.Add(170*time.Minute)) || second.downloads.Load() != 1 {
		t.Errorf("replacement guide: next download %v, downloads %d", next, second.downloads.Load())
	}
	if got := e.mappingsOf(key, after.Guides); !slices.Equal(got, []string{"News=2:local", "News HD=2:local", "News=1:local*"}) {
		t.Errorf("replacement guide: %v", got)
	}
}

// A kept-only read can end on a page missing from the cache. It must
// neither ask the addon for that page nor retire the channels on it.
func TestAddonGuideWaitsForTheWholeKeptList(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Personal(e.admin.ID)
	addon := newSectionsAddon(nil, true, map[string][]stremio.Meta{
		wholeLive:             {tvChannel("a", "One")},
		wholeLive + "/skip=1": {tvChannel("b", "Two")},
	})
	e.installServing(scope, addon)
	key := addons.LibraryKey{AddonID: e.installedID(scope, "sections"), CatalogType: "tv", CatalogID: "live"}
	guide := newGuideServer(t, `<tv><channel id="one"><display-name>One</display-name></channel>
		<channel id="two"><display-name>Two</display-name></channel></tv>`)
	if _, err := e.service.SetCatalogGuides(ctx, scope, key, []addons.GuideAddress{{URL: guide.url}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.db.Exec(ctx, "DELETE FROM catalog_pages WHERE addon_id = $1 AND skip > 0", key.AddonID); err != nil {
		t.Fatal(err)
	}
	e = e.restarted()
	if got := addon.asked()[wholeLive+"/skip=1"]; got != 1 {
		t.Fatalf("second page requested %d times", got)
	}
	report, err := e.service.GuideCoverage(ctx, scope, key, e.admin)
	if err != nil || report.Profile != nil || report.Mapped != 2 || addon.asked()[wholeLive+"/skip=1"] != 1 {
		t.Fatalf("partial paged report: profile %+v, %d mapped, requests %v, %v", report.Profile, report.Mapped, addon.asked(), err)
	}
	if channels, err := e.service.Channels(withKeptOnly(ctx), e.admin); err != nil || len(channels) != 1 {
		t.Fatalf("kept channels: %d, %v", len(channels), err)
	}
	if got := addon.asked()[wholeLive+"/skip=1"]; got != 1 || e.service.guideMapChanges.Load() != 0 {
		t.Fatalf("partial read: %d requests, %d writes", got, e.service.guideMapChanges.Load())
	}
	addon.set(func(a *sectionsAddon) { a.pages[wholeLive+"/skip=1"] = []stremio.Meta{tvChannel("new", "Two")} })
	if channels, err := e.service.Channels(ctx, e.admin); err != nil || len(channels) != 2 {
		t.Fatalf("full channels: %d, %v", len(channels), err)
	}
	maps, err := e.service.catalogMaps(ctx, key)
	if err != nil || len(maps) != 2 || maps[itemID(channelKey("new"))].guide == nil || maps[itemID(channelKey("b"))].guide != nil {
		t.Fatalf("mappings after the new page arrived: %v, %v", maps, err)
	}
}

func TestAutomapBreaksTiesByDistinctProgrammeTitles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:sport", Type: "tv", Name: "Sport"})
	now := time.Now().UTC().Truncate(time.Minute)
	guide := newGuideServer(t, `<tv>
		<channel id="a"><display-name>Sport</display-name></channel>
		<channel id="b"><display-name>Sport</display-name></channel>
		<channel id="c"><display-name>Sport</display-name></channel>`+
		programme("a", now.Add(-time.Hour), now, "Preview")+
		programme("a", now, now.Add(time.Hour), "Preview")+
		programme("c", now.Add(-time.Hour), now, "News")+
		programme("c", now, now.Add(time.Hour), "Match")+`</tv>`)
	g, err := e.service.SetCatalogGuides(t.Context(), addons.Shared(), key, []addons.GuideAddress{{URL: guide.url}})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.mappingsOf(key, g.Guides); !slices.Equal(got, []string{"Sport=1:c"}) {
		t.Errorf("mapping with repeated and missing titles: %v", got)
	}
}

// A catalog's channels map to its guides' channels by the identifier and
// name rules, the first guide winning among equal candidates even over
// one with more titles; manual mappings, "no guide" included, survive
// downloads and "unmapped" automatic mapping, and only a remap replaces
// them. The programmes follow the mappings.
func TestGuidesMapByRankAndKeepManualMappings(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	key := e.tvCatalog(addons.Shared(),
		stremio.Meta{ID: "tv:one", Type: "tv", Name: "Une"},
		stremio.Meta{ID: "tv:two", Type: "tv", Name: "Deux"},
		stremio.Meta{ID: "tv:three", Type: "tv", Name: "Trois"},
	)
	first := newGuideServer(t, `<tv><channel id="une.a"><display-name>Une</display-name></channel>
		<channel id="deux.a"><display-name>Deux</display-name></channel>`+
		programme("une.a", now.Add(-time.Hour), now.Add(time.Hour), "First Une")+
		programme("deux.a", now.Add(-time.Hour), now.Add(time.Hour), "First Deux")+`</tv>`)
	second := newGuideServer(t, `<tv><channel id="une.b"><display-name>Une</display-name></channel>
		<channel id="deux.b"><display-name>Deux</display-name><icon src="https://icons.example/deux.png"/></channel>
		<channel id="trois.b"><display-name>Trois</display-name></channel>`+
		programme("une.b", now.Add(-time.Hour), now, "Second Une 1")+programme("une.b", now, now.Add(time.Hour), "Second Une 2")+
		programme("deux.b", now.Add(-time.Hour), now.Add(time.Hour), "Second Deux")+
		programme("trois.b", now.Add(-time.Hour), now.Add(time.Hour), "Second Trois")+`</tv>`)
	guides, err := e.service.SetCatalogGuides(t.Context(), addons.Shared(), key, []addons.GuideAddress{{URL: first.url}, {URL: second.url}})
	if err != nil {
		t.Fatal(err)
	}
	if len(guides.Guides) != 2 || guides.Channels != 3 || guides.Mapped != 3 || guides.Manual != 0 || guides.Guides[1].Channels != 3 {
		t.Fatalf("catalog guides: %+v", guides)
	}
	list := guides.Guides
	expect := func(when string, want ...string) {
		t.Helper()
		if got := e.mappingsOf(key, list); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	airing := func() []string {
		t.Helper()
		programs, err := e.service.Programs(t.Context(), e.member, now, now.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		titles := programTitles(programs)
		slices.Sort(titles)
		return titles
	}
	expect("automatic", "Une=1:une.a", "Deux=1:deux.a", "Trois=2:trois.b")
	if got := airing(); !slices.Equal(got, []string{"Deux: First Deux", "Trois: Second Trois", "Une: First Une"}) {
		t.Errorf("programmes: %q", got)
	}

	// By hand: Deux to the second guide, Trois to no guide.
	ids := map[string]accounts.ID{"Une": itemID(channelKey("tv:one")), "Deux": itemID(channelKey("tv:two")), "Trois": itemID(channelKey("tv:three"))}
	if _, err := e.service.SetMapping(t.Context(), addons.Shared(), key, ids["Deux"], &list[1].ID, new("deux.b")); err != nil {
		t.Fatal(err)
	}
	if m, err := e.service.SetMapping(t.Context(), addons.Shared(), key, ids["Trois"], nil, nil); err != nil || m.Mapping == nil || !m.Mapping.Manual || m.Mapping.Guide != nil {
		t.Fatalf("no guide: %+v %v", m, err)
	}
	expect("by hand", "Une=1:une.a", "Deux=2:deux.b*", "Trois=*")
	if got := airing(); !slices.Equal(got, []string{"Deux: Second Deux", "Une: First Une"}) {
		t.Errorf("programmes after mapping by hand: %q", got)
	}
	if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	expect("after a download", "Une=1:une.a", "Deux=2:deux.b*", "Trois=*")
	result, err := e.service.Automap(t.Context(), addons.Shared(), key, AutomapUnmapped)
	if err != nil || result != (AutomapResult{Channels: 3, Mapped: 2, Changed: 0}) {
		t.Errorf("unmapped automatic mapping: %+v %v", result, err)
	}
	expect("after mapping the unmapped", "Une=1:une.a", "Deux=2:deux.b*", "Trois=*")
	if total, manual, _ := e.service.Mappings(t.Context(), addons.Shared(), key, MappingManual, "", 0, 100); total != 2 || len(manual) != 2 {
		t.Errorf("manual mappings: %d", total)
	}
	if total, unmapped, _ := e.service.Mappings(t.Context(), addons.Shared(), key, MappingUnmapped, "", 0, 100); total != 1 || unmapped[0].Name != "Trois" {
		t.Errorf("unmapped channels: %d %+v", total, unmapped)
	}

	// Dropping a manual mapping maps the channel automatically at once.
	if m, err := e.service.ClearMapping(t.Context(), addons.Shared(), key, ids["Trois"]); err != nil || m.Mapping == nil || m.Mapping.Manual || *m.Mapping.GuideChannel != "trois.b" {
		t.Errorf("cleared: %+v %v", m, err)
	}
	result, err = e.service.Automap(t.Context(), addons.Shared(), key, AutomapRemap)
	if err != nil || result != (AutomapResult{Channels: 3, Mapped: 3, Changed: 1}) {
		t.Errorf("remap: %+v %v", result, err)
	}
	expect("remapped", "Une=1:une.a", "Deux=1:deux.a", "Trois=2:trois.b")

	// Guide channels are searched across guides, with what airs now.
	total, found, err := e.service.GuideChannels(t.Context(), addons.Shared(), key, "DEUX", nil, 0, 100)
	if err != nil || total != 2 || found[0].Guide != list[0].ID || found[1].Icon != "https://icons.example/deux.png" ||
		found[1].Now == nil || found[1].Now.Title != "Second Deux" {
		t.Errorf("guide channels: %d %+v %v", total, found, err)
	}
	if total, found, _ := e.service.GuideChannels(t.Context(), addons.Shared(), key, "", &list[1].ID, 1, 1); total != 3 || len(found) != 1 || found[0].ID != "trois.b" {
		t.Errorf("a page of the second guide: %d %+v", total, found)
	}

	// Mistakes.
	if _, err := e.service.SetMapping(t.Context(), addons.Shared(), key, ids["Une"], &list[0].ID, new("trois.b")); !errors.Is(err, ErrInvalidMapping) {
		t.Errorf("a guide channel of another guide: %v", err)
	}
	if _, err := e.service.SetMapping(t.Context(), addons.Shared(), key, itemID(channelKey("tv:nope")), nil, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("a channel the catalog does not list: %v", err)
	}
	if _, err := e.service.Automap(t.Context(), addons.Shared(), key, "everything"); !errors.Is(err, ErrInvalidMode) {
		t.Errorf("an unknown mode: %v", err)
	}

	// Removing the first guide maps its channels to the second one.
	if guides, err = e.service.SetCatalogGuides(t.Context(), addons.Shared(), key, []addons.GuideAddress{{ID: &list[1].ID}}); err != nil {
		t.Fatal(err)
	}
	list = guides.Guides
	expect("without the first guide", "Une=1:une.b", "Deux=1:deux.b", "Trois=1:trois.b")
	if second.downloads.Load() != 2 {
		t.Errorf("a guide kept by its id was downloaded again: %d downloads", second.downloads.Load())
	}
	if _, err := e.service.SetCatalogGuides(t.Context(), addons.Shared(), key, slices.Repeat([]addons.GuideAddress{{URL: first.url}}, 11)); !errors.Is(err, addons.ErrTooManyGuides) {
		t.Errorf("eleven guides: %v", err)
	}
	if _, err := e.service.SetCatalogGuides(t.Context(), addons.Shared(), key, []addons.GuideAddress{{URL: "ftp://" + strings.Repeat("x", 3)}}); !errors.Is(err, addons.ErrInvalidGuideURL) {
		t.Errorf("an ftp guide: %v", err)
	}
}
