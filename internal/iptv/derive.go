package iptv

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Import options (see Options).
const (
	CategoriesOriginal = "original"
	CategoriesCountry  = "country"
	ChannelsOriginal   = "original"
	ChannelsMerged     = "merged"
	NumberingProvider  = "provider"
	NumberingSequence  = "sequential"
	LibrariesByType    = "type"
	LibrariesByGroup   = "category"
)

// ErrInvalidOptions reports import options out of their values.
var ErrInvalidOptions = errors.New("invalid import options")

// Options are what a source imports and how. Its list's live channels,
// when LiveTv is set, become its line-up: provider groups or one category
// per country; one channel per entry, or the entries of the same name in a
// category merged into one channel; the group (g:<title>) and country
// (c:<code>) keys not imported; whether channels appearing on a refresh
// arrive enabled, and while they do, NewChannelGroups, the patterns of
// the provider groups whose new channels and categories arrive enabled,
// all of them while it is empty (see groupPattern); and whether a channel
// without a fixed number takes the provider's or its place among the
// user's channels. Movies and Series import the provider's movies and
// series, but for the categories VODExcluded lists (movie:<name>,
// series:<name>), in libraries by type or by category (VODLibraries);
// Enrichment describes titles with a provider
// TMDB or IMDb id through the server's metadata addons; MetadataNames
// then names them after those addons once opened (see titlenames.go),
// off by default; DescribeAfterDownload describes, after each successful
// download, the titles that need it, in the background (see
// titledescriptions.go), off by default; TitleVersions makes an Xtream
// account's titles of a type that share a TMDB id one title, whose
// versions are each one's file (see groups.go), off by default;
// LibraryVersions offers an Xtream account's movies and episodes as
// versions of the same titles in the other libraries (see copies.go),
// off by default. FavoritesOnly keeps only the channels a tuner marks
// favorite, off by default.
type Options struct {
	Categories            string
	Channels              string
	Excluded              []string
	NewChannels           bool
	Numbering             string
	LiveTv                bool
	Movies                bool
	Series                bool
	VODExcluded           []string
	VODLibraries          string
	Enrichment            bool
	MetadataNames         bool
	DescribeAfterDownload bool
	TitleVersions         bool
	LibraryVersions       bool
	FavoritesOnly         bool
	NewChannelGroups      []string
}

// DefaultOptions are today's: live channels only, in provider groups, one
// channel per entry, nothing excluded, new channels enabled whatever their
// group, provider numbers; were movies or series turned on, libraries by
// type, described through metadata addons.
func DefaultOptions() Options {
	return Options{Categories: CategoriesOriginal, Channels: ChannelsOriginal, Excluded: []string{}, NewChannels: true, Numbering: NumberingProvider,
		LiveTv: true, VODExcluded: []string{}, VODLibraries: LibrariesByType, Enrichment: true, NewChannelGroups: []string{}}
}

// check validates options, removing duplicate excluded keys, and the
// spaces around group patterns, empty and duplicate ones.
func (o *Options) check() error {
	if o.Categories != CategoriesOriginal && o.Categories != CategoriesCountry || o.Channels != ChannelsOriginal && o.Channels != ChannelsMerged ||
		o.Numbering != NumberingProvider && o.Numbering != NumberingSequence || o.VODLibraries != LibrariesByType && o.VODLibraries != LibrariesByGroup ||
		!o.LiveTv && !o.Movies && !o.Series {
		return ErrInvalidOptions
	}
	var err error
	if o.Excluded, err = checkKeys(o.Excluded, "g:", "c:"); err != nil {
		return err
	}
	if o.NewChannelGroups, err = checkPatterns(o.NewChannelGroups); err != nil {
		return err
	}
	o.VODExcluded, err = checkKeys(o.VODExcluded, typeMovie+":", typeSeries+":")
	return err
}

// Bounds of NewChannelGroups: how many patterns, and how many characters
// each.
const (
	maxGroupPatterns      = 100
	maxGroupPatternLength = 200
)

// checkPatterns checks group patterns, trimmed, leaving out empty and
// duplicate ones.
func checkPatterns(patterns []string) ([]string, error) {
	kept := make([]string, 0, len(patterns))
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if !utf8.ValidString(p) || utf8.RuneCountInString(p) > maxGroupPatternLength {
			return nil, ErrInvalidOptions
		}
		if p != "" && !slices.Contains(kept, p) {
			kept = append(kept, p)
		}
	}
	if len(kept) > maxGroupPatterns {
		return nil, ErrInvalidOptions
	}
	return kept, nil
}

// groupPattern is a pattern of NewChannelGroups as it matches a provider
// group: folded (see Fold), cut at each *, which stands for any text. A
// pattern without * matches the whole group, so "news" matches News and
// NEWS, "sport*" Sports HD, "*kids*" UK | Kids.
type groupPattern []string

// groupPatterns are the patterns of the groups whose new channels arrive
// turned on, nil while every new channel does, or none.
func groupPatterns(o Options) []groupPattern {
	if !o.NewChannels || len(o.NewChannelGroups) == 0 {
		return nil
	}
	patterns := make([]groupPattern, len(o.NewChannelGroups))
	for i, p := range o.NewChannelGroups {
		patterns[i] = strings.Split(Fold(p), "*")
	}
	return patterns
}

// matches tells whether the pattern matches a folded group.
func (p groupPattern) matches(group string) bool {
	if len(p) == 1 {
		return group == p[0]
	}
	first, last := p[0], p[len(p)-1]
	if !strings.HasPrefix(group, first) {
		return false
	}
	group = group[len(first):]
	for _, part := range p[1 : len(p)-1] {
		at := strings.Index(group, part)
		if at < 0 {
			return false
		}
		group = group[at+len(part):]
	}
	return strings.HasSuffix(group, last)
}

// checkKeys checks excluded keys, which start with one of prefixes,
// removing duplicates.
func checkKeys(keys []string, prefixes ...string) ([]string, error) {
	if len(keys) > 5000 {
		return nil, ErrInvalidOptions
	}
	kept := make([]string, 0, len(keys))
	seen := map[string]bool{}
	for _, key := range keys {
		if len(key) > 300 || !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(key, p) }) {
			return nil, ErrInvalidOptions
		}
		if !seen[key] {
			seen[key] = true
			kept = append(kept, key)
		}
	}
	return kept, nil
}

// storedEntry is an entry of a source's stored list.
type storedEntry struct {
	Key, Name, Logo, Group, GuideID string
	Number                          int
	Kind                            string
	GuideNumber                     string
	Favorite                        bool
}

func groupKey(group string) string { return "g:" + group }

func countryKey(country string) string { return "c:" + country }

// compareCountries orders category names with OTHER last.
func compareCountries(a, b string) int {
	if (a == otherCountry) != (b == otherCountry) {
		if a == otherCountry {
			return 1
		}
		return -1
	}
	return strings.Compare(a, b)
}

// groupCountries looks up each group's country once. Only an entry in
// a group without a country needs its own name checked.
type groupCountries map[string]string

func (groups groupCountries) country(group, name string) string {
	country, ok := groups[group]
	if !ok {
		country = detectCountry(group)
		groups[group] = country
	}
	if country != "" {
		return country
	}
	return cmp.Or(detectCountry(name), otherCountry)
}

// derivedCategory, derivedChannel and derivedStream are a line-up as a
// list and options make it, before the administrator's edits. turnsOn
// tells whether a category or a channel, new to the line-up, arrives
// enabled (see derive).
type derivedCategory struct {
	key, name string
	turnsOn   bool
}

type derivedStream struct {
	entry string
	label string
	rank  int
}

type derivedChannel struct {
	key, category       string
	name, logo, guideID string
	number              int
	// guideNumber is a tuner's number of the channel ("5.1").
	guideNumber string
	streams     []derivedStream
	// id is the permanent identifier the channel takes when it is new.
	id      string
	turnsOn bool
}

// derive makes a line-up of a list: categories in the provider's order
// (the order groups first appear) or by country name with OTHER last, and
// their channels in the list's order. Merged channels take the first
// entry's logo and number, the first guide identifier given, a cleaned
// name, and their streams best quality first. A new channel arrives
// enabled while new channels do and, if the options list groups that turn
// them on, the group of one of its entries matches one; a new category
// arrives enabled unless those groups match the group of none of its
// entries.
func derive(entries []storedEntry, o Options) ([]derivedCategory, []derivedChannel) {
	excluded := map[string]bool{}
	needCountry := o.Categories == CategoriesCountry
	for _, key := range o.Excluded {
		excluded[key] = true
		needCountry = needCountry || strings.HasPrefix(key, "c:")
	}
	patterns := groupPatterns(o)
	matched := map[string]bool{}
	turnsOn := func(group string) bool {
		if patterns == nil {
			return true
		}
		on, ok := matched[group]
		if !ok {
			folded := Fold(strings.TrimSpace(group))
			on = slices.ContainsFunc(patterns, func(p groupPattern) bool { return p.matches(folded) })
			matched[group] = on
		}
		return on
	}
	countries := groupCountries{}
	var categories []derivedCategory
	seen := map[string]int{}
	category := make([]string, len(entries))
	for i, e := range entries {
		if excluded[groupKey(e.Group)] {
			continue
		}
		key, name := groupKey(e.Group), e.Group
		if needCountry {
			country := countries.country(e.Group, e.Name)
			if excluded[countryKey(country)] {
				continue
			}
			if o.Categories == CategoriesCountry {
				key, name = countryKey(country), country
			}
		}
		category[i] = key
		index, ok := seen[key]
		if !ok {
			index = len(categories)
			seen[key] = index
			categories = append(categories, derivedCategory{key: key, name: name})
		}
		if !categories[index].turnsOn && turnsOn(e.Group) {
			categories[index].turnsOn = true
		}
	}
	if o.Categories == CategoriesCountry {
		slices.SortStableFunc(categories, func(a, b derivedCategory) int {
			return compareCountries(a.name, b.name)
		})
	}
	var channels []derivedChannel
	merged := map[string]int{}
	for i, e := range entries {
		if category[i] == "" {
			continue
		}
		label, rank := streamQuality(e.Name)
		if o.Channels == ChannelsOriginal {
			channels = append(channels, derivedChannel{key: "s:" + e.Key, id: e.Key, category: category[i], name: e.Name, logo: e.Logo,
				guideID: e.GuideID, number: e.Number, guideNumber: e.GuideNumber, streams: []derivedStream{{entry: e.Key, label: cmp.Or(label, "Live"), rank: rank}},
				turnsOn: o.NewChannels && turnsOn(e.Group)})
			continue
		}
		name := mergeKey(e.Name)
		if name == "" {
			name = "\x00" + e.Key
		}
		sum := sha256.Sum256([]byte(category[i] + "\n" + name))
		digest := hex.EncodeToString(sum[:8])
		key := "m:" + digest
		index, ok := merged[key]
		if !ok {
			index = len(channels)
			merged[key] = index
			channels = append(channels, derivedChannel{key: key, id: "m" + digest, category: category[i], name: cleanName(e.Name),
				logo: e.Logo, number: e.Number, guideNumber: e.GuideNumber})
		}
		c := &channels[index]
		if c.guideID == "" {
			c.guideID = e.GuideID
		}
		if c.logo == "" {
			c.logo = e.Logo
		}
		c.streams = append(c.streams, derivedStream{entry: e.Key, label: label, rank: rank})
		c.turnsOn = c.turnsOn || o.NewChannels && turnsOn(e.Group)
	}
	if o.Channels == ChannelsMerged {
		for i := range channels {
			streams := channels[i].streams
			slices.SortStableFunc(streams, func(a, b derivedStream) int { return a.rank - b.rank })
			for j := range streams {
				if streams[j].label == "" {
					streams[j].label = "Source " + strconv.Itoa(j+1)
				}
			}
		}
	}
	return categories, channels
}
