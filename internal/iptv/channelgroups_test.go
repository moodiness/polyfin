package iptv

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// ruleCandidate is a channel as rules match it.
func ruleCandidate(name, category, key, guide, number, source string) *candidate {
	id := accounts.ID{1}
	c := &candidate{source: id, sourceName: source}
	c.reset(&stremio.Meta{ID: prefix(id) + "k", Name: name, ChannelGroupName: category, ChannelGroup: key, GuideID: guide, GuideNumber: number}, 1)
	return c
}

// Each kind of match on each field, with and without case, the rules
// that are no exclusion combined by any or every one, and exclusions over
// them.
func TestChannelGroupRulesMatch(t *testing.T) {
	t.Parallel()
	zeb := ruleCandidate("Zeb News HD", "Headlines", "g:FR| News", "zeb.fr", "104.5", "Alpha")
	orbe := ruleCandidate("Orbe Kids", "Kids", "u:1", "", "", "Beta")
	for _, test := range []struct {
		name      string
		draft     GroupDraft
		zeb, orbe bool
	}{
		{"contains, case", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchContains, Value: "News"}}}, true, false},
		{"contains, wrong case", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchContains, Value: "news"}}}, false, false},
		{"contains, any case", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchContains, Value: "NEWS", IgnoreCase: true}}}, true, false},
		{"starts with", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchStartsWith, Value: "orbe", IgnoreCase: true}}}, false, true},
		{"equals, trimmed", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchEquals, Value: " Orbe Kids "}}}, false, true},
		{"equals is whole", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchEquals, Value: "Orbe"}}}, false, false},
		{"regex", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchRegex, Value: `^\w+ (news|kids)\b`}}}, false, false},
		{"regex, any case", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchRegex, Value: `^\w+ (news|kids)\b`, IgnoreCase: true}}}, true, true},
		{"the category's name", GroupDraft{Rules: []Rule{{Field: FieldGroup, Match: MatchEquals, Value: "Headlines"}}}, true, false},
		{"the provider's group", GroupDraft{Rules: []Rule{{Field: FieldGroup, Match: MatchStartsWith, Value: "FR|"}}}, true, false},
		{"a category of one's own is no group", GroupDraft{Rules: []Rule{{Field: FieldGroup, Match: MatchContains, Value: "u:"}}}, false, false},
		{"the guide", GroupDraft{Rules: []Rule{{Field: FieldGuide, Match: MatchRegex, Value: `\.fr$`}}}, true, false},
		{"the number", GroupDraft{Rules: []Rule{{Field: FieldNumber, Match: MatchStartsWith, Value: "104"}}}, true, false},
		{"the source", GroupDraft{Rules: []Rule{{Field: FieldSource, Match: MatchEquals, Value: "beta", IgnoreCase: true}}}, false, true},
		{"any rule", GroupDraft{Rules: []Rule{{Field: FieldSource, Match: MatchEquals, Value: "Alpha"}, {Field: FieldName, Match: MatchContains, Value: "Kids"}}},
			true, true},
		{"every rule", GroupDraft{MatchAll: true, Rules: []Rule{{Field: FieldSource, Match: MatchEquals, Value: "Alpha"},
			{Field: FieldName, Match: MatchContains, Value: "Kids"}}}, false, false},
		{"exclusion", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchRegex, Value: "."},
			{Field: FieldName, Match: MatchContains, Value: "hd", IgnoreCase: true, Exclude: true}}}, false, true},
		{"exclusions alone hold nothing", GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchContains, Value: "Zeb", Exclude: true}}}, false, false},
		{"no rule holds nothing", GroupDraft{}, false, false},
	} {
		test.draft.Name = "Group"
		_, group, err := checkDraft(test.draft)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if got := group.holds(zeb); got != test.zeb {
			t.Errorf("%s: zeb %v", test.name, got)
		}
		if got := group.holds(orbe); got != test.orbe {
			t.Errorf("%s: orbe %v", test.name, got)
		}
	}
}

// A rule that cannot be used is refused, by its place and why, a regular
// expression with its error; so are the group's other fields.
func TestChannelGroupDraftsAreChecked(t *testing.T) {
	t.Parallel()
	valid := Rule{Field: FieldName, Match: MatchContains, Value: "News"}
	for _, test := range []struct {
		draft  GroupDraft
		reason string
		err    error
	}{
		{GroupDraft{Name: "G", Rules: []Rule{valid, {Field: FieldName, Match: MatchRegex, Value: "(News"}}}, "invalid_regex", nil},
		{GroupDraft{Name: "G", Rules: []Rule{{Field: "title", Match: MatchContains, Value: "x"}}}, "invalid_rule_field", nil},
		{GroupDraft{Name: "G", Rules: []Rule{{Field: FieldName, Match: "endsWith", Value: "x"}}}, "invalid_rule_match", nil},
		{GroupDraft{Name: "G", Rules: []Rule{{Field: FieldName, Match: MatchContains, Value: "  "}}}, "invalid_rule_value", nil},
		{GroupDraft{Name: "G", Rules: []Rule{{Field: FieldName, Match: MatchContains, Value: strings.Repeat("x", 201)}}}, "invalid_rule_value", nil},
		{GroupDraft{Name: " ", Rules: []Rule{valid}}, "", ErrInvalidGroupName},
		{GroupDraft{Name: "G", FirstNumber: new(0)}, "", ErrInvalidGroupNumber},
		{GroupDraft{Name: "G", FirstNumber: new(100000)}, "", ErrInvalidGroupNumber},
		{GroupDraft{Name: "G", Order: "random"}, "", ErrInvalidGroupOrder},
		{GroupDraft{Name: "G", Rules: slices.Repeat([]Rule{valid}, 31)}, "", ErrTooManyRules},
	} {
		_, _, err := checkDraft(test.draft)
		var rule *RuleError
		switch {
		case test.err != nil && !errors.Is(err, test.err):
			t.Errorf("%+v: %v", test.draft, err)
		case test.err == nil && (!errors.As(err, &rule) || rule.Reason != test.reason):
			t.Errorf("%+v: %v", test.draft, err)
		case test.reason == "invalid_regex" && (rule.Index != 1 || !strings.Contains(rule.Message, "missing closing )")):
			t.Errorf("the regular expression's error: %+v", rule)
		}
	}
	// An expression whose program is too large to match every channel
	// with is refused; an ordinary one is not.
	for _, test := range []struct {
		expression string
		ignoreCase bool
		large      bool
	}{
		{"(?:News){300}", false, true},
		{"[a-z]{10}[0-9]{10}(?:HD|UHD){200}", true, true},
		{`^(?:[a-z]+ ){0,3}(?:HD|FHD|4K)$`, true, false},
	} {
		_, _, err := checkDraft(GroupDraft{Name: "G", Rules: []Rule{{Field: FieldName, Match: MatchRegex, Value: test.expression, IgnoreCase: test.ignoreCase}}})
		var rule *RuleError
		large := errors.As(err, &rule) && rule.Reason == "invalid_regex" && strings.Contains(rule.Message, "expression too large")
		if large != test.large || !test.large && err != nil {
			t.Errorf("%s: %v", test.expression, err)
		}
	}
}

// groupedSources adds two sources whose channels the tests group.
func groupedSources(t *testing.T, e env) (alpha, beta accounts.ID, list *playlistServer) {
	t.Helper()
	list = newPlaylistServer(t, "#EXTM3U\n"+
		entry("News", "News Prime", "a1.ts", `tvg-chno="7"`, `tvg-id="prime.zz"`)+
		entry("News", "News Late", "a2.ts", `tvg-chno="3"`)+
		entry("Kids", "Toon Box", "a3.ts", `tvg-chno="20"`)+
		entry("Kids", "Kid Zone HD", "a4.ts", `tvg-chno="21"`)+
		entry("Sports", "Sport Max", "a5.ts", `tvg-chno="30"`))
	other := newPlaylistServer(t, "#EXTM3U\n"+
		entry("Noticias", "NEWS Beta", "b1.ts", `tvg-chno="4"`)+
		entry("Kids", "Kids Beta", "b2.ts", `tvg-chno="5"`))
	ctx := t.Context()
	alpha = must(e.service.Add(ctx, addons.Shared(), NewSource{Name: "Alpha", Account: Account{Kind: addons.KindM3U, URL: list.url}}, false)).ID
	beta = must(e.service.Add(ctx, addons.Shared(), NewSource{Name: "Beta", Account: Account{Kind: addons.KindM3U, URL: other.url}}, false)).ID
	return alpha, beta, list
}

// placed describes the channels a source shows as the groups place them:
// "name #number rank genres", with "(hidden)" when apps leave it out.
func (e env) placed(source accounts.ID) []string {
	e.t.Helper()
	metas, err := e.service.Channels(e.t.Context(), source)
	if err != nil {
		e.t.Fatal(err)
	}
	var result []string
	for _, meta := range metas {
		line := fmt.Sprintf("%s #%d %d %s", meta.Name, meta.ChannelNumber, meta.GroupRank, strings.Join(meta.Genres, "+"))
		if meta.Hidden {
			line += " (hidden)"
		}
		result = append(result, line)
	}
	return result
}

// Groups hold the channels their rules match across the server's sources,
// in their order, numbered from their first number when they have one; a
// channel in two groups is placed by the first and shows both. The order
// of the groups places their channels.
func TestChannelGroupsPlaceAndNumberChannels(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	alpha, beta, _ := groupedSources(t, e)
	headlines := must(e.service.CreateChannelGroup(ctx, GroupDraft{Name: " Headlines ", FirstNumber: new(100), Order: OrderName, Rules: []Rule{
		{Field: FieldName, Match: MatchRegex, Value: "^news", IgnoreCase: true},
		{Field: FieldName, Match: MatchContains, Value: "Late", Exclude: true}}}))
	children := must(e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Children", Order: OrderNumber, Rules: []Rule{
		{Field: FieldGroup, Match: MatchEquals, Value: "Kids"}}}))
	hd := must(e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Everything HD", MatchAll: true, Rules: []Rule{
		{Field: FieldName, Match: MatchContains, Value: "hd", IgnoreCase: true}, {Field: FieldSource, Match: MatchEquals, Value: "Alpha"}}}))
	if headlines.Name != "Headlines" || headlines.Position != 1 || hd.Position != 3 || headlines.Channels != 2 || children.Channels != 3 ||
		hd.Channels != 1 || headlines.Order != OrderName || hd.Order != OrderLineup {
		t.Errorf("groups made: %+v %+v %+v", headlines, children, hd)
	}
	if got, want := e.placed(alpha), []string{"News Prime #101 2 Headlines", "News Late #3 0 News", "Toon Box #20 4 Children",
		"Kid Zone HD #21 5 Children+Everything HD", "Sport Max #30 0 Sports"}; !slices.Equal(got, want) {
		t.Errorf("alpha:\n got %q\nwant %q", got, want)
	}
	if got, want := e.placed(beta), []string{"NEWS Beta #100 1 Headlines", "Kids Beta #5 3 Children"}; !slices.Equal(got, want) {
		t.Errorf("beta:\n got %q\nwant %q", got, want)
	}
	// A name is the group's alone, whatever its case.
	if _, err := e.service.CreateChannelGroup(ctx, GroupDraft{Name: "headlines"}); !errors.Is(err, ErrGroupNameTaken) {
		t.Errorf("a name taken: %v", err)
	}
	if _, err := e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Broken", Rules: []Rule{{Field: FieldName, Match: MatchRegex, Value: "["}}}); err == nil {
		t.Error("an invalid regular expression was saved")
	}

	// Children first: its channels come first, and Kid Zone HD shows it
	// first still.
	if err := e.service.OrderChannelGroups(ctx, []accounts.ID{headlines.ID, hd.ID}); !errors.Is(err, ErrInvalidGroupsOrder) {
		t.Errorf("an order missing a group: %v", err)
	}
	if err := e.service.OrderChannelGroups(ctx, []accounts.ID{hd.ID, children.ID, headlines.ID}); err != nil {
		t.Fatal(err)
	}
	if got, want := e.placed(alpha), []string{"News Prime #101 5 Headlines", "News Late #3 0 News", "Toon Box #20 3 Children",
		"Kid Zone HD #21 1 Everything HD+Children", "Sport Max #30 0 Sports"}; !slices.Equal(got, want) {
		t.Errorf("alpha reordered:\n got %q\nwant %q", got, want)
	}
	// A group changed numbers its channels anew; one deleted holds none.
	children.FirstNumber = new(50)
	if _, err := e.service.UpdateChannelGroup(ctx, children.ID, children.GroupDraft); err != nil {
		t.Fatal(err)
	}
	if got := e.placed(beta); !slices.Contains(got, "Kids Beta #50 2 Children") {
		t.Errorf("beta renumbered: %q", got)
	}
	if name, err := e.service.DeleteChannelGroup(ctx, hd.ID); err != nil || name != "Everything HD" {
		t.Fatalf("deleted: %q %v", name, err)
	}
	if _, err := e.service.DeleteChannelGroup(ctx, hd.ID); !errors.Is(err, addons.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if got := e.placed(alpha); !slices.Contains(got, "Kid Zone HD #52 3 Children") {
		t.Errorf("alpha without the deleted group: %q", got)
	}
	groups, ungrouped, err := e.service.ChannelGroups(ctx)
	if err != nil || len(groups) != 2 || groups[0].ID != children.ID || groups[0].Position != 1 || groups[1].Channels != 2 || !ungrouped {
		t.Errorf("groups: %+v %v %v", groups, ungrouped, err)
	}
	// The line-up's admin page names each channel's groups.
	if c := byName(e.lineup(alpha), "News Prime"); !slices.Equal(c.Groups, []string{"Headlines"}) || c.InNoGroup {
		t.Errorf("a channel's groups: %+v", c)
	}
}

// Show in apps off leaves a channel out of what apps list while it keeps
// its groups and its number; turned on and off by channel, by search and
// by group. The channels of no group are left out once the server says
// so, and the groups change nothing of a user's own sources.
func TestShowInAppsAndChannelsOfNoGroup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, shared := t.Context(), addons.Shared()
	alpha, beta, list := groupedSources(t, e)
	headlines := must(e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Headlines", FirstNumber: new(100), Rules: []Rule{
		{Field: FieldName, Match: MatchStartsWith, Value: "news", IgnoreCase: true}}}))
	member := must(e.users.CreateUser(ctx, accounts.NewUser{Name: "member", Password: "correct horse"}))
	own := must(e.service.Add(ctx, addons.Personal(member.ID), NewSource{Name: "Mine", Account: Account{Kind: addons.KindM3U, URL: list.url}}, false)).ID

	toon := byName(e.lineup(alpha), "Toon Box")
	if !toon.ShowInApps {
		t.Fatalf("a channel shows in apps by default: %+v", toon)
	}
	if c := must(e.service.UpdateChannel(ctx, shared, alpha, toon.ID, ChannelChanges{ShowInApps: new(false)})); c.ShowInApps || !c.Shown {
		t.Errorf("Show in apps turned off: %+v", c)
	}
	if got := e.placed(alpha); !slices.Contains(got, "Toon Box #20 0 Kids (hidden)") {
		t.Errorf("a channel hidden from apps: %q", got)
	}
	if n, _ := must2(e.service.ListChannels(ctx, shared, alpha, ChannelFilter{Shown: new(false)})); n != 1 {
		t.Errorf("channels not shown in apps: %d", n)
	}
	if source := must(e.service.Source(ctx, shared, alpha)); source.Lineup.ShownChannels != 4 {
		t.Errorf("channels shown: %+v", source.Lineup)
	}
	// It still plays, for the recordings set on it.
	if streams, err := e.service.Streams(ctx, alpha, prefix(alpha)+toonKey(t, e, alpha)); err != nil || len(streams) != 1 {
		t.Errorf("a hidden channel's streams: %+v %v", streams, err)
	}

	// By search, counted first.
	matched, changed, err := e.service.BulkChannels(ctx, shared, alpha, Bulk{Q: "news", ShowInApps: new(false), DryRun: true})
	if err != nil || matched != 2 || changed != 0 {
		t.Errorf("counted: %d %d %v", matched, changed, err)
	}
	if _, changed, err = e.service.BulkChannels(ctx, shared, alpha, Bulk{Q: "news", ShowInApps: new(false)}); err != nil || changed != 2 {
		t.Errorf("by search: %d %v", changed, err)
	}
	if got := e.placed(alpha); !slices.Contains(got, "News Prime #100 1 Headlines (hidden)") {
		t.Errorf("a grouped channel hidden keeps its place: %q", got)
	}
	// By group: the channels it holds, in every source.
	matched, changed, err = e.service.ShowGroupInApps(ctx, headlines.ID, true, false)
	if err != nil || matched != 3 || changed != 2 {
		t.Errorf("shown by group: %d %d %v", matched, changed, err)
	}
	if matched, changed, err = e.service.ShowGroupInApps(ctx, headlines.ID, false, true); err != nil || matched != 3 || changed != 0 {
		t.Errorf("counted by group: %d %d %v", matched, changed, err)
	}
	if _, changed, _ = e.service.ShowGroupInApps(ctx, headlines.ID, false, false); changed != 3 {
		t.Errorf("hidden by group: %d", changed)
	}
	if got := e.placed(beta); !slices.Contains(got, "NEWS Beta #102 3 Headlines (hidden)") {
		t.Errorf("beta's grouped channel hidden: %q", got)
	}
	if _, _, err := e.service.ShowGroupInApps(ctx, accounts.ID{9}, true, false); !errors.Is(err, addons.ErrNotFound) {
		t.Errorf("an unknown group: %v", err)
	}
	if _, _, err := e.service.ShowGroupInApps(ctx, headlines.ID, true, false); err != nil {
		t.Fatal(err)
	}

	// The channels of no group, left out of apps.
	if err := e.service.SetUngroupedChannels(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got, want := e.placed(alpha), []string{"News Prime #100 1 Headlines", "News Late #101 2 Headlines", "Toon Box #20 0 Kids (hidden)",
		"Kid Zone HD #21 0 Kids (hidden)", "Sport Max #30 0 Sports (hidden)"}; !slices.Equal(got, want) {
		t.Errorf("alpha without the channels of no group:\n got %q\nwant %q", got, want)
	}
	if c := byName(e.lineup(alpha), "Sport Max"); !c.InNoGroup || len(c.Groups) != 0 || !c.ShowInApps {
		t.Errorf("a channel of no group: %+v", c)
	}
	// Apps list the two channels the group holds.
	if source := must(e.service.Source(ctx, shared, alpha)); source.Lineup.ShownChannels != 2 {
		t.Errorf("channels shown without the channels of no group: %+v", source.Lineup)
	}
	// A channel saved names its groups at once, as the arrangement does
	// once worked out again.
	late := byName(e.lineup(alpha), "News Late")
	if c := must(e.service.UpdateChannel(ctx, shared, alpha, late.ID, ChannelChanges{Name: &Nullable[string]{Value: new("News Later")}})); !slices.Equal(c.Groups, []string{"Headlines"}) || c.InNoGroup {
		t.Errorf("a channel saved: %+v", c)
	}
	summary := func(channels []Channel) []string {
		var result []string
		for _, c := range channels {
			result = append(result, fmt.Sprintf("%s %q %v", c.Name, c.Groups, c.InNoGroup))
		}
		return result
	}
	listed := summary(e.lineup(alpha))
	e.placed(alpha)
	if arranged := summary(e.lineup(alpha)); !slices.Equal(listed, arranged) || !slices.Contains(arranged, `Sport Max [] true`) {
		t.Errorf("the groups of a line-up saved:\n got %q\nwant %q", listed, arranged)
	}
	// The preview tells the channels whose own switch is off.
	preview := must(e.service.PreviewChannelGroup(ctx, GroupDraft{Rules: []Rule{{Field: FieldGroup, Match: MatchEquals, Value: "Kids"}}}))
	if preview.Count != 3 || len(preview.Channels) != 3 || !preview.Channels[0].Hidden || preview.Channels[1].Hidden || preview.Channels[0].SourceName != "Alpha" {
		t.Errorf("preview: %+v", preview)
	}
	// A user's own source is theirs: no group holds its channels.
	for _, line := range e.placed(own) {
		if strings.Contains(line, "Headlines") || strings.Contains(line, "(hidden)") {
			t.Errorf("a user's own channel placed: %q", line)
		}
	}
	if err := e.service.SetUngroupedChannels(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got := e.placed(alpha); !slices.Contains(got, "Sport Max #30 0 Sports") {
		t.Errorf("the channels of no group listed again: %q", got)
	}
}

// toonKey is the Stremio identifier's key of Toon Box.
func toonKey(t *testing.T, e env, source accounts.ID) string {
	t.Helper()
	metas, err := e.service.MappingChannels(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	for _, meta := range metas {
		if meta.Name == "Toon Box" {
			return strings.TrimPrefix(meta.ID, prefix(source))
		}
	}
	t.Fatal("no Toon Box")
	return ""
}

// A refresh that changes a source's channels changes what the groups
// hold, and so does an edit of a channel.
func TestChannelGroupsFollowRefreshes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, shared := t.Context(), addons.Shared()
	alpha, _, list := groupedSources(t, e)
	headlines := must(e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Headlines", Rules: []Rule{
		{Field: FieldName, Match: MatchStartsWith, Value: "news", IgnoreCase: true}}}))
	if headlines.Channels != 3 {
		t.Fatalf("held: %d", headlines.Channels)
	}
	list.set("#EXTM3U\n"+
		entry("News", "News Prime", "a1.ts", `tvg-chno="7"`, `tvg-id="prime.zz"`)+
		entry("Sports", "News of Sport", "a5.ts", `tvg-chno="30"`), 0)
	if err := e.service.Refresh(ctx, shared, alpha, false); err != nil {
		t.Fatal(err)
	}
	if got, want := e.placed(alpha), []string{"News Prime #7 1 Headlines", "News of Sport #30 2 Headlines"}; !slices.Equal(got, want) {
		t.Errorf("after the refresh:\n got %q\nwant %q", got, want)
	}
	if g := must(e.service.ChannelGroup(ctx, headlines.ID)); g.Channels != 3 {
		t.Errorf("held after the refresh: %d", g.Channels)
	}
	sport := byName(e.lineup(alpha), "News of Sport")
	must(e.service.UpdateChannel(ctx, shared, alpha, sport.ID, ChannelChanges{Name: &Nullable[string]{Value: new("Sport Max")}}))
	if got := e.placed(alpha); !slices.Contains(got, "Sport Max #30 0 Sports") {
		t.Errorf("after a rename: %q", got)
	}
	must(e.service.UpdateChannel(ctx, shared, alpha, sport.ID, ChannelChanges{Enabled: new(false)}))
	if g := must(e.service.ChannelGroup(ctx, headlines.ID)); g.Channels != 2 {
		t.Errorf("held after a channel turned off: %d", g.Channels)
	}
}

// A preview counts and lists what a draft's rules match among the
// channels Live TV keeps, the first ones in the group's order; it matches
// no more channels than its bound, and tells it stopped there, and tells a
// rule that cannot be used.
func TestChannelGroupPreviewIsBounded(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	body := "#EXTM3U\n"
	for i := range 30 {
		body += entry("All", fmt.Sprintf("Channel %02d", 30-i), fmt.Sprintf("%d.ts", i), fmt.Sprintf(`tvg-chno="%d"`, i+1))
	}
	list := newPlaylistServer(t, body)
	must(e.service.Add(ctx, addons.Shared(), NewSource{Name: "Many", Account: Account{Kind: addons.KindM3U, URL: list.url}}, false))
	draft := GroupDraft{Order: OrderName, Rules: []Rule{{Field: FieldName, Match: MatchStartsWith, Value: "Channel"}}}
	preview := must(e.service.PreviewChannelGroup(ctx, draft))
	if preview.Count != 30 || preview.Partial || len(preview.Channels) != previewChannels || preview.Channels[0].Name != "Channel 01" ||
		preview.Channels[19].Name != "Channel 20" || preview.Channels[0].Number != "30" {
		t.Errorf("preview: %d %v %+v", preview.Count, preview.Partial, preview.Channels)
	}
	preview = must(e.service.previewChannelGroup(ctx, draft, 25))
	if preview.Count != 25 || !preview.Partial || preview.Channels[0].Name != "Channel 06" {
		t.Errorf("bounded preview: %d %v %+v", preview.Count, preview.Partial, preview.Channels)
	}
	if preview = must(e.service.previewChannelGroup(ctx, draft, 30)); preview.Partial || preview.Count != 30 {
		t.Errorf("a bound of every channel: %d %v", preview.Count, preview.Partial)
	}
	draft.Rules = append(draft.Rules, Rule{Field: FieldName, Match: MatchRegex, Value: "a{2,1}"})
	var rule *RuleError
	if _, err := e.service.PreviewChannelGroup(ctx, draft); !errors.As(err, &rule) || rule.Index != 1 || rule.Message == "" {
		t.Errorf("an invalid rule: %v", err)
	}
}

// A preview the admin app leaves stops matching channels.
func TestALeftPreviewStops(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var body strings.Builder
	body.WriteString("#EXTM3U\n")
	for i := range 5000 {
		body.WriteString(entry("All", fmt.Sprintf("Channel %d", i), fmt.Sprintf("%d.ts", i)))
	}
	list := newPlaylistServer(t, body.String())
	source := must(e.service.Add(t.Context(), addons.Shared(), NewSource{Name: "Many", Account: Account{Kind: addons.KindM3U, URL: list.url}}, false))
	// A group arranges the channels, kept: the preview reads nothing more
	// and only matches them.
	must(e.service.CreateChannelGroup(t.Context(), GroupDraft{Name: "Some", Rules: []Rule{{Field: FieldName, Match: MatchEquals, Value: "Channel 1"}}}))
	must(e.service.Channels(t.Context(), source.ID))
	draft := GroupDraft{Rules: []Rule{{Field: FieldName, Match: MatchStartsWith, Value: "Channel"}}}
	if preview := must(e.service.PreviewChannelGroup(t.Context(), draft)); preview.Count != 5000 {
		t.Fatalf("preview: %d", preview.Count)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if preview, err := e.service.PreviewChannelGroup(ctx, draft); !errors.Is(err, context.Canceled) {
		t.Errorf("a preview left: %d %v", preview.Count, err)
	}
}

// A server's source turned off, on and removed in the addons changes what
// the groups hold, and where they place the other sources' channels.
func TestChannelGroupsFollowTheSources(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, shared := t.Context(), addons.Shared()
	alpha, beta, _ := groupedSources(t, e)
	headlines := must(e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Headlines", FirstNumber: new(100), Order: OrderName, Rules: []Rule{
		{Field: FieldName, Match: MatchStartsWith, Value: "news", IgnoreCase: true}}}))
	check := func(when, late string, held int) {
		t.Helper()
		if got := e.placed(alpha); !slices.Contains(got, late) {
			t.Errorf("%s: %q", when, got)
		}
		if g := must(e.service.ChannelGroup(ctx, headlines.ID)); g.Channels != held {
			t.Errorf("%s, held: %d", when, g.Channels)
		}
	}
	check("with both sources", "News Late #101 2 Headlines", 3)
	must(e.addons.SetEnabled(ctx, shared, beta, false))
	check("beta turned off", "News Late #100 1 Headlines", 2)
	must(e.addons.SetEnabled(ctx, shared, beta, true))
	check("beta turned on", "News Late #101 2 Headlines", 3)
	must(e.addons.Remove(ctx, shared, beta))
	check("beta removed", "News Late #100 1 Headlines", 2)
}
