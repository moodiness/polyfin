package xmltv

import (
	"cmp"
	"slices"
	"strings"
)

// Matcher chooses, for each channel of a catalog, the guide channel that
// gives its programmes, among the channels of the catalog's guides.
// Channels are added first, then each guide's channels declared, guide by
// guide in the guides' order; Choose decides.
//
// A guide channel whose identifier is a channel's Stremio ID, or the
// channel's own guide identifier (an IPTV list's tvg-id or epg_channel_id),
// gives that channel its programmes, the first guide's first. Lists often
// write that identifier in another case, or as "<channel>@<feed>"
// ("Name.fr@SD"): failing an exact match, guide channels are candidates
// whose identifier is the channel's ignoring case, then the part before its
// last "@", exactly and then ignoring case, each before the next, and
// before any name. A tuner's channel is then a candidate of the guide
// channels whose display name is its number ("5.1"), alone or before their
// name ("5.1 Name"), before any name. Otherwise guide channels are
// candidates by name (see ParseName). Among candidates of the same kind,
// they are ranked by:
//   - country: one of the guide channel's countries (that of its
//     identifier, as in "Name.fr", and those of its display names'
//     prefixes, as in "FR| Name") is the channel's own prefix country, else
//     the country the server language suggests. It comes first: IPTV
//     guides name a channel plainly in one country and with quality tags
//     in another;
//   - tier: a display name equal to the channel's name once folded (Exact)
//     before one equal once quality tags are left out too (Loose), which
//     a placeholder such as "Name 4K" may share with "Name", before an
//     identifier that writes the channel's name ("ZebPlus1.fr" for
//     "Zeb+ 1", "ZebAndCo.fr" for "Zeb & Co", see IDName), which some
//     guides keep for a channel renamed since. A French public network written short, "F2" to "F5" before a
//     region, counts as written in full (see FrenchName);
//   - then the guide's order;
//   - then, among the candidates left, the one with the most distinct
//     programme titles in the guide's window, so that placeholders, which
//     repeat one title, lose to real guides;
//   - then the one declared first.
//
// Each channel takes one guide channel; several channels may share one.
type Matcher struct {
	country  string
	channels []matchChannel
	pending  []int // channels considered by the current declaration
	matched  int   // channels with a final, exact identifier match
	// byID, exact and loose index the channels by Stremio ID and guide
	// identifier, and by names; folded, base and foldedBase by their guide
	// identifier in lower case, before its last "@", and both; numbers by
	// a tuner's number of them.
	byID                     map[string][]int
	exact, loose             map[string][]int
	folded, base, foldedBase map[string][]int
	numbers                  map[string][]int
}

// Match is a guide channel: the position of its guide among those
// declared (from 0) and its identifier.
type Match struct {
	Guide int
	ID    string
}

type matchChannel struct {
	// country is the country whose guides the channel prefers, if any.
	country string
	// byID is the guide channel matched by the channel's Stremio ID or
	// guide identifier; otherwise candidates are the guide channels of the
	// best rank, in the order they were declared.
	byID       *Match
	rank       uint8
	kind, tier uint8 // best identifier and name in the current declaration
	candidates []Match
}

// NewMatcher returns a matcher for a server in language (see
// LanguageCountry).
func NewMatcher(language string) *Matcher {
	return &Matcher{country: LanguageCountry(language), byID: map[string][]int{},
		exact: map[string][]int{}, loose: map[string][]int{}, folded: map[string][]int{}, base: map[string][]int{},
		foldedBase: map[string][]int{}, numbers: map[string][]int{}}
}

// index adds channel i to the channels of key in index, once.
func index(m map[string][]int, key string, i int) {
	if key == "" {
		return
	}
	// AddNumbered indexes channels in increasing order. Only this
	// channel's own earlier aliases can have indexed it already.
	channels := m[key]
	if len(channels) == 0 || channels[len(channels)-1] != i {
		m[key] = append(channels, i)
	}
}

// Add adds the next channel of the catalog, with its guide identifier if
// it has one; Choose answers in the order channels were added. Several
// channels may share a guide identifier.
func (m *Matcher) Add(stremioID, guideID, name string) {
	m.AddNumbered(stremioID, guideID, name, "")
}

// AddNumbered adds the next channel of the catalog, as Add does, with a
// tuner's number of it ("5.1"), empty for none: a guide channel whose
// display name is that number, alone or before its name, is a candidate
// before any name, after any identifier.
func (m *Matcher) AddNumbered(stremioID, guideID, name, number string) {
	i := len(m.channels)
	index(m.numbers, strings.TrimSpace(number), i)
	parsed := ParseName(name)
	m.channels = append(m.channels, matchChannel{country: cmp.Or(parsed.Country, m.country)})
	index(m.byID, stremioID, i)
	index(m.byID, guideID, i)
	if guideID != "" {
		index(m.folded, strings.ToLower(guideID), i)
		if at := strings.LastIndexByte(guideID, '@'); at > 0 {
			index(m.base, guideID[:at], i)
			index(m.foldedBase, strings.ToLower(guideID[:at]), i)
		}
	}
	names := []Name{parsed}
	if m.channels[i].country == "fr" {
		if full := FrenchName(name); full != "" {
			names = append(names, ParseName(full))
		}
	}
	// Identifiers write "&" as "And" ("ZebAndCo.fr" for "Zeb & Co").
	if strings.Contains(name, "&") {
		names = append(names, ParseName(strings.ReplaceAll(name, "&", " and ")))
	}
	for _, n := range names {
		index(m.exact, n.Exact, i)
		index(m.loose, n.Loose, i)
	}
}

// Identifier kinds of candidates, above any name (see Declare): a tuner's
// number as a display name, then the guide identifier in another case,
// then before its "@", exactly and in another case.
const (
	byNumber     = 1
	byFoldedBase = 2
	byBase       = 3
	byFolded     = 4
)

// Name tiers of candidates (see Declare), and what the country adds,
// above any tier.
const (
	byIDName     = 1
	byLooseName  = 2
	byExactName  = 3
	countryBonus = 4
)

// consider combines aliases of a guide channel before ranking it. A
// number can come from one display name and the best tier from another.
func (m *Matcher) consider(channels []int, kind, tier uint8) {
	for _, i := range channels {
		c := &m.channels[i]
		if c.byID != nil {
			continue
		}
		if c.kind == 0 && c.tier == 0 {
			m.pending = append(m.pending, i)
		}
		c.kind, c.tier = max(c.kind, kind), max(c.tier, tier)
	}
}

// AllByID reports whether every channel has an exact identifier match.
// Only these matches cannot be improved by another guide.
func (m *Matcher) AllByID() bool {
	return m.matched == len(m.channels)
}

// Declare ranks a channel of the guide at position guide against the
// channels whose guide identifiers or names it shares. Guides are declared
// in their order, and a guide's channels in its order.
func (m *Matcher) Declare(guide int, channel Channel) {
	match := Match{Guide: guide, ID: channel.ID}
	if channels := m.byID[channel.ID]; len(channels) > 0 {
		exact := match
		for _, i := range channels {
			if c := &m.channels[i]; c.byID == nil {
				c.byID, c.candidates = &exact, nil
				m.matched++
			}
		}
	}
	if m.AllByID() {
		return
	}
	m.consider(m.exact[IDName(channel.ID)], 0, byIDName)
	if len(m.folded) > 0 {
		lower := strings.ToLower(channel.ID)
		m.consider(m.foldedBase[lower], byFoldedBase, 0)
		m.consider(m.base[channel.ID], byBase, 0)
		m.consider(m.folded[lower], byFolded, 0)
	}
	var countries []string
	for _, raw := range channel.Names {
		if len(m.numbers) > 0 {
			number, _, _ := strings.Cut(strings.TrimSpace(raw), " ")
			m.consider(m.numbers[number], byNumber, 0)
		}
		name := ParseName(raw)
		if name.Country != "" {
			countries = append(countries, name.Country)
		}
		m.consider(m.loose[name.Loose], 0, byLooseName)
		m.consider(m.exact[name.Exact], 0, byExactName)
	}
	country := IDCountry(channel.ID)
	for _, i := range m.pending {
		c := &m.channels[i]
		// The identifier's kind first, then the country, then the tier.
		rank := c.kind*10 + c.tier
		c.kind, c.tier = 0, 0
		if c.country != "" && (c.country == country || slices.Contains(countries, c.country)) {
			rank += countryBonus
		}
		// Only the first guide of this rank can win a title tie.
		switch {
		case rank > c.rank || rank == c.rank && guide < c.candidates[0].Guide:
			c.rank, c.candidates = rank, []Match{match}
		case rank == c.rank && guide == c.candidates[0].Guide && match != c.candidates[len(c.candidates)-1]:
			// Stored guide channels are unique by generation and ID.
			// Ignore adjacent repeats so one ID cannot create a tie.
			// Ties and Choose count each ID once even if declared
			// again. Scanning the whole list here would be quadratic.
			c.candidates = append(c.candidates, match)
		}
	}
	m.pending = m.pending[:0]
}

// Ties lists the identifiers for which Choose will need programme title
// counts, once per guide even when several catalog channels share a tie.
func (m *Matcher) Ties() map[int][]string {
	ties := map[int][]string{}
	seen := map[Match]bool{}
	for _, c := range m.channels {
		if len(c.candidates) < 2 {
			continue
		}
		for _, match := range c.candidates {
			if !seen[match] {
				seen[match] = true
				ties[match.Guide] = append(ties[match.Guide], match.ID)
			}
		}
	}
	return ties
}

// Choose returns the guide channel of each channel, in the order they were
// added, nil for a channel without one. titles counts the distinct titles
// of a guide channel's programmes within the guide's window.
func (m *Matcher) Choose(titles func(Match) int) []*Match {
	counts := map[Match]int{}
	count := func(match Match) int {
		n, ok := counts[match]
		if !ok {
			n = titles(match)
			counts[match] = n
		}
		return n
	}
	chosen := make([]*Match, len(m.channels))
	for i, c := range m.channels {
		if c.byID != nil {
			chosen[i] = c.byID
			continue
		}
		for j := range c.candidates {
			candidate := c.candidates[j]
			best := chosen[i]
			if best == nil || count(candidate) > count(*best) {
				chosen[i] = &c.candidates[j]
			}
		}
	}
	return chosen
}
