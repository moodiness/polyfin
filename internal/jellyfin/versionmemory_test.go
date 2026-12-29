package jellyfin

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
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
	if _, err := h.SetVersionSettings(ctx, p.user.ID, true, nil); err != nil {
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
	if _, err := h.SetVersionSettings(ctx, p.user.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	report(p.token, "/Stopped", stale, p.versions[1].ID.String(), 30, false)
	check(original)
	pick(1)
	report(p.token, "/Stopped", "", p.versions[1].ID.String(), 60, false)
	check([]string{"Source", "English", "MULTI", "FRENCH", "Downloading", "ITA"})
	if _, err := h.SetVersionSettings(ctx, p.user.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	check(original)
}

func TestAutomaticVersionIsNeverLearned(t *testing.T) {
	t.Parallel()
	p := versionRulesOn(t, newTestServer(t, 10))
	p.waitForEveryVersion()
	ctx := t.Context()
	if _, err := p.handler.SetVersionSettings(ctx, p.user.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	for _, v := range p.versions {
		p.analyzed(t, v, "h264-aac-mp4")
	}
	a := p.ask(t, p.token, p.movie, p.profile(t, "jellyfin-web-chrome"), map[string]any{"MediaSourceId": p.movie})
	tr := tracking{testServer: p.testServer, token: p.token}
	tr.report(t, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PlaySessionId": a.PlaySessionId, "MediaSourceId": firstSource(t, a).ETag, "PositionTicks": 200000000})
	if choices, err := p.handler.Preferences.VersionChoices(ctx, p.user.ID); err != nil || len(choices.ByItem) != 0 {
		t.Fatalf("automatic selection: %v %v", choices, err)
	}
}

// A TV can send its first progress report after the viewer has already
// chosen and played another version on a second device.
func TestVersionChoiceRejectsOlderReportsAcrossDevices(t *testing.T) {
	t.Parallel()
	p := versionRulesOn(t, newTestServer(t, 10))
	p.waitForEveryVersion()
	for _, v := range p.versions {
		p.analyzed(t, v, "h264-aac-mp4")
	}
	if _, err := p.handler.SetVersionSettings(t.Context(), p.user.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	tv, laptop := p.token, p.signIn("member", "laptop")
	profile := p.profile(t, "jellyfin-web-chrome")
	ids := etags(p.detailed(t, p.user, tv))
	pick := func(token, id string) string {
		t.Helper()
		answer := p.ask(t, token, p.movie, profile, map[string]any{"MediaSourceId": id})
		if firstSource(t, answer).ETag != id || answer.PlaySessionId == "" {
			t.Fatal("wrong version or missing session")
		}
		return answer.PlaySessionId
	}
	report := func(token, session, id string) {
		t.Helper()
		status, _ := p.call(http.MethodPost, "/Sessions/Playing/Progress", app("tv", token), map[string]any{
			"ItemId": p.movie, "MediaSourceId": id, "PlaySessionId": session, "PositionTicks": 300000000,
		})
		if status != http.StatusNoContent {
			t.Fatal(status)
		}
	}
	check := func(id string) {
		t.Helper()
		p.handler.versionMemory.choices.Delete(p.user.ID)
		if got := etags(p.detailed(t, p.user, tv)); len(got) == 0 || got[0] != id {
			t.Fatalf("TV menu %v, want %s first", got, id)
		}
	}

	old := pick(tv, ids[1])
	current := pick(laptop, ids[2])
	next := pick(tv, ids[3])
	report(tv, current, ids[2])
	check(ids[0])
	report(laptop, current, ids[2])
	check(ids[2])
	report(tv, old, ids[1])
	check(ids[2])
	report(tv, next, ids[3])
	check(ids[3])

	// Another preview of the same file does not turn progress on an
	// existing play into confirmation of the preview.
	pick(laptop, ids[2])
	report(laptop, "", ids[2])
	check(ids[3])

	// Each device switches files without sending a start. Only its
	// latest offer can match a progress report without a session.
	pick(tv, ids[1])
	pick(laptop, ids[4])
	report(tv, "", ids[1])
	check(ids[1])
	report(laptop, "", ids[4])
	check(ids[4])

	// A full queue of previews on the TV cannot evict the laptop's pick.
	session := pick(laptop, ids[5])
	for range maxTitleSessions + 1 {
		pick(tv, ids[1])
	}
	report(laptop, session, ids[5])
	check(ids[5])
}

// A position from an earlier play or a start is useful for resuming.
// Neither proves the viewer watched the version they just requested.
func TestVersionChoiceNeedsProgressOnThatPlay(t *testing.T) {
	t.Parallel()
	p := versionRulesOn(t, newTestServer(t, 10))
	p.waitForEveryVersion()
	advance := idleClock(p.testServer)
	if _, err := p.handler.SetVersionSettings(t.Context(), p.user.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	analysis := clipAnalysis(t, "h264-aac-mp4")
	analysis.Duration = 90 * time.Minute
	data, _ := json.Marshal(analysis)
	for _, v := range p.versions {
		if _, err := p.pool.Exec(t.Context(), "INSERT INTO media_analyses (version_id, analysis) VALUES ($1, $2)", v.ID, data); err != nil {
			t.Fatal(err)
		}
	}
	profile := p.profile(t, "jellyfin-web-chrome")
	other := p.signIn("member", "laptop")
	order := etags(p.detailed(t, p.user, other))
	pick := func(i int) string {
		t.Helper()
		a := p.ask(t, p.token, p.movie, profile, map[string]any{"MediaSourceId": order[i]})
		if firstSource(t, a).ETag != order[i] || a.PlaySessionId == "" {
			t.Fatal("wrong selection")
		}
		return a.PlaySessionId
	}
	check := func(when string, i int) {
		t.Helper()
		if got := etags(p.detailed(t, p.user, other)); len(got) != len(order) || got[0] != order[i] {
			t.Errorf("%s: second device got %v, want %s first", when, got, order[i])
		}
		if got := p.resumePoint(t); got != 36*time.Minute {
			t.Errorf("%s: resume point %v, want 36m", when, got)
		}
	}
	tr := tracking{testServer: p.testServer, token: p.token}
	first := pick(1)
	tr.report(t, "/Sessions/Playing/Progress", map[string]any{
		"ItemId": p.movie, "PlaySessionId": first, "MediaSourceId": order[1], "PositionTicks": movieAt40,
	})
	check("confirmed play", 1)
	tr.report(t, "/Sessions/Playing/Stopped", map[string]any{
		"ItemId": p.movie, "PlaySessionId": pick(2), "MediaSourceId": order[2],
	})
	check("another session stopped without a position", 1)
	tr.report(t, "/Sessions/Playing", map[string]any{
		"ItemId": p.movie, "PlaySessionId": pick(3), "MediaSourceId": order[3], "PositionTicks": movieAt40,
	})
	advance(idlePlayback + time.Minute)
	p.handler.endIdlePlayback(t.Context())
	if len(p.playingDevices(t)) != 0 {
		t.Fatal("the idle play did not expire")
	}
	check("resume without progress timed out", 1)
	mismatched := pick(2)
	tr.report(t, "/Sessions/Playing", map[string]any{
		"ItemId": p.movie, "PlaySessionId": mismatched, "MediaSourceId": order[3],
	})
	tr.report(t, "/Sessions/Playing/Progress", map[string]any{
		"ItemId": p.movie, "PlaySessionId": mismatched, "PositionTicks": movieAt40,
	})
	check("the same session started another file", 1)
	// A new play can skip the start report. The previous session's
	// conflicting file must not follow it into the new session.
	next := pick(5)
	tr.report(t, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PlaySessionId": next})
	tr.report(t, "/Sessions/Playing/Progress", map[string]any{
		"ItemId": p.movie, "PlaySessionId": next, "PositionTicks": movieAt40,
	})
	check("progress on a new session", 5)
	tr.report(t, "/Sessions/Playing/Stopped", map[string]any{
		"ItemId": p.movie, "PlaySessionId": pick(4), "MediaSourceId": order[4], "PositionTicks": movieAt40,
	})
	check("a stop with its own position", 4)
}

// A player can name the file at start and report progress without
// repeating the source or a play session. Track language preferences can
// follow a series, but each exact version belongs to one episode.
func TestVersionChoiceStaysWithTheEpisode(t *testing.T) {
	t.Parallel()
	p := skipping(t)
	ctx := t.Context()
	p.setting(t, func(s *accounts.Settings) { s.PreferDirectPlay = false })
	if _, err := p.handler.SetVersionSettings(ctx, p.user.ID, true, nil); err != nil {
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

// A group comes from confirmed, explicit plays on different episodes.
// Once learned, it moves one file in the existing order on other devices.
func TestSeriesGroupsFollowConfirmedSelectionsAcrossDevices(t *testing.T) {
	t.Parallel()
	p := skipping(t)
	ctx := t.Context()
	p.setting(t, func(s *accounts.Settings) { s.PreferDirectPlay = false })
	h := p.handler
	groups := func(on bool) {
		t.Helper()
		if _, err := h.SetVersionSettings(ctx, p.user.ID, true, &on); err != nil {
			t.Fatal(err)
		}
	}
	groups(true)
	laptop := p.signIn("member", "laptop")
	other := p.testServer.user("neighbor", nil)
	second, third, fourth := p.versions(t, p.episode), p.versions(t, p.third), p.versions(t, p.fourth)
	setup := playbackSetup{testServer: p.testServer}
	profile := setup.profile(t, "jellyfin-web-chrome")
	for _, list := range [][]library.Version{second, third, fourth} {
		for _, v := range list {
			setup.analyzed(t, v, "h264-aac-mp4")
		}
	}
	check := func(item string, versions []library.Version, order ...int) {
		t.Helper()
		var dto BaseItemDto
		p.get(t, "/Users/"+p.user.ID.String()+"/Items/"+item, laptop, &dto)
		if dto.MediaSources == nil || len(*dto.MediaSources) != len(order) {
			t.Fatalf("unexpected selection for %s: %v", item, dto.MediaSources)
		}
		for i, index := range order {
			if (*dto.MediaSources)[i].ETag != versions[index].ID.String() {
				t.Fatalf("item %s at %d got %s, want version %d", item, i, (*dto.MediaSources)[i].ETag, index)
			}
		}
	}
	pick := func(v library.Version) func(bool) {
		t.Helper()
		id := v.ID.String()
		reply := p.ask(t, p.token, v.Item.String(), profile, map[string]any{"MediaSourceId": id})
		if firstSource(t, reply).ETag != id {
			t.Fatal("explicit choice did not win")
		}
		return func(failed bool) {
			t.Helper()
			tr := tracking{testServer: p.testServer, token: p.token}
			tr.report(t, "/Sessions/Playing/Stopped", map[string]any{
				"ItemId": v.Item.String(), "PlaySessionId": reply.PlaySessionId, "MediaSourceId": id,
				"PositionTicks": 200000000, "Failed": failed,
			})
		}
	}
	pick(second[3])(false)
	pick(second[3])(false)
	check(p.fourth, fourth, 0, 1, 2, 3)
	pick(third[3])(true)
	check(p.fourth, fourth, 0, 1, 2, 3)
	finish := pick(third[3])
	check(p.fourth, fourth, 0, 1, 2, 3)
	finish(false)
	h.versionMemory.choices.Delete(p.user.ID)
	check(p.fourth, fourth, 1, 0, 2, 3)
	check(p.episode, second, 3, 0, 1, 2)
	if firstSource(t, p.ask(t, laptop, p.fourth, profile, nil)).ETag != fourth[1].ID.String() {
		t.Fatal("playback did not follow the group")
	}
	if h.preferredFirst(ctx, other, slices.Clone(fourth))[0].ID != fourth[0].ID {
		t.Fatal("another user inherited the group")
	}
	local := slices.Clone(fourth)
	local[0].LocalFolder = true
	user := p.user
	user.LocalFirst = true
	if !h.preferredFirst(ctx, user, local)[0].LocalFolder {
		t.Fatal("group overrode local files first")
	}
	if err := h.PinVersion(ctx, p.user, p.user, fourth[0].Item, fourth[2].ID); err != nil {
		t.Fatal(err)
	}
	check(p.fourth, fourth, 2, 0, 1, 3)
	if err := h.UnpinVersion(ctx, fourth[0].Item); err != nil {
		t.Fatal(err)
	}
	p.setting(t, func(s *accounts.Settings) { s.HiddenVersionWords = []string{"north7"} })
	check(p.fourth, fourth, 0, 2)
	p.setting(t, func(s *accounts.Settings) { s.HiddenVersionWords = nil })
	pick(fourth[2])(false)
	check(p.fourth, fourth, 2, 0, 1, 3)
	if h.preferredFirst(ctx, p.user, slices.Clone(fourth[:2]))[0].ID != fourth[0].ID {
		t.Fatal("a missing exact choice should leave the usual order")
	}
	stale := pick(second[1])
	groups(false)
	groups(true)
	stale(false)
	pick(third[3])(false)
	check(p.episode, second, 1, 0, 2, 3)
	choices, err := h.versionChoices(ctx, p.user.ID)
	if err != nil || len(choices.BySeries) != 0 {
		t.Fatalf("a pending play restored a forgotten vote: %v, %v", choices, err)
	}
}

// Another PlaybackInfo for the title can be a preview while the original
// session is still playing. Only an actual play may change the order.
func TestVersionChoiceSurvivesAnotherPlaybackInfo(t *testing.T) {
	t.Parallel()
	p := versionRulesOn(t, newTestServer(t, 10))
	p.waitForEveryVersion()
	for _, v := range p.versions {
		p.analyzed(t, v, "h264-aac-mp4")
	}
	if _, err := p.handler.SetVersionSettings(t.Context(), p.user.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	laptop := p.signIn("member", "laptop")
	before := etags(p.detailed(t, p.user, laptop))
	chrome := p.profile(t, "jellyfin-web-chrome")
	pick := func(i int) string {
		t.Helper()
		a := p.ask(t, p.token, p.movie, chrome, map[string]any{"MediaSourceId": before[i]})
		if firstSource(t, a).ETag != before[i] || a.PlaySessionId == "" {
			t.Fatal("wrong version or missing session")
		}
		return a.PlaySessionId
	}
	check := func(i int) {
		t.Helper()
		want := slices.Clone(before)
		copy(want[1:i+1], before[:i])
		want[0] = before[i]
		if got := etags(p.detailed(t, p.user, laptop)); !slices.Equal(got, want) {
			t.Fatalf("second device got %v, want %v", got, want)
		}
	}
	report := func(session, source string) {
		t.Helper()
		status, _ := p.call(http.MethodPost, "/Sessions/Playing/Progress", app("tv", p.token), map[string]any{
			"ItemId": p.movie, "MediaSourceId": source, "PlaySessionId": session, "PositionTicks": 300000000,
		})
		if status != http.StatusNoContent {
			t.Fatal(status)
		}
	}
	first := pick(1)
	p.ask(t, p.token, p.movie, chrome, nil)
	// An automatic offer cannot make a sessionless report unambiguous.
	report("", before[1])
	check(0)
	report(first, before[1])
	check(1)

	second := pick(2)
	third := pick(3)
	report(second, before[2])
	check(2)
	report(third, before[3])
	check(3)

	old := pick(1)
	current := pick(4)
	report(current, before[4])
	report(old, before[1])
	check(4)

	// A device repeatedly opening details may leave sessions unplayed.
	// Keep only the most recent explicit choices.
	evicted := pick(1)
	var last string
	for range maxTitleSessions {
		last = pick(2)
	}
	report(evicted, before[1])
	check(4)
	report(last, before[2])
	check(2)
}
