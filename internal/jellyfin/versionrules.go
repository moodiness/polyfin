package jellyfin

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
)

// The version rules (Settings › Playback › Version order) hide some of a
// title's versions and order the others, before the user's quality group
// leaves out those taller than it. They read what Polyfin knows of each
// version without reading it: its analysis when there is one, else
// RemuxDB's description of its file, else its addon's labels (see
// library.ReadLabels). A version a rule knows nothing of comes after those
// it knows, and is never hidden by it. Merged channels keep their own
// order: only titles' versions follow the rules.

// versionRules are the settings' rules, with the audio language and the
// region of it the user prefers, which the language criterion reads, and
// the user's version filters.
type versionRules struct {
	order []string
	// codecs is the order of the codec criterion, sources that of the
	// source criterion.
	codecs  []string
	sources []accounts.ID
	// hideRules are the settings' rules hiding versions but the label
	// rules.
	hideRules
	language string
	// region is the regional variant of language preferred, empty for
	// none (see trackPreferences.audioRegion).
	region string
	// editions is the order of the edition criterion; perMinute, the size
	// in bytes a minute the size-per-minute criterion aims at, 0 for the
	// largest.
	editions  []string
	perMinute int64
	// labels are the label rules, in the settings' order.
	labels []labelRule
	// set tells criteria are set: without, the versions known not to be
	// ready on their debrid service come last (see compare). Label rules
	// that score alone and reliability alone keep this default.
	set bool
	// Device-specific playback errors apply even without a saved profile.
	device       accounts.ID
	budget       PlaybackPreview
	localNetwork bool
	// filters are the user's version filters, their own or their group's,
	// which hide more of the versions the rules above leave.
	filters versionFilters
}

// hideRules hide versions by what is known of them, as the settings' rules
// and a user's version filters both do.
type hideRules struct {
	// larger hides the versions larger than so many bytes, 0 none.
	larger       int64
	hiddenCodecs []string
	// releases are the kinds of low-quality releases hidden (see
	// library.Labels.Releases).
	releases []string
	// words are the words hiding versions, in lower case.
	words []string
}

func newHideRules(largerGB int, codecs, releases, words []string) hideRules {
	rules := hideRules{larger: int64(largerGB) * 1e9, hiddenCodecs: codecs, releases: releases}
	for _, word := range words {
		rules.words = append(rules.words, strings.ToLower(word))
	}
	return rules
}

// hides reports whether a rule may hide versions.
func (h hideRules) hides() bool {
	return h.larger > 0 || len(h.hiddenCodecs) > 0 || len(h.releases) > 0 || len(h.words) > 0
}

// hiddenBy tells the rule hiding a version, and what of the version it
// reads, empty when none hides it: "larger", the limit in GB, for a
// version known to be larger; "codec", its codec, when hidden; "release",
// the kind of low-quality release its labels tag it as, when hidden;
// "words", a word hiding it, in lower case, that its labels, its name and
// description and its file name, hold.
func (h hideRules) hiddenBy(version library.Version, facts versionFacts) (rule, detail string) {
	if h.larger > 0 && facts.size > h.larger {
		return "larger", strconv.FormatInt(h.larger/1e9, 10)
	}
	if facts.codec != "" && slices.Contains(h.hiddenCodecs, facts.codec) {
		return "codec", facts.codec
	}
	if i := slices.IndexFunc(version.Labels.Releases, func(kind string) bool { return slices.Contains(h.releases, kind) }); i >= 0 {
		return "release", version.Labels.Releases[i]
	}
	if len(h.words) > 0 {
		labels := strings.ToLower(version.Name + "\n" + version.Filename)
		if i := slices.IndexFunc(h.words, func(word string) bool { return strings.Contains(labels, word) }); i >= 0 {
			return "words", h.words[i]
		}
	}
	return "", ""
}

// key names what the rules hide.
func (h hideRules) key() string {
	return strconv.FormatInt(h.larger, 10) + "|" + strings.Join(h.hiddenCodecs, ",") + "|" + strings.Join(h.releases, ",") + "|" +
		strings.Join(h.words, "\n")
}

// versionFilters are a user's version filters (see
// accounts.VersionFilters), ready to read versions: the hide rules, and
// languages, the audio languages kept, by ISO 639-2/B code.
type versionFilters struct {
	hideRules
	languages []string
}

func newVersionFilters(filters accounts.VersionFilters) versionFilters {
	return versionFilters{hideRules: newHideRules(filters.LargerGB, filters.HiddenCodecs, filters.HiddenReleases, filters.Words),
		languages: filters.AudioLanguages}
}

// hides reports whether a filter may hide versions.
func (f versionFilters) hides() bool {
	return f.hideRules.hides() || len(f.languages) > 0
}

// hiddenBy tells the filter hiding a version, as hideRules.hiddenBy does,
// or "language", with its audio languages, for a version known to carry
// none of the languages kept, which the preferred audio language criterion
// would rank among the others (see versionRules.languageRank): a version
// whose labels say it has several languages without naming them all, and
// one whose languages are unknown, are kept. A track tagged with a code no
// ISO 639 language has, such as one of the local range qaa to qtz, is of
// an unknown language.
func (f versionFilters) hiddenBy(version library.Version, facts versionFacts) (rule, detail string) {
	if rule, detail := f.hideRules.hiddenBy(version, facts); rule != "" {
		return rule, detail
	}
	if len(f.languages) == 0 || facts.multi || len(facts.languages) == 0 ||
		slices.ContainsFunc(facts.languages, func(code string) bool { return !localization.KnownLanguage(code) }) {
		return "", ""
	}
	if slices.ContainsFunc(facts.languages, func(code string) bool {
		return slices.ContainsFunc(f.languages, func(kept string) bool { return localization.SameLanguage(code, kept) })
	}) {
		return "", ""
	}
	return "language", strings.Join(facts.languages, ",")
}

// hidden reports whether a filter hides a version.
func (f versionFilters) hidden(version library.Version, facts versionFacts) bool {
	rule, _ := f.hiddenBy(version, facts)
	return rule != ""
}

// key names what the filters hide.
func (f versionFilters) key() string {
	return f.hideRules.key() + "|" + strings.Join(f.languages, ",")
}

// labelRule is a label rule with its word in lower case, or its regular
// expression compiled.
type labelRule struct {
	accounts.VersionLabelRule
	word    string
	pattern *regexp.Regexp
}

// labelPatterns are the label rules' regular expressions compiled, by
// their text: the rules are read for every list of versions, and change
// rarely.
var labelPatterns sync.Map

// maxLabelBytes bounds the labels a label rule reads, as
// accounts.CompileLabelRule bounds its expression: a version's name and
// file name, cut beyond.
const maxLabelBytes = 4096

// newVersionRules returns the rules settings set, without the user's
// preferred audio language and filters. Scoring label rules order the
// versions by their score after the criteria when the labels criterion is
// not among them.
func newVersionRules(settings accounts.Settings) versionRules {
	rules := versionRules{order: settings.VersionOrder, codecs: settings.VersionCodecOrder, sources: settings.VersionSourceOrder,
		hideRules: newHideRules(settings.HideVersionsLargerGB, settings.HiddenVersionCodecs, settings.HiddenReleases, settings.HiddenVersionWords),
		editions:  settings.VersionEditionOrder, perMinute: int64(settings.VersionMBPerMinute) * 1e6, set: slices.ContainsFunc(settings.VersionOrder, func(c string) bool { return c != "reliability" })}
	scored := false
	for _, setting := range settings.VersionLabelRules {
		rule := labelRule{VersionLabelRule: setting, word: strings.ToLower(setting.Text)}
		if setting.Regex {
			compiled, ok := labelPatterns.Load(setting.Text)
			if !ok {
				pattern, err := accounts.CompileLabelRule(setting.Text)
				if err != nil {
					continue
				}
				compiled, _ = labelPatterns.LoadOrStore(setting.Text, pattern)
			}
			rule.pattern = compiled.(*regexp.Regexp)
		}
		rules.labels = append(rules.labels, rule)
		scored = scored || !setting.Hide
	}
	if scored && !slices.Contains(rules.order, "labels") {
		rules.order = append(slices.Clone(rules.order), "labels")
	}
	return rules
}

// userRules returns the rules settings set for user, with their version
// filters, without their preferred audio language.
func (h *Handler) userRules(user accounts.User) versionRules {
	rules := newVersionRules(h.Accounts.Settings())
	rules.filters = newVersionFilters(user.VersionFilters)
	return rules
}

// rulesFor returns the rules settings set for user, with their version
// filters: with their preferred audio language and region when a
// criterion reads them.
func (h *Handler) rulesFor(ctx context.Context, user accounts.User) versionRules {
	rules := h.userRules(user)
	rules.budget = h.deviceBudget(ctx, user)
	if rules.budget.Target > 0 {
		rules.localNetwork = callerFrom(ctx).local
	}
	if rules.budget.Target > 0 || slices.Contains(rules.order, "reliability") {
		rules.device = callerFrom(ctx).Device.ID
	}
	if slices.Contains(rules.order, "language") {
		preferences := h.trackPreferences(ctx, user)
		rules.language, rules.region = preferences.audioLanguage, preferences.audioRegion
	}
	return rules
}

// key names what orders versions under the rules: the criteria, and
// whether they are set, the order of the codecs, that of the sources, the
// language and region the user prefers, the order of the editions, the
// size a minute aimed at, the label rules and the user's version filters.
func (r versionRules) key() string {
	sources := make([]string, len(r.sources))
	for i, source := range r.sources {
		sources[i] = source.String()
	}
	labels := make([]string, len(r.labels))
	for i, rule := range r.labels {
		labels[i] = fmt.Sprintf("%t:%d:%t:%s", rule.Regex, rule.Score, rule.Hide, rule.Text)
	}
	return strings.Join(r.order, ",") + "|" + strconv.FormatBool(r.set) + "|" + strings.Join(r.codecs, ",") + "|" + strings.Join(sources, ",") +
		"|" + r.language + "|" + r.region + "|" + strings.Join(r.editions, ",") + "|" + strconv.FormatInt(r.perMinute, 10) + "|" +
		strings.Join(labels, "\n") + "|" + r.filters.key()
}

// orderKey names what orders a user's versions of a title (see ordered):
// the rules (see versionRules.key), the user's quality group, Play local
// files first, and the app the order is made for (see appOrder). A page
// keeps the versions it lists in place only while it stays the same.
func orderKey(rules versionRules, user accounts.User, app *appOrder) string {
	device := app.key()
	if rules.device != (accounts.ID{}) && app == nil {
		device = "history:" + rules.device.String()
	}
	if rules.budget.Target > 0 {
		device += ":" + strconv.FormatBool(rules.localNetwork) + ":" + strconv.FormatInt(rules.budget.Target, 10)
	}
	return rules.key() + "|" + strconv.Itoa(user.QualityGroup) + "|" + strconv.FormatBool(user.LocalFirst) + "|" + device
}

// pageKey is the orderKey of the versions a user's app is offered.
func (h *Handler) pageKey(ctx context.Context, user accounts.User) string {
	return orderKey(h.rulesFor(ctx, user), user, h.appOrderFor(ctx, user))
}

// hides reports whether a rule of the settings may hide versions.
func (r versionRules) hides() bool {
	return r.hideRules.hides() || slices.ContainsFunc(r.labels, func(rule labelRule) bool { return rule.Hide })
}

// shown applies the hide steps to a title's versions, known telling what
// is known of each: the settings' rules first, then the user's filters on
// what they leave, each step keeping every version it is given when it
// would hide them all.
func (r versionRules) shown(versions []library.Version, known func(library.Version) versionFacts) []library.Version {
	kept := versions
	if r.hides() || slices.ContainsFunc(versions, elsewhere) {
		if shown := slices.DeleteFunc(slices.Clone(kept), func(v library.Version) bool { return r.hidden(v, known(v)) }); len(shown) > 0 {
			kept = shown
		}
	}
	if r.filters.hides() {
		if shown := slices.DeleteFunc(slices.Clone(kept), func(v library.Version) bool { return r.filters.hidden(v, known(v)) }); len(shown) > 0 {
			kept = shown
		}
	}
	return kept
}

// labelText is what the label rules read of a version: its labels, its
// name and description and its file name, cut at maxLabelBytes.
func labelText(version library.Version) string {
	text := version.Name + "\n" + version.Filename
	if len(text) > maxLabelBytes {
		text = strings.ToValidUTF8(text[:maxLabelBytes], "")
	}
	return text
}

// matches reports whether a label rule matches a version's labels (see
// labelText), lower being them in lower case.
func (rule labelRule) matches(text, lower string) bool {
	if rule.pattern != nil {
		return rule.pattern.MatchString(text)
	}
	return !rule.Regex && strings.Contains(lower, rule.word)
}

// labelScore is a version's score under the label rules, the sum of the
// scores of those matching it, with the text of every rule matching it,
// scoring or hiding, in the settings' order.
func (r versionRules) labelScore(version library.Version) (score int, matched []string) {
	if len(r.labels) == 0 {
		return 0, nil
	}
	text := labelText(version)
	lower := strings.ToLower(text)
	for _, rule := range r.labels {
		if rule.matches(text, lower) {
			score += rule.Score
			matched = append(matched, rule.Text)
		}
	}
	return score, matched
}

// elsewhere reports whether a version's labels name another title than
// its own: another episode, a season without it, or another movie's year
// (see library.OtherTitle). Such a version is always hidden, as a rule
// hides one, without a setting.
func elsewhere(version library.Version) bool {
	return version.Labels.Elsewhere != ""
}

// reordered reports whether the versions a user is offered may be ordered
// otherwise than by the addons, or some hidden: with the user's quality
// group, Play local files first, the version rules, the user's version
// filters, or an order for the app asking (see appOrder, and offered).
func (h *Handler) reordered(ctx context.Context, user accounts.User) bool {
	rules := h.userRules(user)
	return networkPlayback(ctx, user) != (accounts.NetworkPlayback{}) || user.QualityGroup > 0 || user.LocalFirst || len(rules.order) > 0 || rules.hides() || rules.filters.hides() ||
		h.appOrderFor(ctx, user) != nil
}

// hiddenVersion reports whether the hide rules, or the user's version
// filters, hide a version among its title's versions, for a user: a
// version an app names by its own identifier, which it may have been shown
// before a rule hid it.
func (h *Handler) hiddenVersion(ctx context.Context, user accounts.User, version library.Version) bool {
	rules := h.userRules(user)
	if !rules.hides() && !elsewhere(version) && !rules.filters.hides() {
		return false
	}
	if facts := h.versionFacts(ctx, version); !rules.hidden(version, facts) && !rules.filters.hidden(version, facts) {
		return false
	}
	versions, err := h.Library.Versions(ctx, user, version.Item)
	if err != nil {
		return false
	}
	// The version among the others that did not fail lately: each step
	// that would hide every version hides none.
	versions = slices.DeleteFunc(versions, func(other library.Version) bool { return other.ID == version.ID || h.Playback.Failed(other.ID) })
	facts := map[accounts.ID]versionFacts{}
	known := func(v library.Version) versionFacts {
		if f, ok := facts[v.ID]; ok {
			return f
		}
		facts[v.ID] = h.versionFacts(ctx, v)
		return facts[v.ID]
	}
	return !slices.ContainsFunc(rules.shown(append(versions, version), known), func(v library.Version) bool { return v.ID == version.ID })
}

// versionFacts are what the rules know of a version: its height, size and
// video codec, 0 or empty when unknown, its range, its audio languages,
// by ISO 639-2/B code, and multi when its labels say it has several
// without naming them all; variants, its audio languages with their
// regions, each a variant of localization.AudioVariants where its region
// is known, else its language's code; and source, the rank of its source
// for the source criterion (see sourceRanks). tier is its source tier, of
// library.Tiers, audio its best audio format, edition its edition, of
// accounts.VersionEditions, empty, zero or empty when unknown, and
// perMinute its size in bytes a minute of its runtime, 0 when either is
// unknown; score is its score under the label rules (see labelScore).
// cache is its rank for the cached criterion (see cacheRank), and seeders
// its torrent's seeders, 0 when unknown.
type versionFacts struct {
	height      int
	size        int64
	codec       string
	hdr         library.DynamicRange
	languages   []string
	multi       bool
	variants    []string
	source      int
	tier        string
	audio       library.AudioFormat
	edition     string
	perMinute   int64
	score       int
	cache       int
	seeders     int
	bitrate     int64
	reliability int
}

// versionFacts finds what is known of a version without reading it: each
// fact from its analysis when the analysis tells it, else from RemuxDB's
// description of its file, else from its addon's labels, as its height,
// its size given by the addon (videoSize), and the words of its labels
// (see library.ReadLabels).
func (h *Handler) versionFacts(ctx context.Context, version library.Version) versionFacts {
	return factsFromAnalyses(version, h.knownAnalyses(ctx, version))
}

func factsFromAnalyses(version library.Version, known []media.Analysis) versionFacts {
	var facts versionFacts
	ranged, spoken, heard := false, false, false
	var runtime time.Duration
	for _, analysis := range known {
		if facts.bitrate == 0 && analysis.Bitrate > 0 {
			facts.bitrate = analysis.Bitrate
		}
		if runtime == 0 {
			runtime = analysis.Duration
		}
		if audio, ok := library.AnalysisAudio(analysis); ok && !heard {
			facts.audio, heard = audio, true
		}
		facts.height = cmp.Or(facts.height, videoHeight(analysis))
		if facts.size == 0 {
			facts.size = analysis.Size
		}
		if i := slices.IndexFunc(analysis.Streams, func(s media.Stream) bool { return s.Type == "video" && !s.AttachedPicture }); i >= 0 {
			video := analysis.Streams[i]
			if facts.codec == "" {
				facts.codec = video.Codec
			}
			if !ranged {
				facts.hdr, ranged = library.StandardRange, true
				if playback.HighRange(video) {
					facts.hdr = library.HighRange
				}
			}
		}
		if languages, variants := audioLanguages(analysis); !spoken && len(languages) > 0 {
			facts.languages, facts.variants, spoken = languages, variants, true
		}
	}
	labels := version.Labels
	facts.height = cmp.Or(facts.height, version.Height)
	facts.size = cmp.Or(facts.size, version.Size)
	facts.codec = cmp.Or(facts.codec, labels.Codec)
	if !ranged {
		facts.hdr = labels.Range
	}
	if !spoken {
		facts.languages, facts.multi = labels.Languages, labels.Multi
		facts.variants = slices.Clone(labels.Regions)
		for _, code := range labels.Languages {
			if !slices.ContainsFunc(labels.Regions, func(variant string) bool { return localization.VariantLanguage(variant) == code }) {
				facts.variants = append(facts.variants, code)
			}
		}
	}
	facts.tier, facts.edition = labels.Tier, labels.Edition
	if !heard {
		facts.audio = labels.Audio
	}
	runtime = cmp.Or(runtime, version.Runtime)
	facts.cache, facts.seeders = cacheRank(version.Cached), version.Seeders
	if facts.size > 0 && runtime >= time.Minute {
		facts.perMinute = int64(float64(facts.size) / runtime.Minutes())
		if facts.bitrate == 0 {
			facts.bitrate = int64(float64(facts.size) * 8 / runtime.Seconds())
		}
	}
	return facts
}

// knownAnalyses are what describes a version's file without reading it,
// best first: its analysis, then RemuxDB's description; each when there.
func (h *Handler) knownAnalyses(ctx context.Context, version library.Version) []media.Analysis {
	known, _ := h.versionEvidence(ctx, version)
	return known
}

// Only an analysis by this server is evidence that it read the file.
func (h *Handler) versionEvidence(ctx context.Context, version library.Version) ([]media.Analysis, bool) {
	var known []media.Analysis
	analysis, analyzed := h.Playback.Analyzed(ctx, version.ID)
	if analyzed {
		known = append(known, analysis)
	}
	if described, ok := h.RemuxDB.Described(version); ok {
		known = append(known, described)
	}
	return known, analyzed
}

// audioLanguages are the languages of an analysis's audio tracks, by ISO
// 639-2/B code, those tagged with none left out, and their variants (see
// versionFacts): each track's of localization.AudioVariants, read from its
// tag and its title, else its language's code.
func audioLanguages(analysis media.Analysis) (languages, variants []string) {
	for _, stream := range analysis.Streams {
		if stream.Type != "audio" || localization.Undetermined(stream.Language) {
			continue
		}
		code := localization.LanguageCode(stream.Language)
		if !slices.Contains(languages, code) {
			languages = append(languages, code)
		}
		if variant := cmp.Or(localization.AudioVariant(stream.Language, stream.Title), code); !slices.Contains(variants, variant) {
			variants = append(variants, variant)
		}
	}
	return languages, variants
}

// hidden reports whether a rule of the settings hides a version (see
// hiddenBy).
func (r versionRules) hidden(version library.Version, facts versionFacts) bool {
	rule, _ := r.hiddenBy(version, facts)
	return rule != ""
}

// hiddenBy tells the rule of the settings hiding a version, and what of
// the version it reads, empty when none hides it: "elsewhere", the marker
// naming another title (see elsewhere), or one of hideRules.hiddenBy.
func (r versionRules) hiddenBy(version library.Version, facts versionFacts) (rule, detail string) {
	if elsewhere(version) {
		return "elsewhere", version.Labels.Elsewhere
	}
	if rule, detail := r.hideRules.hiddenBy(version, facts); rule != "" {
		return rule, detail
	}
	// "label", the text of the first label rule hiding it that matches its
	// labels: the label rules come after the others.
	if slices.ContainsFunc(r.labels, func(label labelRule) bool { return label.Hide }) {
		text := labelText(version)
		lower := strings.ToLower(text)
		for _, label := range r.labels {
			if label.Hide && label.matches(text, lower) {
				return "label", label.Text
			}
		}
	}
	return "", ""
}

// compare orders two versions by the criteria, each grouping them and the
// next sorting within them; 0 when they tie on all of them. With no
// criterion set, the versions known not to be ready on their debrid
// service come after the others, which keep the addons' order.
func (r versionRules) compare(a, b versionFacts) int {
	if ua, ub := a.cache == cacheUnready, b.cache == cacheUnready; !r.set && ua != ub {
		if ua {
			return 1
		}
		return -1
	}
	if target := r.budget.Target; target > 0 {
		if c := cmp.Compare(bitrateRank(a.bitrate, target), bitrateRank(b.bitrate, target)); c != 0 {
			return c
		}
	}
	for _, criterion := range r.order {
		if c := r.criterion(criterion, a, b); c != 0 {
			return c
		}
	}
	return 0
}

// criterion orders two versions by one criterion, those it knows nothing
// of last.
func (r versionRules) criterion(criterion string, a, b versionFacts) int {
	switch criterion {
	case "language":
		return cmp.Compare(r.languageRank(a), r.languageRank(b))
	case "resolution-high":
		return knownFirst(a.height, b.height, -1)
	case "resolution-low":
		return knownFirst(a.height, b.height, 1)
	case "size-large":
		return knownFirst(a.size, b.size, -1)
	case "size-small":
		return knownFirst(a.size, b.size, 1)
	case "codec":
		return cmp.Compare(r.codecRank(a.codec), r.codecRank(b.codec))
	case "hdr-first":
		return cmp.Compare(rangeRank(a.hdr, library.HighRange), rangeRank(b.hdr, library.HighRange))
	case "hdr-last":
		return cmp.Compare(rangeRank(a.hdr, library.StandardRange), rangeRank(b.hdr, library.StandardRange))
	case "source":
		return cmp.Compare(a.source, b.source)
	case "size-per-minute":
		if r.perMinute == 0 {
			return knownFirst(a.perMinute, b.perMinute, -1)
		}
		return knownFirst(r.perMinuteDistance(a.perMinute), r.perMinuteDistance(b.perMinute), 1)
	case "tier":
		return cmp.Compare(tierRank(a.tier), tierRank(b.tier))
	case "audio":
		return audioOrder(a.audio, b.audio)
	case "edition":
		return cmp.Compare(r.editionRank(a.edition), r.editionRank(b.edition))
	case "labels":
		return cmp.Compare(b.score, a.score)
	case "cached":
		return cmp.Compare(a.cache, b.cache)
	case "reliability":
		return cmp.Compare(a.reliability, b.reliability)
	case "seeders":
		return knownFirst(a.seeders, b.seeders, -1)
	}
	return 0
}

// perMinuteDistance is how far a size a minute is from the one aimed at,
// plus one so that 0 stays unknown: 0 for an unknown size.
func (r versionRules) perMinuteDistance(perMinute int64) int64 {
	if perMinute == 0 {
		return 0
	}
	return max(perMinute-r.perMinute, r.perMinute-perMinute) + 1
}

// tierRank ranks a source tier in the order of library.Tiers, unknown
// last.
func tierRank(tier string) int {
	if i := slices.Index(library.Tiers, tier); i >= 0 {
		return i
	}
	return len(library.Tiers)
}

// audioOrder orders two audio formats for the audio criterion: lossless
// and object based first (see library.AudioFormat.Rank), then those with
// more channels, unknown last.
func audioOrder(a, b library.AudioFormat) int {
	var unknown library.AudioFormat
	switch {
	case a == unknown && b == unknown:
		return 0
	case a == unknown:
		return 1
	case b == unknown:
		return -1
	}
	if c := cmp.Compare(b.Rank(), a.Rank()); c != 0 {
		return c
	}
	return knownFirst(a.Channels, b.Channels, -1)
}

// editionRank ranks an edition in the order of the edition criterion; a
// version whose labels name none counts as the theatrical cut, which
// releases do not name.
func (r versionRules) editionRank(edition string) int {
	if i := slices.Index(r.editions, cmp.Or(edition, "theatrical")); i >= 0 {
		return i
	}
	return len(r.editions)
}

// knownFirst compares two values, 0 being unknown, the known first, in
// the direction of sign: 1 for the lowest first, -1 for the highest.
func knownFirst[T int | int64](a, b T, sign int) int {
	switch {
	case a == 0 && b == 0:
		return 0
	case a == 0:
		return 1
	case b == 0:
		return -1
	}
	return sign * cmp.Compare(a, b)
}

// languageRank ranks a version for the user's preferred audio language:
// the versions known to carry it first, then those whose labels say they
// have several languages without naming it, then those of unknown
// language, then the others. Without a preference, all rank the same.
// With a preferred region, the versions carrying the language rank among
// themselves: those carrying it in that region first, then those carrying
// it with no known region, then those carrying it only in other regions.
func (r versionRules) languageRank(facts versionFacts) int {
	switch {
	case r.language == "":
		return 0
	case slices.ContainsFunc(facts.languages, func(code string) bool { return localization.SameLanguage(code, r.language) }):
		switch {
		case r.region == "" || slices.Contains(facts.variants, r.region):
			return 0
		case slices.Contains(facts.variants, localization.LanguageCode(r.language)):
			return 1
		}
		return 2
	case facts.multi:
		return 3
	case len(facts.languages) == 0:
		return 4
	}
	return 5
}

// The ranks of a version for the cached criterion, by what its addon says
// of its file on the debrid service (see library.Version.Cached): ready,
// unknown, not ready.
const (
	cacheReady = iota
	cacheUnknown
	cacheUnready
)

// cacheRank ranks a version for the cached criterion.
func cacheRank(cached *bool) int {
	switch {
	case cached == nil:
		return cacheUnknown
	case *cached:
		return cacheReady
	}
	return cacheUnready
}

// uncached reports whether a version's addon says its debrid service does
// not hold its file ready. With no criterion set, such versions come after
// the others (see versionRules.compare).
func uncached(version library.Version) bool {
	return cacheRank(version.Cached) == cacheUnready
}

// codecRank ranks a video codec in the order of the codec criterion: the
// codecs it does not list after those it lists, unknown last.
func (r versionRules) codecRank(codec string) int {
	if codec == "" {
		return len(r.codecs) + 1
	}
	if i := slices.Index(r.codecs, codec); i >= 0 {
		return i
	}
	return len(r.codecs)
}

// sourceRanks ranks the sources of a title's versions, listed in the
// addons' order, for the source criterion: the sources the rules list
// first, in their order, then the others in the order their versions come
// in, by the first place of their versions. A source installed since the
// list was saved, and a user's own addon, which come after the server's,
// thus come after the sources listed.
func (r versionRules) sourceRanks(versions []library.Version) map[accounts.ID]int {
	ranks := make(map[accounts.ID]int, len(r.sources))
	for i, source := range r.sources {
		ranks[source] = i
	}
	next := len(r.sources)
	for _, version := range versions {
		if _, ok := ranks[version.Origin.Addon]; !ok {
			ranks[version.Origin.Addon] = next
			next++
		}
	}
	return ranks
}

// rangeRank ranks a range: first first, then the other known, unknown
// last.
func rangeRank(hdr, first library.DynamicRange) int {
	switch hdr {
	case first:
		return 0
	case library.UnknownRange:
		return 2
	}
	return 1
}

// ordered applies the rules and the user's quality group to a title's
// versions, those of item that failed lately already left out: the hide
// rules first, then the user's version filters on what they leave, each
// keeping every version when it would hide them all (see shown); then
// the quality group, leaving out the versions taller than it while one
// fits or has an unknown height, else keeping them all, the closest to the
// group first; then the criteria, ties keeping the addons' order, or with
// none set the versions known not to be ready on their provider last (see
// versionRules.compare). Then, for the app asking, the versions it plays at
// the least cost come first (see playCost), among those playing the user's
// languages as well as the first known does (see appOrder); last, Play
// local files first puts the local files before the others for the users
// given it (see localfirst.go), each side keeping the order above. With
// criteria or an order for the app, a page of the title open keeps the
// versions it shows in place (see keptInPlace).
func (h *Handler) ordered(ctx context.Context, user accounts.User, item library.Item, versions []library.Version) []library.Version {
	rules := h.rulesFor(ctx, user)
	var sources map[accounts.ID]int
	if slices.Contains(rules.order, "source") {
		sources = rules.sourceRanks(versions)
	}
	facts := make(map[accounts.ID]versionFacts, len(versions))
	for _, version := range versions {
		known := h.versionFacts(ctx, version)
		known.source = sources[version.Origin.Addon]
		known.score, _ = rules.labelScore(version)
		facts[version.ID] = known
	}
	kept := rules.shown(versions, func(v library.Version) versionFacts { return facts[v.ID] })
	closest := false
	if user.QualityGroup > 0 {
		fitting := slices.DeleteFunc(slices.Clone(kept), func(v library.Version) bool { return !user.FitsGroup(facts[v.ID].height) })
		if len(fitting) > 0 {
			kept = fitting
		} else {
			// Every height is known: an unknown one fits.
			closest = true
		}
	}
	app := h.appOrderFor(ctx, user)
	var costs map[accounts.ID]playCost
	place := make(map[accounts.ID]int, len(kept))
	for i, version := range kept {
		place[version.ID] = i
	}
	compare := func(a, b library.Version) int {
		if user.LocalFirst {
			if c := cmp.Compare(remoteRank(a), remoteRank(b)); c != 0 {
				return c
			}
		}
		if c := cmp.Compare(costRank(costs, a.ID), costRank(costs, b.ID)); c != 0 {
			return c
		}
		fa, fb := facts[a.ID], facts[b.ID]
		if closest {
			if c := cmp.Compare(fa.height, fb.height); c != 0 {
				return c
			}
		}
		if c := rules.compare(fa, fb); c != 0 {
			return c
		}
		return cmp.Compare(place[a.ID], place[b.ID])
	}
	if app != nil {
		// Anchor the app's cost and language checks to the original order.
		slices.SortFunc(kept, compare)
		// The versions the app plays at the least cost move first, those
		// whose languages are as good as the first version's known in the
		// order above, on each side of Play local files first.
		played := h.appPlays(ctx, app, user, item, kept)
		firsts := map[int]playedLanguages{}
		costs = make(map[accounts.ID]playCost, len(played))
		for _, version := range kept {
			side := 0
			if user.LocalFirst {
				side = remoteRank(version)
			}
			plays, known := played[version.ID]
			if !known {
				continue
			}
			first, found := firsts[side]
			if !found {
				first, firsts[side] = plays.languages, plays.languages
			}
			costs[version.ID] = plays.cost
			if !plays.languages.asGoodAs(first) {
				costs[version.ID] = costOverCap
			}
		}
	}
	// Use a single snapshot. Parsing links inside the comparator would
	// repeat the work and allow the order to change during a sort.
	if len(kept) > 1 {
		if stats := h.sourceHistory(user.ID, rules); len(stats) > 0 {
			for _, v := range kept {
				f := facts[v.ID]
				f.reliability = reliabilityRank(stats[sourceKey(v)], f.bitrate)
				facts[v.ID] = f
			}
		}
	}
	slices.SortFunc(kept, compare)
	if !callerFrom(ctx).preview && (len(rules.order) > 0 || app != nil || rules.budget.Target > 0) && len(kept) > 0 {
		if shown := h.watched.shown(user.ID, kept[0].Item, orderKey(rules, user, app)); len(shown) > 0 {
			kept = keptInPlace(kept, shown, compare)
		}
	}
	return kept
}

// costRank is how a version ranks for the app (see appOrder): its cost
// among costs, else unknownCost.
func costRank(costs map[accounts.ID]playCost, id accounts.ID) playCost {
	if cost, ok := costs[id]; ok {
		return cost
	}
	return unknownCost
}

// keptInPlace keeps the versions of shown, those an open page lists, in
// the order the page lists them, among sorted, a title's versions in the
// rules' order: the others take their places among them by compare, as
// they would among versions in the rules' order. The rules order versions
// by what is known of them, which grows as they are analyzed: a version
// whose analysis tells more than its labels would otherwise move on the
// page.
func keptInPlace(sorted []library.Version, shown []accounts.ID, compare func(a, b library.Version) int) []library.Version {
	// Most refreshes keep the same order, even when a late addon
	// inserts new choices. In that case the merge is already done.
	matched, last := 0, -1
	for i := range sorted {
		if matched < len(shown) && sorted[i].ID == shown[matched] {
			// A choice already shown wins ties over a new one.
			if i > last+1 && compare(sorted[i-1], sorted[i]) >= 0 {
				break
			}
			matched++
			last = i
		}
	}
	if matched == len(shown) {
		return sorted
	}

	at := make(map[accounts.ID]int, len(shown))
	for i, id := range shown {
		at[id] = i
	}
	// Sort positions so the versions themselves need copying only once.
	listed := make([]int, 0, min(len(sorted), len(shown)))
	coming := make([]int, 0, len(sorted)-cap(listed))
	for i := range sorted {
		if _, ok := at[sorted[i].ID]; ok {
			listed = append(listed, i)
		} else {
			coming = append(coming, i)
		}
	}
	slices.SortFunc(listed, func(a, b int) int { return cmp.Compare(at[sorted[a].ID], at[sorted[b].ID]) })
	merged := make([]library.Version, 0, len(sorted))
	for _, i := range coming {
		for len(listed) > 0 && compare(sorted[i], sorted[listed[0]]) >= 0 {
			merged, listed = append(merged, sorted[listed[0]]), listed[1:]
		}
		merged = append(merged, sorted[i])
	}
	for _, i := range listed {
		merged = append(merged, sorted[i])
	}
	return merged
}
