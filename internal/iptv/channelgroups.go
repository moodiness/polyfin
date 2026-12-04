package iptv

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Channel groups.
//
// Administrators make channel groups across the server's IPTV sources: a
// group holds the channels its rules match, of every enabled source of
// the server, in the order the group gives them, numbered from its first
// number when it has one. Apps list a group as they list a category: the
// channels of the groups come first, group after group, each channel once,
// in its first group, showing every group that holds it as its genres;
// then the other channels, in their sources' categories, unless the
// server leaves the channels of no group out of apps (live_tv_ungrouped).
// A user's own sources are theirs: no group holds their channels.
//
// Which channels a group holds is worked out from the line-ups of the
// server's sources, once, when Live TV first reads them after a line-up
// or a group changed (see arrange), and kept with the channels each
// source shows: apps' requests read it as they read the channels, and
// never match a rule. The line-ups are kept as read, so that a change of
// the groups places their channels again in memory; a source's line-up
// is read again once it changed. A channel a group numbers keeps that
// number however a user's channel rule hides the channels around it, as
// places do.
//
// A channel whose Show in apps is off (show_in_apps) stays in its groups
// and keeps its number, but is left out of what apps list, as a user's
// channel rule leaves a channel out; it still plays for the recordings
// set on it.

// Errors of channel group edits.
var (
	ErrInvalidGroupName   = errors.New("channel group names are 1 to 64 printable characters")
	ErrGroupNameTaken     = errors.New("another channel group has this name")
	ErrInvalidGroupNumber = errors.New("a channel group's first number is from 1 to 99999")
	ErrInvalidGroupOrder  = errors.New("a channel group orders its channels by line-up, name or number")
	ErrInvalidGroupsOrder = errors.New("the order must list every channel group once")
	ErrTooManyRules       = errors.New("a channel group has at most 30 rules")
)

// RuleError reports a rule of a channel group that cannot be used: the
// one at Index, for Reason (invalid_rule_field, invalid_rule_match,
// invalid_rule_value or invalid_regex), and Message, the regular
// expression's error for invalid_regex.
type RuleError struct {
	Index   int
	Reason  string
	Message string
}

func (e *RuleError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("rule %d: %s", e.Index+1, e.Message)
	}
	return fmt.Sprintf("rule %d: %s", e.Index+1, e.Reason)
}

// The fields a rule matches: the channel's name, its category (its name or
// the provider's group it was made from), its guide identifier, its number
// as its source gives it, and its source's name.
const (
	FieldName   = "name"
	FieldGroup  = "group"
	FieldGuide  = "guide"
	FieldNumber = "number"
	FieldSource = "source"
)

// How a rule matches a field: holding its value, starting with it, being
// it, or by a regular expression (Go's RE2 syntax).
const (
	MatchContains   = "contains"
	MatchStartsWith = "startsWith"
	MatchEquals     = "equals"
	MatchRegex      = "regex"
)

// How a group orders its channels: by its sources' order and their
// line-ups', by name, or by number; each then by line-up.
const (
	OrderLineup = "lineup"
	OrderName   = "name"
	OrderNumber = "number"
)

const (
	maxGroupRules = 30
	maxRuleValue  = 200
	// previewChannels is how many channels a preview lists, and
	// previewEvaluated how many channels at most it matches its rules
	// against, beyond which it counts no further.
	previewChannels  = 20
	previewEvaluated = 200_000
)

// Rule is a rule of a channel group, as stored.
type Rule struct {
	Field      string `json:"field"`
	Match      string `json:"match"`
	Value      string `json:"value"`
	IgnoreCase bool   `json:"ignoreCase,omitempty"`
	Exclude    bool   `json:"exclude,omitempty"`
}

// GroupDraft is what an administrator sets of a channel group. A channel
// is held when it matches one of the rules that are no exclusion (every
// one with MatchAll) and none of the exclusions; a group without such a
// rule holds none.
type GroupDraft struct {
	Name        string
	FirstNumber *int
	Order       string
	MatchAll    bool
	Rules       []Rule
}

// ChannelGroup is a channel group, its place among the groups from 1, and
// how many channels it holds.
type ChannelGroup struct {
	GroupDraft
	ID       accounts.ID
	Position int
	Channels int
}

// compiledRule is a rule ready to match: its field by index (see fields),
// its value lowered when it ignores case, its expression compiled.
type compiledRule struct {
	field      int
	match      string
	value      string
	re         *regexp.Regexp
	ignoreCase bool
}

// fields are the fields rules match, by index.
var fields = [...]string{FieldName, FieldGroup, FieldGuide, FieldNumber, FieldSource}

// compiledGroup is a group ready to match channels. genres are its name
// as a channel's genres, which every channel it numbers first shares.
type compiledGroup struct {
	id                accounts.ID
	name              string
	first             int
	order             string
	all               bool
	include, excluded []compiledRule
	genres            stremio.Names
}

// compileRules checks rules and makes them ready to match.
func compileRules(rules []Rule) (include, excluded []compiledRule, err error) {
	if len(rules) > maxGroupRules {
		return nil, nil, ErrTooManyRules
	}
	for i, r := range rules {
		field := slices.Index(fields[:], r.Field)
		if field < 0 {
			return nil, nil, &RuleError{Index: i, Reason: "invalid_rule_field"}
		}
		value := r.Value
		if r.Match != MatchRegex {
			value = strings.TrimSpace(value)
		}
		if value == "" || utf8.RuneCountInString(value) > maxRuleValue || !utf8.ValidString(value) {
			return nil, nil, &RuleError{Index: i, Reason: "invalid_rule_value"}
		}
		c := compiledRule{field: field, match: r.Match, value: value, ignoreCase: r.IgnoreCase}
		switch r.Match {
		case MatchContains, MatchStartsWith, MatchEquals:
			if r.IgnoreCase {
				c.value = strings.ToLower(value)
			}
		case MatchRegex:
			expression := value
			if r.IgnoreCase {
				expression = "(?i)" + expression
			}
			re, err := regexp.Compile(expression)
			if err == nil && !smallProgram(expression) {
				err = &syntax.Error{Code: syntax.ErrLarge, Expr: value}
			}
			if err != nil {
				return nil, nil, &RuleError{Index: i, Reason: "invalid_regex", Message: err.Error()}
			}
			c.re = re
		default:
			return nil, nil, &RuleError{Index: i, Reason: "invalid_rule_match"}
		}
		if r.Exclude {
			excluded = append(excluded, c)
		} else {
			include = append(include, c)
		}
	}
	return include, excluded, nil
}

// maxRuleInstructions bounds the program of a rule's regular expression,
// which matches every channel: ordinary ones take a few dozen.
const maxRuleInstructions = 1000

// smallProgram reports whether a regular expression, which compiles,
// compiles to at most maxRuleInstructions.
func smallProgram(expression string) bool {
	re, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		return false
	}
	prog, err := syntax.Compile(re.Simplify())
	return err == nil && len(prog.Inst) <= maxRuleInstructions
}

// checkDraft checks a draft, trimmed, and compiles its rules.
func checkDraft(d GroupDraft) (GroupDraft, *compiledGroup, error) {
	d.Name = strings.TrimSpace(d.Name)
	if !printable(d.Name, 64) {
		return d, nil, ErrInvalidGroupName
	}
	if d.FirstNumber != nil && (*d.FirstNumber < 1 || *d.FirstNumber > 99999) {
		return d, nil, ErrInvalidGroupNumber
	}
	d.Order = cmp.Or(d.Order, OrderLineup)
	if d.Order != OrderLineup && d.Order != OrderName && d.Order != OrderNumber {
		return d, nil, ErrInvalidGroupOrder
	}
	if d.Rules == nil {
		d.Rules = []Rule{}
	}
	for i := range d.Rules {
		if d.Rules[i].Match != MatchRegex {
			d.Rules[i].Value = strings.TrimSpace(d.Rules[i].Value)
		}
	}
	include, excluded, err := compileRules(d.Rules)
	if err != nil {
		return d, nil, err
	}
	g := &compiledGroup{name: d.Name, order: d.Order, all: d.MatchAll, include: include, excluded: excluded,
		genres: stremio.Names{d.Name}[:1:1]}
	if d.FirstNumber != nil {
		g.first = *d.FirstNumber
	}
	return d, g, nil
}

// candidate is a channel as rules match it, read from its meta: its
// fields, lowered once a rule that ignores case needs them.
type candidate struct {
	source accounts.ID
	// sourceName is its source's name; key the line-up identifier.
	sourceName string
	key        string
	seq        int
	meta       *stremio.Meta
	number     string
	// off tells a channel whose Show in apps is off.
	off     bool
	lowered [len(fields)][2]string
	low     [len(fields)]bool
}

// reset makes c the channel at seq of meta.
func (c *candidate) reset(meta *stremio.Meta, seq int) {
	c.meta, c.key, c.seq = meta, strings.TrimPrefix(meta.ID, prefix(c.source)), seq
	c.number, c.off, c.low = metaNumber(meta), meta.Hidden, [len(fields)]bool{}
}

// values are the texts a field of c has, one or two: a category has its
// name and, for a provider's group, that group's title.
func (c *candidate) values(field int) (string, string, bool) {
	switch fields[field] {
	case FieldName:
		return c.meta.Name, "", false
	case FieldGroup:
		if title, ok := strings.CutPrefix(c.meta.ChannelGroup, "g:"); ok && title != c.meta.ChannelGroupName {
			return c.meta.ChannelGroupName, title, true
		}
		return c.meta.ChannelGroupName, "", false
	case FieldGuide:
		return c.meta.GuideID, "", false
	case FieldNumber:
		return c.number, "", false
	}
	return c.sourceName, "", false
}

func (c *candidate) lowerValues(field int) (string, string, bool) {
	a, b, two := c.values(field)
	if !c.low[field] {
		c.lowered[field] = [2]string{strings.ToLower(a), strings.ToLower(b)}
		c.low[field] = true
	}
	return c.lowered[field][0], c.lowered[field][1], two
}

func (r compiledRule) test(v string) bool {
	switch r.match {
	case MatchContains:
		return strings.Contains(v, r.value)
	case MatchStartsWith:
		return strings.HasPrefix(v, r.value)
	case MatchEquals:
		return v == r.value
	}
	return r.re.MatchString(v)
}

func (r compiledRule) matches(c *candidate) bool {
	var a, b string
	var two bool
	if r.ignoreCase && r.re == nil {
		a, b, two = c.lowerValues(r.field)
	} else {
		a, b, two = c.values(r.field)
	}
	return r.test(a) || two && r.test(b)
}

// holds reports whether g holds c.
func (g *compiledGroup) holds(c *candidate) bool {
	if len(g.include) == 0 {
		return false
	}
	matched := g.all
	for _, r := range g.include {
		if r.matches(c) != g.all {
			matched = !g.all
			break
		}
	}
	if !matched {
		return false
	}
	for _, r := range g.excluded {
		if r.matches(c) {
			return false
		}
	}
	return true
}

// member is a channel a group holds, with what orders it there.
type member struct {
	ref    channelRef
	seq    int
	name   string
	number string
}

// before orders members as order says, then by line-up.
func before(order string, a, b member) int {
	switch order {
	case OrderName:
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
	case OrderNumber:
		if c := compareNumbers(a.number, b.number); c != 0 {
			return c
		}
	}
	return a.seq - b.seq
}

// compareNumbers orders channel numbers as written, "5.1" after "5" and
// before "5.2" and "5.10"; a channel without one comes last.
func compareNumbers(a, b string) int {
	switch {
	case a == b:
		return 0
	case a == "":
		return 1
	case b == "":
		return -1
	}
	for a != "" || b != "" {
		var x, y string
		x, a, _ = strings.Cut(a, ".")
		y, b, _ = strings.Cut(b, ".")
		m, _ := strconv.Atoi(x)
		n, _ := strconv.Atoi(y)
		if c := cmp.Compare(m, n); c != 0 {
			return c
		}
	}
	return 0
}

// channelRef is a line-up channel: its source and line-up identifier.
type channelRef struct {
	source accounts.ID
	key    string
}

// placement is where the groups put a channel: the genres it shows, its
// place among the groups' channels, and the number its first group gives
// it, 0 for none.
type placement struct {
	genres stremio.Names
	rank   int
	number int
}

// groupSettings are the server's channel groups, in order, whether the
// channels of no group are listed, and how channels are linked: the links
// administrators made, and the automatic links (see links.go).
type groupSettings struct {
	groups    []ChannelGroup
	compiled  []*compiledGroup
	ungrouped bool
	links     []storedLink
	autoLinks string
}

// active reports whether the groups or the links change what apps list.
func (g *groupSettings) active() bool { return len(g.groups) > 0 || !g.ungrouped || g.linksActive() }

// arrangement is where the groups put the channels of the server's
// enabled sources, worked out with their channels (see arrange).
type arrangement struct {
	settings *groupSettings
	// sources are the server's enabled sources, in order; server tells
	// them, users the users' own sources then, whose changes leave it be.
	sources       []addons.Addon
	server, users map[accounts.ID]bool
	at            map[channelRef]placement
	counts        map[accounts.ID]int
	// links are where the links put the channels (see linkChannels).
	links map[channelRef]linkPlace
	// raw are the channels each source shows as read, as rules match
	// them; lists the same, placed by the groups. Neither changes.
	raw, lists map[accounts.ID][]stremio.Meta
	// order names the server's enabled sources in order, and changes
	// counts the addons' changes when it was last checked.
	order   string
	changes atomic.Uint64
}

// channelGroupSettings reads the groups and the setting of the channels
// of no group, kept until they change.
func (s *Service) channelGroupSettings(ctx context.Context) (*groupSettings, error) {
	s.mu.Lock()
	kept, gen := s.groupDefs, s.groupGen
	s.mu.Unlock()
	if kept != nil {
		return kept, nil
	}
	result, err, _ := s.flight.Do("channel groups", func() (any, error) {
		settings := &groupSettings{}
		if err := s.db.QueryRow(ctx, "SELECT live_tv_ungrouped, live_tv_links FROM settings").Scan(&settings.ungrouped, &settings.autoLinks); err != nil {
			return nil, err
		}
		links, err := s.readLinks(ctx)
		if err != nil {
			return nil, err
		}
		settings.links = links
		groups, err := s.readChannelGroups(ctx)
		if err != nil {
			return nil, err
		}
		settings.groups = groups
		for _, g := range groups {
			_, compiled, err := checkDraft(g.GroupDraft)
			if err != nil {
				// Rules this Polyfin cannot read hold no channel.
				s.logger.Warn("A channel group's rules cannot be used", "group", g.Name, "error", err)
				compiled = &compiledGroup{name: g.Name, genres: stremio.Names{g.Name}[:1:1]}
			}
			compiled.id = g.ID
			settings.compiled = append(settings.compiled, compiled)
		}
		s.mu.Lock()
		if s.groupGen == gen {
			s.groupDefs = settings
		}
		s.mu.Unlock()
		return settings, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*groupSettings), nil
}

func (s *Service) readChannelGroups(ctx context.Context) ([]ChannelGroup, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, position, first_number, channel_order, match_all, rules FROM live_channel_groups
		ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	groups, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ChannelGroup, error) {
		var g ChannelGroup
		err := row.Scan(&g.ID, &g.Name, &g.Position, &g.FirstNumber, &g.Order, &g.MatchAll, &g.Rules)
		if g.Rules == nil {
			g.Rules = []Rule{}
		}
		return g, err
	})
	// Positions count from 1, whatever groups were deleted.
	for i := range groups {
		groups[i].Position = i + 1
	}
	return groups, err
}

// serverSources lists the server's enabled IPTV sources, in order, with
// the users' own IPTV sources.
func (s *Service) serverSources(ctx context.Context) (server []addons.Addon, users map[accounts.ID]bool, err error) {
	scopes, err := s.addons.Scopes(ctx)
	if err != nil {
		return nil, nil, err
	}
	users = map[accounts.ID]bool{}
	for owner, list := range scopes {
		for _, a := range list {
			switch {
			case !a.IPTV():
			case owner != (accounts.ID{}):
				users[a.ID] = true
			case a.Enabled:
				server = append(server, a)
			}
		}
	}
	return server, users, nil
}

// sourcesOrder names sources in order, as an arrangement remembers them.
func sourcesOrder(sources []addons.Addon) string {
	var b strings.Builder
	for _, a := range sources {
		b.WriteString(a.ID.String())
		b.WriteByte(0)
		b.WriteString(a.Name())
		b.WriteByte(0)
	}
	return b.String()
}

// arrange works out where the groups put the channels of every enabled
// source of the server, and keeps it, with the channels placed as those
// the sources show, unless a line-up or a group changed meanwhile. The
// arrangement kept is returned as it is. The channels are read from the
// database only for the sources whose line-up changed since they were
// last read: a change of the groups places the channels again in memory.
func (s *Service) arrange(ctx context.Context) (*arrangement, error) {
	s.mu.Lock()
	kept := s.arranged
	s.mu.Unlock()
	if kept != nil {
		return kept, nil
	}
	result, err, _ := s.flight.Do("arrange", func() (any, error) {
		s.mu.Lock()
		gen, kept := s.arrangeGen, s.arranged
		s.mu.Unlock()
		if kept != nil {
			return kept, nil
		}
		settings, err := s.channelGroupSettings(ctx)
		if err != nil {
			return nil, err
		}
		changes := s.addons.Changes()
		sources, users, err := s.serverSources(ctx)
		if err != nil {
			return nil, err
		}
		a := &arrangement{settings: settings, sources: sources, server: map[accounts.ID]bool{}, users: users, at: map[channelRef]placement{},
			counts: map[accounts.ID]int{}, raw: make(map[accounts.ID][]stremio.Meta, len(sources)),
			lists: make(map[accounts.ID][]stremio.Meta, len(sources)), order: sourcesOrder(sources)}
		a.changes.Store(changes)
		members := make([][]member, len(settings.compiled))
		seq := 0
		for _, src := range sources {
			s.mu.Lock()
			metas, ok := s.unplaced[src.ID]
			s.mu.Unlock()
			if !ok {
				if err := s.ensureLineup(ctx, src.ID); err != nil {
					return nil, err
				}
				if metas, err = s.readChannels(ctx, src.ID); err != nil {
					return nil, err
				}
			}
			a.server[src.ID] = true
			a.raw[src.ID] = metas
			c := candidate{source: src.ID, sourceName: src.Name()}
			for i := range metas {
				seq++
				c.reset(&metas[i], seq)
				for g, group := range settings.compiled {
					if group.holds(&c) {
						m := member{ref: channelRef{src.ID, c.key}, seq: seq, number: c.number}
						if group.order == OrderName {
							m.name = Fold(c.meta.Name)
						}
						members[g] = append(members[g], m)
					}
				}
			}
		}
		rank := 0
		for g, group := range settings.compiled {
			slices.SortFunc(members[g], func(x, y member) int { return before(group.order, x, y) })
			a.counts[group.id] = len(members[g])
			next := group.first
			for _, m := range members[g] {
				if p, ok := a.at[m.ref]; ok {
					p.genres = append(slices.Clip(p.genres), group.name)
					a.at[m.ref] = p
					continue
				}
				rank++
				p := placement{genres: group.genres, rank: rank}
				if next > 0 && next <= 99999 {
					p.number = next
					next++
				}
				a.at[m.ref] = p
			}
		}
		a.links = linkChannels(settings, sources, a.raw, members, a.at)
		for source, metas := range a.raw {
			placed := slices.Clone(metas)
			for i := range placed {
				meta := &placed[i]
				p, ok := a.at[channelRef{source, strings.TrimPrefix(meta.ID, prefix(source))}]
				switch {
				case ok:
					meta.Genres, meta.GroupRank = p.genres, p.rank
					if p.number > 0 {
						meta.ChannelNumber, meta.GuideNumber = p.number, ""
					}
				case !settings.ungrouped:
					meta.Hidden = true
				}
			}
			linkedIDs(a.links, source, placed)
			a.lists[source] = placed
		}
		s.mu.Lock()
		if s.arrangeGen == gen {
			s.arranged = a
			s.unplaced = maps.Clone(a.raw)
			for source, metas := range a.lists {
				s.keepShown(source, metas)
			}
		}
		s.mu.Unlock()
		return a, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*arrangement), nil
}

// metaNumber is the number a source gives a channel, as written.
func metaNumber(meta *stremio.Meta) string {
	if meta.GuideNumber != "" {
		return meta.GuideNumber
	}
	if meta.ChannelNumber > 0 {
		return strconv.Itoa(meta.ChannelNumber)
	}
	return ""
}

// keepShown keeps the channels a source shows; s.mu is held.
func (s *Service) keepShown(source accounts.ID, metas []stremio.Meta) {
	at := make(map[string]int, len(metas))
	for i, meta := range metas {
		at[meta.ID] = i
	}
	s.shown[source], s.shownAt[source] = metas, at
}

// unarrange forgets the arrangement, and the channels of the server's
// sources it placed, after a change of source's line-up, which is read
// again: one of the users' own sources leaves it be. s.mu is held.
func (s *Service) unarrange(source accounts.ID) {
	delete(s.unplaced, source)
	a := s.arranged
	if a != nil && !a.server[source] && a.users[source] {
		return
	}
	s.arrangeGen++
	s.arranged = nil
	if a != nil {
		for id := range a.server {
			delete(s.shown, id)
			delete(s.shownAt, id)
		}
	}
}

// checkArrangement forgets the arrangement once the server's enabled
// sources, or their order or names, changed since it was worked out.
func (s *Service) checkArrangement(ctx context.Context) {
	s.mu.Lock()
	a := s.arranged
	s.mu.Unlock()
	if a == nil {
		return
	}
	changes := s.addons.Changes()
	if a.changes.Load() == changes {
		return
	}
	sources, _, err := s.serverSources(ctx)
	if err != nil {
		return
	}
	if sourcesOrder(sources) == a.order {
		a.changes.Store(changes)
		return
	}
	s.mu.Lock()
	if s.arranged == a {
		s.unarrange(accounts.ID{})
	}
	s.mu.Unlock()
}

// groupsChanged forgets the groups, where they put the channels, and the
// channels the sources show, after a change of the groups or of their
// setting; the channels of the server's sources as read are kept, their
// line-ups being the same.
func (s *Service) groupsChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groupGen++
	s.groupDefs = nil
	s.arrangeGen++
	s.arranged = nil
	clear(s.shown)
	clear(s.shownAt)
}

// serverChannels returns the server's enabled sources, in order, and the
// channels each shows as read, as rules match them, with the arrangement
// of the groups while they are active, else nil.
func (s *Service) serverChannels(ctx context.Context) (*arrangement, []addons.Addon, map[accounts.ID][]stremio.Meta, error) {
	settings, err := s.channelGroupSettings(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if settings.active() {
		s.checkArrangement(ctx)
		a, err := s.arrange(ctx)
		if err != nil {
			return nil, nil, nil, err
		}
		return a, a.sources, a.raw, nil
	}
	sources, _, err := s.serverSources(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	lists := make(map[accounts.ID][]stremio.Meta, len(sources))
	for _, src := range sources {
		metas, err := s.Channels(ctx, src.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		lists[src.ID] = metas
	}
	return nil, sources, lists, nil
}

// forEachCandidate calls f with each channel of the server's enabled
// sources, in order, as rules match it, up to limit of them (none for 0),
// and reports whether it stopped there. It stops with ctx's error once
// ctx ends, as when the admin app leaves a preview.
func (s *Service) forEachCandidate(ctx context.Context, limit int, f func(c *candidate)) (bool, error) {
	_, sources, lists, err := s.serverChannels(ctx)
	if err != nil {
		return false, err
	}
	seq := 0
	for _, src := range sources {
		metas := lists[src.ID]
		c := candidate{source: src.ID, sourceName: src.Name()}
		for i := range metas {
			if limit > 0 && seq >= limit {
				return true, nil
			}
			if seq++; seq%4096 == 0 && ctx.Err() != nil {
				return false, ctx.Err()
			}
			c.reset(&metas[i], seq)
			f(&c)
		}
	}
	return false, nil
}

// ChannelGroups lists the server's channel groups, in order, with how
// many channels each holds.
func (s *Service) ChannelGroups(ctx context.Context) ([]ChannelGroup, bool, error) {
	settings, err := s.channelGroupSettings(ctx)
	if err != nil {
		return nil, false, err
	}
	groups := slices.Clone(settings.groups)
	if groups == nil {
		groups = []ChannelGroup{}
	}
	if len(groups) > 0 {
		a, _, _, err := s.serverChannels(ctx)
		if err != nil {
			return nil, false, err
		}
		for i := range groups {
			groups[i].Channels = a.counts[groups[i].ID]
		}
	}
	return groups, settings.ungrouped, nil
}

// ChannelGroup describes one of the server's channel groups.
func (s *Service) ChannelGroup(ctx context.Context, id accounts.ID) (ChannelGroup, error) {
	groups, _, err := s.ChannelGroups(ctx)
	if err != nil {
		return ChannelGroup{}, err
	}
	for _, g := range groups {
		if g.ID == id {
			return g, nil
		}
	}
	return ChannelGroup{}, addons.ErrNotFound
}

// nameTaken tells a unique violation of the groups' names.
func nameTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// CreateChannelGroup adds a channel group after the others.
func (s *Service) CreateChannelGroup(ctx context.Context, d GroupDraft) (ChannelGroup, error) {
	d, _, err := checkDraft(d)
	if err != nil {
		return ChannelGroup{}, err
	}
	rules, err := json.Marshal(d.Rules)
	if err != nil {
		return ChannelGroup{}, err
	}
	var id accounts.ID
	err = s.db.QueryRow(ctx, `INSERT INTO live_channel_groups (name, position, first_number, channel_order, match_all, rules)
		VALUES ($1, (SELECT coalesce(max(position), 0) + 1 FROM live_channel_groups), $2, $3, $4, $5) RETURNING id`,
		d.Name, d.FirstNumber, d.Order, d.MatchAll, rules).Scan(&id)
	if nameTaken(err) {
		return ChannelGroup{}, ErrGroupNameTaken
	}
	if err != nil {
		return ChannelGroup{}, err
	}
	s.groupsChanged()
	return s.ChannelGroup(ctx, id)
}

// UpdateChannelGroup sets what an administrator sets of a group.
func (s *Service) UpdateChannelGroup(ctx context.Context, id accounts.ID, d GroupDraft) (ChannelGroup, error) {
	d, _, err := checkDraft(d)
	if err != nil {
		return ChannelGroup{}, err
	}
	rules, err := json.Marshal(d.Rules)
	if err != nil {
		return ChannelGroup{}, err
	}
	tag, err := s.db.Exec(ctx, `UPDATE live_channel_groups SET name = $2, first_number = $3, channel_order = $4, match_all = $5, rules = $6
		WHERE id = $1`, id, d.Name, d.FirstNumber, d.Order, d.MatchAll, rules)
	if nameTaken(err) {
		return ChannelGroup{}, ErrGroupNameTaken
	}
	if err != nil {
		return ChannelGroup{}, err
	}
	if tag.RowsAffected() == 0 {
		return ChannelGroup{}, addons.ErrNotFound
	}
	s.groupsChanged()
	return s.ChannelGroup(ctx, id)
}

// DeleteChannelGroup deletes a group, and returns its name.
func (s *Service) DeleteChannelGroup(ctx context.Context, id accounts.ID) (string, error) {
	var name string
	err := s.db.QueryRow(ctx, "DELETE FROM live_channel_groups WHERE id = $1 RETURNING name", id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", addons.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	s.groupsChanged()
	return name, nil
}

// OrderChannelGroups orders the groups as ids list them, each once.
func (s *Service) OrderChannelGroups(ctx context.Context, ids []accounts.ID) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var count int
		var known bool
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE id = ANY($1)) = cardinality($1::uuid[])
			FROM live_channel_groups`, ids).Scan(&count, &known); err != nil {
			return err
		}
		seen := map[accounts.ID]bool{}
		for _, id := range ids {
			seen[id] = true
		}
		if count != len(ids) || len(seen) != len(ids) || !known {
			return ErrInvalidGroupsOrder
		}
		_, err := tx.Exec(ctx, `UPDATE live_channel_groups g SET position = o.n FROM unnest($1::uuid[]) WITH ORDINALITY AS o(id, n)
			WHERE g.id = o.id`, ids)
		return err
	})
	if err == nil {
		s.groupsChanged()
	}
	return err
}

// SetUngroupedChannels lists the channels of the server's sources that no
// group holds in apps, or leaves them out.
func (s *Service) SetUngroupedChannels(ctx context.Context, listed bool) error {
	if _, err := s.db.Exec(ctx, "UPDATE settings SET live_tv_ungrouped = $1", listed); err != nil {
		return err
	}
	s.groupsChanged()
	return nil
}

// PreviewChannel is a channel a preview lists: its source, its name, its
// number as its source gives it, its category, and whether Show in apps
// is off.
type PreviewChannel struct {
	Source     accounts.ID
	SourceName string
	Name       string
	Number     string
	Category   string
	Hidden     bool
}

// GroupPreview is what a draft's rules match: how many channels, the first
// of them in the group's order, and whether it stopped counting at
// previewEvaluated channels.
type GroupPreview struct {
	Count    int
	Partial  bool
	Channels []PreviewChannel
}

// PreviewChannelGroup tells which channels a draft's rules match, from
// the channels the server's sources show, as Live TV keeps them: no rule
// is matched against more than previewEvaluated channels, and only the
// first previewChannels matched are listed.
func (s *Service) PreviewChannelGroup(ctx context.Context, d GroupDraft) (GroupPreview, error) {
	return s.previewChannelGroup(ctx, d, previewEvaluated)
}

// previewChannelGroup previews d among the first limit channels: its
// rules and its order only, whatever its name or its number.
func (s *Service) previewChannelGroup(ctx context.Context, d GroupDraft, limit int) (GroupPreview, error) {
	include, excluded, err := compileRules(d.Rules)
	if err != nil {
		return GroupPreview{}, err
	}
	group := &compiledGroup{order: d.Order, all: d.MatchAll, include: include, excluded: excluded}
	preview := GroupPreview{Channels: []PreviewChannel{}}
	var first []member
	found := map[channelRef]PreviewChannel{}
	partial, err := s.forEachCandidate(ctx, limit, func(c *candidate) {
		if !group.holds(c) {
			return
		}
		preview.Count++
		m := member{ref: channelRef{c.source, c.key}, seq: c.seq, name: Fold(c.meta.Name), number: c.number}
		at, _ := slices.BinarySearchFunc(first, m, func(x, y member) int { return before(group.order, x, y) })
		if at >= previewChannels {
			return
		}
		first = slices.Insert(first, at, m)
		found[m.ref] = PreviewChannel{Source: c.source, SourceName: c.sourceName, Name: c.meta.Name, Number: c.number,
			Category: c.meta.ChannelGroupName, Hidden: c.off}
		if len(first) > previewChannels {
			delete(found, first[previewChannels].ref)
			first = first[:previewChannels]
		}
	})
	if err != nil {
		return GroupPreview{}, err
	}
	preview.Partial = partial
	for _, m := range first {
		preview.Channels = append(preview.Channels, found[m.ref])
	}
	return preview, nil
}

// ShowGroupInApps turns Show in apps on or off for every channel a group
// holds, or, for a dry run, only counts them. It reports how many it holds
// and how many changed.
func (s *Service) ShowGroupInApps(ctx context.Context, id accounts.ID, show, dryRun bool) (int, int, error) {
	settings, err := s.channelGroupSettings(ctx)
	if err != nil {
		return 0, 0, err
	}
	at := slices.IndexFunc(settings.compiled, func(g *compiledGroup) bool { return g.id == id })
	if at < 0 {
		return 0, 0, addons.ErrNotFound
	}
	group := settings.compiled[at]
	keys := map[accounts.ID][]string{}
	matched := 0
	if _, err := s.forEachCandidate(ctx, 0, func(c *candidate) {
		if group.holds(c) {
			matched++
			keys[c.source] = append(keys[c.source], c.key)
		}
	}); err != nil || dryRun {
		return matched, 0, err
	}
	changed := 0
	for source, list := range keys {
		tag, err := s.db.Exec(ctx, "UPDATE iptv_lineup SET show_in_apps = $3 WHERE addon_id = $1 AND id = ANY($2) AND show_in_apps <> $3",
			source, list, show)
		if err != nil {
			return matched, changed, err
		}
		changed += int(tag.RowsAffected())
		s.forget(source)
	}
	return matched, changed, nil
}

// channelGroupsOf names the groups that hold each of a source's listed
// channels, and tells those that no group holds while the channels of no
// group are left out of apps; nothing for a source the groups do not
// arrange. The arrangement answers while it is kept; else the groups'
// rules match the listed channels alone, so that a line-up edit, which
// forgets the arrangement, does not read every source again.
func (s *Service) channelGroupsOf(ctx context.Context, source accounts.ID, channels []Channel) error {
	settings, err := s.channelGroupSettings(ctx)
	if err != nil || !settings.active() {
		return err
	}
	s.checkArrangement(ctx)
	s.mu.Lock()
	a := s.arranged
	s.mu.Unlock()
	if a != nil && a.settings == settings {
		if !a.server[source] {
			return nil
		}
		for i := range channels {
			c := &channels[i]
			if p, ok := a.at[channelRef{source, c.key}]; ok {
				c.Groups = p.genres
			} else {
				c.InNoGroup = !settings.ungrouped
			}
		}
		return nil
	}
	sources, _, err := s.serverSources(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(sources, func(a addons.Addon) bool { return a.ID == source })
	if at < 0 {
		return nil
	}
	candidate := candidate{source: source, sourceName: sources[at].Name()}
	for i := range channels {
		c := &channels[i]
		if c.listed {
			candidate.reset(&c.meta, 0)
			for _, group := range settings.compiled {
				if group.holds(&candidate) {
					c.Groups = append(c.Groups, group.name)
				}
			}
		}
		c.InNoGroup = len(c.Groups) == 0 && !settings.ungrouped
	}
	return nil
}
