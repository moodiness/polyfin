package iptv

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// linkedSources adds three sources carrying the same channel, Zeb, under
// the same guide identifier but for its case, and a channel of their own;
// alpha carries Zeb twice.
func linkedSources(t *testing.T, e env) (alpha, beta, gamma accounts.ID) {
	t.Helper()
	ctx := t.Context()
	add := func(name, list string) accounts.ID {
		server := newPlaylistServer(t, "#EXTM3U\n"+list)
		return must(e.service.Add(ctx, addons.Shared(), NewSource{Name: name, Account: Account{Kind: addons.KindM3U, URL: server.url}}, false)).ID
	}
	alpha = add("Alpha", entry("News", "Zeb One", "a1.ts", `tvg-id="zeb.zz"`, `tvg-chno="5"`)+
		entry("News", "Zeb One East", "a2.ts", `tvg-id="zeb.zz"`)+
		entry("Kids", "Orbe Junior", "a3.ts", `tvg-id="orbe.zz"`))
	beta = add("Beta", entry("Info", "ZEB 1 HD", "b1.ts", `tvg-id="ZEB.zz"`, `tvg-chno="40"`)+
		entry("Info", "Beta Talk", "b2.ts"))
	gamma = add("Gamma", entry("All", "Zeb (Gamma)", "c1.ts", `tvg-id="zeb.zz"`)+
		entry("All", "Orbe Gamma", "c2.ts", `tvg-id="orbe.zz"`))
	return alpha, beta, gamma
}

// links describes the channels a source shows as their links put them:
// "name" for one in no link, "name > others" for the first of a link,
// "name < first (hidden)" for the others.
func (e env) links(source accounts.ID) []string {
	e.t.Helper()
	metas, err := e.service.Channels(e.t.Context(), source)
	if err != nil {
		e.t.Fatal(err)
	}
	names := map[string]string{}
	var result []string
	for _, meta := range metas {
		line := meta.Name
		switch {
		case len(meta.Linked) > 0:
			others := make([]string, 0, len(meta.Linked))
			for _, id := range meta.Linked {
				others = append(others, e.name(id, names))
			}
			line += " > " + strings.Join(others, ", ")
		case meta.LinkedTo != "":
			line += " < " + e.name(meta.LinkedTo, names)
		}
		if meta.Hidden {
			line += " (hidden)"
		}
		result = append(result, line)
	}
	return result
}

// name is the name of a channel by its identifier.
func (e env) name(id string, names map[string]string) string {
	e.t.Helper()
	if name, ok := names[id]; ok {
		return name
	}
	key, ok := LinkedCatalog(id)
	if !ok {
		e.t.Fatalf("no source in %q", id)
	}
	meta, err := e.service.Meta(e.t.Context(), key.AddonID, id)
	if err != nil {
		e.t.Fatalf("%s: %v", id, err)
	}
	names[id] = meta.Name
	return meta.Name
}

// memberNames names the channels of a link, "!" before one passed over.
func memberNames(l ChannelLinks) []string {
	var names []string
	for _, m := range l.Members {
		name := m.Name
		if !m.Present {
			name = "!" + name
		}
		names = append(names, name)
	}
	return names
}

// An administrator links a channel to others of other sources, in order:
// the first leads, apps list it alone, and it names the others in order;
// the others name it and are left out. A new order moves the lead, a
// channel left out leaves the link, one turned off is passed over, and the
// link is undone. A link of two channels of one source, or that leaves
// the channel out, is refused.
func TestChannelsLinkedByHand(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	alpha, beta, gamma := linkedSources(t, e)
	zebA, zebB, zebC := byName(e.lineup(alpha), "Zeb One"), byName(e.lineup(beta), "ZEB 1 HD"), byName(e.lineup(gamma), "Zeb (Gamma)")
	east := byName(e.lineup(alpha), "Zeb One East")

	links, err := e.service.SetLinks(ctx, alpha, zebA.ID, []accounts.ID{zebB.ID, zebA.ID, zebC.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := memberNames(links); !slices.Equal(got, []string{"ZEB 1 HD", "Zeb One", "Zeb (Gamma)"}) || !links.Manual || links.Automatic ||
		links.Mode != LinksOff || links.Members[0].SourceName != "Beta" {
		t.Errorf("the link: %q %+v", got, links)
	}
	if got, want := e.links(beta), []string{"ZEB 1 HD > Zeb One, Zeb (Gamma)", "Beta Talk"}; !slices.Equal(got, want) {
		t.Errorf("beta:\n got %q\nwant %q", got, want)
	}
	if got, want := e.links(alpha), []string{"Zeb One < ZEB 1 HD (hidden)", "Zeb One East", "Orbe Junior"}; !slices.Equal(got, want) {
		t.Errorf("alpha:\n got %q\nwant %q", got, want)
	}
	if c := byName(e.lineup(gamma), "Zeb (Gamma)"); c.Link == nil || *c.Link != (LinkMark{Position: 3, Size: 3}) {
		t.Errorf("gamma's mark: %+v", c.Link)
	}
	if c := byName(e.lineup(alpha), "Orbe Junior"); c.Link != nil {
		t.Errorf("a channel in no link is marked: %+v", c.Link)
	}

	// Another order: alpha's leads, and gamma's leaves the link.
	if links, err = e.service.SetLinks(ctx, beta, zebB.ID, []accounts.ID{zebA.ID, zebB.ID}); err != nil {
		t.Fatal(err)
	}
	if got := memberNames(links); !slices.Equal(got, []string{"Zeb One", "ZEB 1 HD"}) {
		t.Errorf("the link reordered: %q", got)
	}
	if got, want := e.links(alpha), []string{"Zeb One > ZEB 1 HD", "Zeb One East", "Orbe Junior"}; !slices.Equal(got, want) {
		t.Errorf("alpha leading:\n got %q\nwant %q", got, want)
	}
	if got := e.links(gamma); !slices.Equal(got, []string{"Zeb (Gamma)", "Orbe Gamma"}) {
		t.Errorf("gamma left the link: %q", got)
	}

	// The first channel turned off: the next leads, and the link shows it
	// passed over.
	if _, err := e.service.UpdateChannel(ctx, addons.Shared(), alpha, zebA.ID, ChannelChanges{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	if got := e.links(beta); !slices.Equal(got, []string{"ZEB 1 HD", "Beta Talk"}) {
		t.Errorf("a link of one channel on is none: %q", got)
	}
	if links, err = e.service.LinksOf(ctx, beta, zebB.ID); err != nil || !slices.Equal(memberNames(links), []string{"!Zeb One", "ZEB 1 HD"}) {
		t.Errorf("the link with its first off: %q %v", memberNames(links), err)
	}
	if _, err := e.service.UpdateChannel(ctx, addons.Shared(), alpha, zebA.ID, ChannelChanges{Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}

	for _, refused := range []struct {
		channels []accounts.ID
		err      error
	}{
		{[]accounts.ID{zebA.ID, east.ID}, ErrLinkSameSource},
		{[]accounts.ID{zebB.ID, zebC.ID}, ErrInvalidLink},
		{[]accounts.ID{zebA.ID, zebA.ID}, ErrInvalidLink},
		{[]accounts.ID{zebA.ID, {9}}, ErrInvalidLink},
	} {
		if _, err := e.service.SetLinks(ctx, alpha, zebA.ID, refused.channels); !errors.Is(err, refused.err) {
			t.Errorf("%v: %v", refused.channels, err)
		}
	}

	// Undone, the channels are in no link again.
	if links, err = e.service.ResetLinks(ctx, alpha, zebA.ID); err != nil || len(links.Members) != 1 || links.Manual {
		t.Errorf("undone: %+v %v", links, err)
	}
	if got := e.links(alpha); !slices.Equal(got, []string{"Zeb One", "Zeb One East", "Orbe Junior"}) {
		t.Errorf("alpha unlinked: %q", got)
	}
}

// Channels of the same guide identifier, whatever its case, are linked on
// their own once the server says so: across the sources in their order,
// the first of each source; or within each channel group. A channel an
// administrator linked, or kept alone, is not; a user's own source is
// never linked.
func TestChannelsLinkedByGuide(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	alpha, beta, gamma := linkedSources(t, e)
	owner := must(e.users.CreateUser(ctx, accounts.NewUser{Name: "owner", Password: "correct horse"})).ID
	mine := must(e.service.Add(ctx, addons.Personal(owner), NewSource{Name: "Mine", Account: Account{Kind: addons.KindM3U,
		URL: newPlaylistServer(t, "#EXTM3U\n"+entry("Own", "Zeb Own", "d1.ts", `tvg-id="zeb.zz"`)).url}}, false)).ID

	if err := e.service.SetAutomaticLinks(ctx, "sometimes"); !errors.Is(err, ErrInvalidLinkMode) {
		t.Errorf("an unknown mode: %v", err)
	}
	if err := e.service.SetAutomaticLinks(ctx, LinksAcross); err != nil {
		t.Fatal(err)
	}
	if got, want := e.links(alpha), []string{"Zeb One > ZEB 1 HD, Zeb (Gamma)", "Zeb One East", "Orbe Junior > Orbe Gamma"}; !slices.Equal(got, want) {
		t.Errorf("alpha:\n got %q\nwant %q", got, want)
	}
	if got := e.links(gamma); !slices.Equal(got, []string{"Zeb (Gamma) < Zeb One (hidden)", "Orbe Gamma < Orbe Junior (hidden)"}) {
		t.Errorf("gamma: %q", got)
	}
	if got := e.links(mine); !slices.Equal(got, []string{"Zeb Own"}) {
		t.Errorf("a user's own source: %q", got)
	}
	zebB := byName(e.lineup(beta), "ZEB 1 HD")
	if links, err := e.service.LinksOf(ctx, beta, zebB.ID); err != nil || !links.Automatic || links.Manual || links.Mode != LinksAcross {
		t.Errorf("an automatic link: %+v %v", links, err)
	}
	if c := byName(e.lineup(beta), "ZEB 1 HD"); c.Link == nil || *c.Link != (LinkMark{Position: 2, Size: 3, Automatic: true}) {
		t.Errorf("beta's mark: %+v", c.Link)
	}

	// Beta's kept alone: the others stay linked.
	if _, err := e.service.SetLinks(ctx, beta, zebB.ID, []accounts.ID{zebB.ID}); err != nil {
		t.Fatal(err)
	}
	if got := e.links(alpha)[0]; got != "Zeb One > Zeb (Gamma)" {
		t.Errorf("a channel kept alone: %q", got)
	}
	if links, _ := e.service.LinksOf(ctx, beta, zebB.ID); !links.Manual || links.Automatic || len(links.Members) != 1 {
		t.Errorf("kept alone: %+v", links)
	}

	// Within the groups: the channels a group holds alone.
	if _, err := e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Kids", Rules: []Rule{{Field: FieldName, Match: MatchContains, Value: "Orbe"}}}); err != nil {
		t.Fatal(err)
	}
	if err := e.service.SetAutomaticLinks(ctx, LinksInGroups); err != nil {
		t.Fatal(err)
	}
	if got, want := e.links(alpha), []string{"Zeb One", "Zeb One East", "Orbe Junior > Orbe Gamma"}; !slices.Equal(got, want) {
		t.Errorf("within the groups:\n got %q\nwant %q", got, want)
	}

	// Off again: no link but the administrators'.
	if err := e.service.SetAutomaticLinks(ctx, LinksOff); err != nil {
		t.Fatal(err)
	}
	if got := e.links(gamma); !slices.Equal(got, []string{"Zeb (Gamma)", "Orbe Gamma"}) {
		t.Errorf("off: %q", got)
	}

	// An automatic link is led by a channel apps list: one with Show in
	// apps on, placed by a group while the channels of no group are left
	// out. The other copy stays a source.
	zebListed := func(lines []string) bool {
		return slices.ContainsFunc(lines, func(s string) bool {
			name, _, _ := strings.Cut(s, " >")
			name, _, _ = strings.Cut(name, " <")
			return name == "Zeb One" || name == "ZEB 1 HD" || name == "Zeb (Gamma)"
		})
	}
	t.Run("first channel off in apps", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		ctx := t.Context()
		alpha, beta, gamma := linkedSources(t, e)
		zebA := byName(e.lineup(alpha), "Zeb One")
		if _, err := e.service.UpdateChannel(ctx, addons.Shared(), alpha, zebA.ID, ChannelChanges{ShowInApps: new(false)}); err != nil {
			t.Fatal(err)
		}
		if err := e.service.SetAutomaticLinks(ctx, LinksAcross); err != nil {
			t.Fatal(err)
		}
		listed := slices.Concat(e.listedNames(alpha), e.listedNames(beta), e.listedNames(gamma))
		if !zebListed(listed) {
			t.Errorf("no Zeb channel is listed: %q", listed)
		}
		if got := e.links(beta)[0]; got != "ZEB 1 HD > Zeb One, Zeb (Gamma)" {
			t.Errorf("beta's copy leads: %q", got)
		}
	})
	t.Run("first channel in no group", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		ctx := t.Context()
		alpha, beta, gamma := linkedSources(t, e)
		if _, err := e.service.CreateChannelGroup(ctx, GroupDraft{Name: "Info", Rules: []Rule{{Field: FieldSource, Match: MatchEquals, Value: "Beta"}}}); err != nil {
			t.Fatal(err)
		}
		if err := e.service.SetUngroupedChannels(ctx, false); err != nil {
			t.Fatal(err)
		}
		if err := e.service.SetAutomaticLinks(ctx, LinksAcross); err != nil {
			t.Fatal(err)
		}
		listed := slices.Concat(e.listedNames(alpha), e.listedNames(beta), e.listedNames(gamma))
		if !zebListed(listed) {
			t.Errorf("no Zeb channel is listed: %q", listed)
		}
	})
}

// listedNames names the channels apps list of a source: those not hidden.
func (e env) listedNames(source accounts.ID) []string {
	var names []string
	for _, line := range e.links(source) {
		if !strings.HasSuffix(line, "(hidden)") {
			names = append(names, line)
		}
	}
	return names
}

// The links of the server's channels are worked out from the line-ups and
// the settings alone: a link of channels of one source each, in their
// sources' order, an automatic link one channel of each source.
func TestLinkChannels(t *testing.T) {
	t.Parallel()
	a, b := accounts.ID{1}, accounts.ID{2}
	meta := func(source accounts.ID, key, guide string) stremio.Meta {
		return stremio.Meta{ID: prefix(source) + key, GuideID: guide}
	}
	sources := []addons.Addon{{ID: a}, {ID: b}}
	raw := map[accounts.ID][]stremio.Meta{
		a: {meta(a, "1", "x"), meta(a, "2", "x"), meta(a, "3", "")},
		b: {meta(b, "1", " X "), meta(b, "2", "")},
	}
	links := linkChannels(&groupSettings{autoLinks: LinksAcross}, sources, raw, nil, nil)
	lead, follower := links[channelRef{a, "1"}], links[channelRef{b, "1"}]
	if lead.link == nil || lead.link != follower.link || lead.at != 0 || follower.at != 1 || len(lead.link.members) != 2 || !lead.link.automatic {
		t.Errorf("automatic: %+v %+v", lead, follower)
	}
	if _, ok := links[channelRef{a, "2"}]; ok {
		t.Error("a second channel of a source was linked")
	}
	manual := linkChannels(&groupSettings{autoLinks: LinksOff, links: []storedLink{{members: []channelRef{{b, "2"}, {a, "3"}, {b, "9"}}}}},
		sources, raw, nil, nil)
	if l := manual[channelRef{b, "2"}]; l.link == nil || l.at != 0 || len(l.link.members) != 2 || l.link.automatic {
		t.Errorf("by hand: %+v", l)
	}
	if none := linkChannels(&groupSettings{autoLinks: LinksOff}, sources, raw, nil, nil); none != nil {
		t.Errorf("no link: %+v", none)
	}
}
