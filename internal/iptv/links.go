package iptv

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Linked channels.
//
// A channel of the server's sources may be served by channels of other
// sources too, as when two providers carry it: an administrator links
// them by hand, in order, or Polyfin links the channels of the same guide
// identifier on its own (live_tv_links), within a channel group or across
// the sources. The first channel of a link present in the line-ups leads
// it: apps list it alone, numbered and grouped as it is, and play the
// others' streams after its own (see the library's linked sources). The
// others are left out of what apps list, as a channel whose Show in apps
// is off, and still play for the recordings set on them. A user's own
// sources are never linked.
//
// Links are worked out with the channel groups' arrangement (see arrange),
// once when Live TV first reads the channels after a change: apps'
// requests never match a channel to another.

// How channels are linked on their own: never, within each channel group
// by the same guide identifier, or across the server's sources by it.
const (
	LinksOff      = "off"
	LinksInGroups = "group"
	LinksAcross   = "all"
)

// maxLinkMembers bounds the channels of a link.
const maxLinkMembers = 10

var (
	// ErrInvalidLinkMode reports a mode of automatic links that is none of
	// LinksOff, LinksInGroups and LinksAcross.
	ErrInvalidLinkMode = errors.New("channels are linked automatically within groups, across sources, or not")
	// ErrInvalidLink reports a link that does not name the channel edited
	// among 1 to 10 channels of the server's sources, each once.
	ErrInvalidLink = errors.New("a link names the channel and up to 9 others of the server's sources, each once")
	// ErrLinkSameSource reports a link of two channels of one source.
	ErrLinkSameSource = errors.New("a link has one channel per source")
)

// storedLink is a link an administrator made: its channels in order.
type storedLink struct {
	id      accounts.ID
	members []channelRef
}

// channelLink is a link the arrangement keeps: its channels present in
// the line-ups, in order, the first leading; automatic tells one Polyfin
// made by the guide identifier.
type channelLink struct {
	members   []channelRef
	automatic bool
}

// linkPlace is where a link puts a channel: the link, and the channel's
// place in it from 0.
type linkPlace struct {
	link *channelLink
	at   int
}

// readLinks reads the links administrators made, in order.
func (s *Service) readLinks(ctx context.Context) ([]storedLink, error) {
	rows, err := s.db.Query(ctx, "SELECT link_id, addon_id, channel_id FROM live_channel_links ORDER BY link_id, position")
	if err != nil {
		return nil, err
	}
	var links []storedLink
	var id accounts.ID
	var ref channelRef
	_, err = pgx.ForEachRow(rows, []any{&id, &ref.source, &ref.key}, func() error {
		if n := len(links); n == 0 || links[n-1].id != id {
			links = append(links, storedLink{id: id})
		}
		links[len(links)-1].members = append(links[len(links)-1].members, ref)
		return nil
	})
	return links, err
}

// linkChannels works out the links of the server's channels: those the
// administrators made, of the channels present, then, by settings'
// automatic links, those of the same guide identifier, without case,
// among the channels in no link of an administrator's: within each
// channel group (members, by group, the first group holding a channel
// linking it), or across the sources, by their order and their
// line-ups'. An automatic link takes one channel of each source, the
// first, and is led by the first of them apps list: on in apps, and
// placed in a group (at) unless the channels of no group are listed. A
// link of fewer than two channels present is none.
func linkChannels(settings *groupSettings, sources []addons.Addon, raw map[accounts.ID][]stremio.Meta, members [][]member,
	at map[channelRef]placement) map[channelRef]linkPlace {
	if !settings.linksActive() {
		return nil
	}
	manual := map[channelRef]bool{}
	for _, l := range settings.links {
		for _, ref := range l.members {
			manual[ref] = true
		}
	}
	// One pass over the channels: those of the administrators' links
	// present, and, for the automatic links, the guide identifier of
	// those in none.
	present := make(map[channelRef]bool, len(manual))
	listed := map[channelRef]bool{}
	guides := map[channelRef]string{}
	across := map[string][]channelRef{}
	var acrossOrder []string
	for _, src := range sources {
		p := prefix(src.ID)
		metas := raw[src.ID]
		for i := range metas {
			ref := channelRef{src.ID, strings.TrimPrefix(metas[i].ID, p)}
			if manual[ref] {
				present[ref] = true
				continue
			}
			guide := strings.ToLower(strings.TrimSpace(metas[i].GuideID))
			if guide != "" && settings.autoLinks != LinksOff {
				_, grouped := at[ref]
				listed[ref] = !metas[i].Hidden && (settings.ungrouped || grouped)
			}
			switch {
			case guide == "" || settings.autoLinks == LinksOff:
			case settings.autoLinks == LinksAcross:
				if _, ok := across[guide]; !ok {
					acrossOrder = append(acrossOrder, guide)
				}
				across[guide] = append(across[guide], ref)
			default:
				guides[ref] = guide
			}
		}
	}
	placed := map[channelRef]linkPlace{}
	add := func(refs []channelRef, automatic bool) {
		if len(refs) < 2 {
			return
		}
		link := &channelLink{members: refs, automatic: automatic}
		for at, ref := range refs {
			placed[ref] = linkPlace{link, at}
		}
	}
	for _, l := range settings.links {
		add(slices.DeleteFunc(slices.Clone(l.members), func(ref channelRef) bool { return !present[ref] }), false)
	}
	// oneEach keeps the first channel of each source.
	oneEach := func(refs []channelRef) []channelRef {
		seen := map[accounts.ID]bool{}
		return slices.DeleteFunc(refs, func(ref channelRef) bool {
			if seen[ref.source] {
				return true
			}
			seen[ref.source] = true
			return false
		})
	}
	// automatic adds an automatic link of refs, one of each source, led
	// by the first channel apps list: a hidden channel stays a source,
	// second.
	automatic := func(refs []channelRef) {
		refs = oneEach(refs)
		if i := slices.IndexFunc(refs, func(r channelRef) bool { return listed[r] }); i > 0 {
			refs = slices.Concat(refs[i:i+1], refs[:i], refs[i+1:])
		}
		add(refs, true)
	}
	switch settings.autoLinks {
	case LinksAcross:
		for _, guide := range acrossOrder {
			automatic(across[guide])
		}
	case LinksInGroups:
		for _, held := range members {
			buckets := map[string][]channelRef{}
			var order []string
			// The group's channels by the sources' order and their
			// line-ups', whatever order the group lists them in.
			byLineup := slices.SortedFunc(slices.Values(held), func(a, b member) int { return cmp.Compare(a.seq, b.seq) })
			for _, m := range byLineup {
				guide, ok := guides[m.ref]
				if !ok {
					continue
				}
				if _, linked := placed[m.ref]; linked {
					continue
				}
				if _, ok := buckets[guide]; !ok {
					order = append(order, guide)
				}
				buckets[guide] = append(buckets[guide], m.ref)
			}
			for _, guide := range order {
				automatic(buckets[guide])
			}
		}
	}
	return placed
}

// linkedIDs sets, on the channels of source placed (see arrange), the
// identifiers of the channels of their link: the others', in order, on
// the first; the first's on the others, which apps leave out.
func linkedIDs(links map[channelRef]linkPlace, source accounts.ID, placed []stremio.Meta) {
	if len(links) == 0 {
		return
	}
	p := prefix(source)
	for i := range placed {
		meta := &placed[i]
		lp, ok := links[channelRef{source, strings.TrimPrefix(meta.ID, p)}]
		if !ok {
			continue
		}
		if lp.at > 0 {
			lead := lp.link.members[0]
			meta.LinkedTo, meta.Hidden = prefix(lead.source)+lead.key, true
			continue
		}
		meta.Linked = make([]string, 0, len(lp.link.members)-1)
		for _, ref := range lp.link.members[1:] {
			meta.Linked = append(meta.Linked, prefix(ref.source)+ref.key)
		}
	}
}

// LinkedCatalog returns the live TV catalog that lists a channel of a
// link, by the identifier its meta gives (see stremio.Meta.Linked).
func LinkedCatalog(id string) (addons.LibraryKey, bool) {
	rest, ok := strings.CutPrefix(id, IDPrefix)
	if !ok {
		return addons.LibraryKey{}, false
	}
	text, _, _ := strings.Cut(rest, ":")
	source, err := accounts.ParseID(text)
	if err != nil {
		return addons.LibraryKey{}, false
	}
	return addons.LibraryKey{AddonID: source, CatalogType: "tv", CatalogID: catalogID}, true
}

// LinkMember is a channel of a link, as the admin app shows it: its
// source, its item identifier and Stremio identifier, its name and
// number, and whether its line-up lists it (Present): a channel turned
// off, or of a source turned off, is passed over.
type LinkMember struct {
	Source     accounts.ID
	SourceName string
	Channel    accounts.ID
	StremioID  string
	Name       string
	Number     string
	Present    bool
}

// ChannelLinks is the link of a channel: its channels in order, the
// channel itself among them, alone when it is in none; Automatic tells a
// link Polyfin made, Manual one an administrator made, which may keep the
// channel alone out of the automatic links; Mode is how channels are
// linked on their own.
type ChannelLinks struct {
	Members   []LinkMember
	Automatic bool
	Manual    bool
	Mode      string
}

// LinkMark is what the channel list tells of a linked channel: its place
// in its link from 1, how many channels the link has, and whether Polyfin
// made it.
type LinkMark struct {
	Position, Size int
	Automatic      bool
}

// linksActive reports whether settings may link channels.
func (g *groupSettings) linksActive() bool {
	return g.autoLinks != LinksOff || slices.ContainsFunc(g.links, func(l storedLink) bool { return len(l.members) > 1 })
}

// serverLinks returns the links of the server's channels, worked out with
// the arrangement, the settings, and whether source is one of the
// server's sources the arrangement places; no link while settings link
// no channel.
func (s *Service) serverLinks(ctx context.Context, source accounts.ID) (map[channelRef]linkPlace, *groupSettings, bool, error) {
	settings, err := s.channelGroupSettings(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	if !settings.linksActive() {
		return nil, settings, false, nil
	}
	s.checkArrangement(ctx)
	a, err := s.arrange(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	return a.links, a.settings, a.server[source], nil
}

// channelLinksOf marks a source's channels that are linked (see LinkMark).
func (s *Service) channelLinksOf(ctx context.Context, source accounts.ID, channels []Channel) error {
	links, _, server, err := s.serverLinks(ctx, source)
	if err != nil || !server {
		return err
	}
	for i := range channels {
		c := &channels[i]
		if lp, ok := links[channelRef{source, c.key}]; ok {
			c.Link = &LinkMark{Position: lp.at + 1, Size: len(lp.link.members), Automatic: lp.link.automatic}
		}
	}
	return nil
}

// serverSource tells whether a source is an IPTV source of the server,
// turned on or not, and its name.
func (s *Service) serverSource(ctx context.Context, source accounts.ID) (string, bool, error) {
	a, err := s.addons.InScope(ctx, addons.Shared(), source)
	if errors.Is(err, addons.ErrNotFound) || err == nil && !a.IPTV() {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return a.Name(), true, nil
}

// LinksOf describes the link of a channel of one of the server's sources,
// by its item identifier (see ChannelLinks).
func (s *Service) LinksOf(ctx context.Context, source, channel accounts.ID) (ChannelLinks, error) {
	if _, ok, err := s.serverSource(ctx, source); err != nil {
		return ChannelLinks{}, err
	} else if !ok {
		return ChannelLinks{}, addons.ErrNotFound
	}
	var key string
	err := s.db.QueryRow(ctx, "SELECT id FROM iptv_lineup WHERE addon_id = $1 AND item_id = $2", source, channel).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChannelLinks{}, addons.ErrNotFound
	}
	if err != nil {
		return ChannelLinks{}, err
	}
	links, settings, _, err := s.serverLinks(ctx, source)
	if err != nil {
		return ChannelLinks{}, err
	}
	self := channelRef{source, key}
	result := ChannelLinks{Mode: settings.autoLinks}
	refs := []channelRef{self}
	if lp, ok := links[self]; ok {
		refs, result.Automatic = lp.link.members, lp.link.automatic
	}
	// A link of the administrator's shows its channels gone or off too,
	// passed over.
	if i := slices.IndexFunc(settings.links, func(l storedLink) bool { return slices.Contains(l.members, self) }); i >= 0 {
		refs, result.Manual = settings.links[i].members, true
	}
	result.Members, err = s.linkMembers(ctx, refs)
	return result, err
}

// linkMembers describes the channels refs names, in order: those present
// are turned on, shown by their line-up, of a source turned on.
func (s *Service) linkMembers(ctx context.Context, refs []channelRef) ([]LinkMember, error) {
	sources, keys := make([]accounts.ID, len(refs)), make([]string, len(refs))
	for i, ref := range refs {
		sources[i], keys[i] = ref.source, ref.key
	}
	rows, err := s.db.Query(ctx, `SELECT l.addon_id, l.id, l.item_id, coalesce(l.name, l.provider_name),
		coalesce(l.number::text, nullif(l.provider_guide_number, ''), l.provider_number::text, ''), i.live_tv AND `+shownSQL+`
		FROM unnest($1::uuid[], $2::text[]) WITH ORDINALITY AS r (addon_id, id, n)
		JOIN iptv_lineup l ON l.addon_id = r.addon_id AND l.id = r.id
		JOIN iptv_sources i ON i.addon_id = l.addon_id
		JOIN iptv_categories c ON c.id = coalesce(l.moved_to, l.category_id)
		ORDER BY r.n`, sources, keys)
	if err != nil {
		return nil, err
	}
	members, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (LinkMember, error) {
		var m LinkMember
		var key string
		err := row.Scan(&m.Source, &key, &m.Channel, &m.Name, &m.Number, &m.Present)
		m.StremioID = prefix(m.Source) + key
		return m, err
	})
	if err != nil {
		return nil, err
	}
	server, _, err := s.serverSources(ctx)
	if err != nil {
		return nil, err
	}
	for i := range members {
		m := &members[i]
		at := slices.IndexFunc(server, func(a addons.Addon) bool { return a.ID == m.Source })
		if at >= 0 {
			m.SourceName = server[at].Name()
		} else if name, _, err := s.serverSource(ctx, m.Source); err == nil {
			m.SourceName = name
		}
		m.Present = m.Present && at >= 0
	}
	return members, nil
}

// SetLinks links a channel of one of the server's sources to others, by
// their item identifiers in order, the channel among them: they leave
// the links they were in. The channel alone keeps it out of the automatic
// links.
func (s *Service) SetLinks(ctx context.Context, source, channel accounts.ID, channels []accounts.ID) (ChannelLinks, error) {
	if len(channels) == 0 || len(channels) > maxLinkMembers || !slices.Contains(channels, channel) {
		return ChannelLinks{}, ErrInvalidLink
	}
	seen := map[accounts.ID]bool{}
	for _, id := range channels {
		if seen[id] {
			return ChannelLinks{}, ErrInvalidLink
		}
		seen[id] = true
	}
	list, err := s.addons.Addons(ctx, addons.Shared())
	if err != nil {
		return ChannelLinks{}, err
	}
	server := map[accounts.ID]bool{}
	for _, a := range list {
		if a.IPTV() {
			server[a.ID] = true
		}
	}
	if !server[source] {
		return ChannelLinks{}, addons.ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT l.addon_id, l.id FROM unnest($1::uuid[]) WITH ORDINALITY AS r (item_id, n)
			JOIN iptv_lineup l ON l.item_id = r.item_id ORDER BY r.n`, channels)
		if err != nil {
			return err
		}
		refs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (channelRef, error) {
			var ref channelRef
			return ref, row.Scan(&ref.source, &ref.key)
		})
		if err != nil {
			return err
		}
		if len(refs) != len(channels) {
			return ErrInvalidLink
		}
		sources := map[accounts.ID]bool{}
		for _, ref := range refs {
			if !server[ref.source] {
				return ErrInvalidLink
			}
			if sources[ref.source] {
				return ErrLinkSameSource
			}
			sources[ref.source] = true
		}
		sourceIDs, keys := make([]accounts.ID, len(refs)), make([]string, len(refs))
		for i, ref := range refs {
			sourceIDs[i], keys[i] = ref.source, ref.key
		}
		// The channel's former link goes, and the channels leave theirs.
		if _, err := tx.Exec(ctx, `DELETE FROM live_channel_links WHERE link_id IN (SELECT k.link_id FROM live_channel_links k
			JOIN iptv_lineup l ON l.addon_id = k.addon_id AND l.id = k.channel_id WHERE l.item_id = $1)`, channel); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM live_channel_links k USING unnest($1::uuid[], $2::text[]) AS r (addon_id, id)
			WHERE k.addon_id = r.addon_id AND k.channel_id = r.id`, sourceIDs, keys); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO live_channel_links (link_id, addon_id, channel_id, position)
			SELECT l.id, r.addon_id, r.id, r.n FROM unnest($1::uuid[], $2::text[]) WITH ORDINALITY AS r (addon_id, id, n),
			(SELECT gen_random_uuid() AS id) l`, sourceIDs, keys)
		return err
	})
	if err != nil {
		return ChannelLinks{}, err
	}
	s.groupsChanged()
	return s.LinksOf(ctx, source, channel)
}

// ResetLinks undoes the link an administrator made of a channel: its
// channels are linked automatically again, as the setting does.
func (s *Service) ResetLinks(ctx context.Context, source, channel accounts.ID) (ChannelLinks, error) {
	if _, ok, err := s.serverSource(ctx, source); err != nil {
		return ChannelLinks{}, err
	} else if !ok {
		return ChannelLinks{}, addons.ErrNotFound
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM live_channel_links WHERE link_id IN (SELECT k.link_id FROM live_channel_links k
		JOIN iptv_lineup l ON l.addon_id = k.addon_id AND l.id = k.channel_id WHERE l.addon_id = $1 AND l.item_id = $2)`, source, channel); err != nil {
		return ChannelLinks{}, err
	}
	s.groupsChanged()
	return s.LinksOf(ctx, source, channel)
}

// SetAutomaticLinks sets how channels are linked on their own.
func (s *Service) SetAutomaticLinks(ctx context.Context, mode string) error {
	if mode != LinksOff && mode != LinksInGroups && mode != LinksAcross {
		return ErrInvalidLinkMode
	}
	if _, err := s.db.Exec(ctx, "UPDATE settings SET live_tv_links = $1", mode); err != nil {
		return err
	}
	s.groupsChanged()
	return nil
}

// AutomaticLinks tells how channels are linked on their own.
func (s *Service) AutomaticLinks(ctx context.Context) (string, error) {
	settings, err := s.channelGroupSettings(ctx)
	if err != nil {
		return "", err
	}
	return settings.autoLinks, nil
}

// LinkCandidate is a channel a link may add: its source, its item
// identifier, its name, number and guide identifier.
type LinkCandidate struct {
	Source     accounts.ID
	SourceName string
	Channel    accounts.ID
	Name       string
	Number     string
	GuideID    string
}

// maxLinkCandidates bounds the channels a search for a link lists.
const maxLinkCandidates = 20

// LinkCandidates lists the channels of the server's other sources whose
// name or guide identifier holds q, folded, for a link of a channel of
// source: maxLinkCandidates at most, in the sources' order and their
// line-ups'. An empty q lists those of the channel's guide identifier.
func (s *Service) LinkCandidates(ctx context.Context, source, channel accounts.ID, q string) ([]LinkCandidate, error) {
	var guide string
	err := s.db.QueryRow(ctx, "SELECT guide_id FROM iptv_lineup WHERE addon_id = $1 AND item_id = $2", source, channel).Scan(&guide)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, addons.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	folded := Fold(strings.TrimSpace(q))
	guide = strings.ToLower(strings.TrimSpace(guide))
	if folded == "" && guide == "" {
		return []LinkCandidate{}, nil
	}
	var refs []channelRef
	found := []LinkCandidate{}
	if _, err := s.forEachCandidate(ctx, 0, func(c *candidate) {
		if c.source == source || len(found) >= maxLinkCandidates {
			return
		}
		id := strings.ToLower(c.meta.GuideID)
		if folded == "" && id != guide || folded != "" && !strings.Contains(Fold(c.meta.Name), folded) && !strings.Contains(id, folded) {
			return
		}
		refs = append(refs, channelRef{c.source, c.key})
		found = append(found, LinkCandidate{Source: c.source, SourceName: c.sourceName, Name: c.meta.Name, Number: c.number, GuideID: c.meta.GuideID})
	}); err != nil || len(found) == 0 {
		return found, err
	}
	sources, keys := make([]accounts.ID, len(refs)), make([]string, len(refs))
	for i, ref := range refs {
		sources[i], keys[i] = ref.source, ref.key
	}
	rows, err := s.db.Query(ctx, `SELECT l.item_id FROM unnest($1::uuid[], $2::text[]) WITH ORDINALITY AS r (addon_id, id, n)
		JOIN iptv_lineup l ON l.addon_id = r.addon_id AND l.id = r.id ORDER BY r.n`, sources, keys)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
	if err != nil || len(items) != len(found) {
		return []LinkCandidate{}, err
	}
	for i := range found {
		found[i].Channel = items[i]
	}
	return found, nil
}
