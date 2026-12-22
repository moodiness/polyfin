package jellyfin

import (
	"net/http"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestVersionChoiceFollowsConfirmedPlayAcrossDevices(t *testing.T) {
	t.Parallel()
	p := versionRulesOn(t, newTestServer(t, 10))
	p.waitForEveryVersion()
	ctx := t.Context()
	h := p.handler
	item, _ := accounts.ParseID(p.movie)
	for _, v := range p.versions {
		p.analyzed(t, v, "h264-aac-mp4")
	}
	chrome := p.profile(t, "jellyfin-web-chrome")
	other, otherToken := p.another(t, "other", "")
	laptop := p.signIn("member", "laptop")
	original := firstWords(p.detailed(t, p.user, laptop))
	if len(original) != 6 {
		t.Fatal(original)
	}
	check := func(want []string) {
		t.Helper()
		if got := firstWords(p.detailed(t, p.user, laptop)); !slices.Equal(got, want) {
			t.Fatalf("order on second device: %v, want %v", got, want)
		}
	}
	pick := func(i int) string {
		t.Helper()
		id := p.versions[i].ID.String()
		a := p.ask(t, p.token, p.movie, chrome, map[string]any{"MediaSourceId": id})
		if firstSource(t, a).ETag != id || a.PlaySessionId == "" {
			t.Fatal("wrong selection")
		}
		return a.PlaySessionId
	}
	report := func(token, event, session, source string, seconds int, failed bool) {
		t.Helper()
		status, _ := p.call(http.MethodPost, "/Sessions/Playing"+event, app("tv", token), map[string]any{
			"ItemId": p.movie, "PlaySessionId": session, "MediaSourceId": source, "PositionTicks": int64(seconds) * 10000000, "Failed": failed,
		})
		if status != http.StatusNoContent {
			t.Fatal(status)
		}
	}
	v := p.versions[3]
	report(p.token, "/Stopped", pick(3), v.ID.String(), 30, false)
	check(original)
	if err := h.SetRememberVersions(ctx, p.user.ID, true); err != nil {
		t.Fatal(err)
	}
	report(p.token, "/Stopped", pick(3), v.ID.String(), 30, true)
	check(original)
	session := pick(3)
	check(original)
	report(laptop, "/Stopped", session, v.ID.String(), 30, false)
	report(p.token, "/Progress", "wrong-session", v.ID.String(), 30, false)
	report(p.token, "/Progress", session, p.versions[1].ID.String(), 30, false)
	report(p.token, "", session, v.ID.String(), 0, false)
	check(original)
	report(p.token, "/Progress", session, v.ID.String(), 30, false)
	preferred := []string{"FRENCH", "English", "Source", "MULTI", "Downloading", "ITA"}
	check(preferred)
	if got := firstWords(p.detailed(t, other, otherToken)); !slices.Equal(got, original) {
		t.Fatalf("other user: %v", got)
	}
	// A cold cache reads the choice from the database, and a play without
	// a selection follows it. A missing file leaves the rest in order.
	h.versionMemory.choices.Delete(p.user.ID)
	if got := firstSource(t, p.ask(t, laptop, p.movie, chrome, nil)).ETag; got != v.ID.String() {
		t.Fatal(got)
	}
	if got := h.preferredFirst(ctx, p.user, slices.Clone(p.versions[:3])); got[0].ID != p.versions[0].ID {
		t.Fatal("missing choice")
	}
	local := slices.Clone(p.versions)
	local[0].LocalFolder = true
	user := p.user
	user.LocalFirst = true
	if got := h.preferredFirst(ctx, user, local); !got[0].LocalFolder {
		t.Fatal("overrode local first")
	}
	if err := h.PinVersion(ctx, p.user, p.user, item, p.versions[2].ID); err != nil {
		t.Fatal(err)
	}
	check([]string{"MULTI", "English", "Source", "FRENCH", "Downloading", "ITA"})
	if err := h.UnpinVersion(ctx, item); err != nil {
		t.Fatal(err)
	}
	p.setting(t, func(s *accounts.Settings) { s.HiddenVersionWords = []string{"french"} })
	check([]string{"English", "Source", "MULTI", "Downloading", "ITA"})
	p.setting(t, func(s *accounts.Settings) { s.HiddenVersionWords = nil })
	check(preferred)
	// A new selection made after reset must be played again.
	stale := pick(1)
	if err := h.ResetPreferences(ctx, p.user.ID); err != nil {
		t.Fatal(err)
	}
	check(original)
	if err := h.SetRememberVersions(ctx, p.user.ID, true); err != nil {
		t.Fatal(err)
	}
	report(p.token, "/Stopped", stale, p.versions[1].ID.String(), 30, false)
	check(original)
	pick(1)
	report(p.token, "/Stopped", "", p.versions[1].ID.String(), 60, false)
	check([]string{"Source", "English", "MULTI", "FRENCH", "Downloading", "ITA"})
	if err := h.SetRememberVersions(ctx, p.user.ID, false); err != nil {
		t.Fatal(err)
	}
	check(original)
}

func TestAutomaticVersionIsNeverLearned(t *testing.T) {
	t.Parallel()
	p := versionRulesOn(t, newTestServer(t, 10))
	p.waitForEveryVersion()
	ctx := t.Context()
	if err := p.handler.SetRememberVersions(ctx, p.user.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, v := range p.versions {
		p.analyzed(t, v, "h264-aac-mp4")
	}
	a := p.ask(t, p.token, p.movie, p.profile(t, "jellyfin-web-chrome"), map[string]any{"MediaSourceId": p.movie})
	tr := tracking{testServer: p.testServer, token: p.token}
	tr.report(t, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PlaySessionId": a.PlaySessionId, "MediaSourceId": firstSource(t, a).ETag, "PositionTicks": 200000000})
	if choices, err := p.handler.Preferences.VersionChoices(ctx, p.user.ID); err != nil || len(choices) != 0 {
		t.Fatalf("automatic selection: %v %v", choices, err)
	}
}

// A player can name the file at start and report progress without
// repeating the source or a play session. Track language preferences can
// follow a series, but its version choices belong to individual episodes.
func TestVersionChoiceStaysWithTheEpisode(t *testing.T) {
	t.Parallel()
	p := skipping(t)
	ctx := t.Context()
	p.setting(t, func(s *accounts.Settings) { s.PreferDirectPlay = false })
	if err := p.handler.SetRememberVersions(ctx, p.user.ID, true); err != nil {
		t.Fatal(err)
	}
	second, third := p.versions(t, p.episode), p.versions(t, p.third)
	chosen := second[1]
	setup := playbackSetup{testServer: p.testServer}
	setup.analyzed(t, chosen, "h264-aac-mp4")
	reply := p.ask(t, p.token, p.episode, setup.profile(t, "jellyfin-web-chrome"), map[string]any{"MediaSourceId": chosen.ID.String()})
	tr := tracking{testServer: p.testServer, token: p.token}
	tr.report(t, "/Sessions/Playing", map[string]any{"ItemId": p.episode, "MediaSourceId": firstSource(t, reply).Id, "PositionTicks": 0})
	tr.report(t, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.episode, "PositionTicks": 100000000})
	check := func(item string, first accounts.ID) {
		t.Helper()
		var dto BaseItemDto
		p.get(t, "/Users/"+p.user.ID.String()+"/Items/"+item, p.token, &dto)
		if dto.MediaSources == nil || len(*dto.MediaSources) == 0 || (*dto.MediaSources)[0].ETag != first.String() {
			t.Fatalf("first version for episode %s should be %s", item, first)
		}
	}
	check(p.episode, chosen.ID)
	check(p.third, third[0].ID)
}
