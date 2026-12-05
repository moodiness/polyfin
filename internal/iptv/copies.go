package iptv

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Copies of the other libraries' titles (Options.LibraryVersions).
//
// An Xtream account may list a movie or a series that another library
// holds too: an addon catalog's, another source's, a local folder's. With
// the option on, the library asks the source, beside the addons, for its
// copies of each movie and episode it lists versions of, by a CopyID that
// carries what the library knows of the title: its TMDB and IMDb ids, its
// name and year, an episode's season and number.
//
// A copy is never a guess. An entry is one when an id the provider gives
// it, in its list (iptv_titles, by index) or in the details get_vod_info
// or get_series_info gave and that are kept (iptv_details), is the
// title's, and no id it gives is another title's. An entry of the same
// name, as matching compares names (FoldName), and of a year one apart at
// most, or none, whose list gives no id the title has, is only a
// candidate: its details are asked in the background, at most
// maxConfirmations a title, once a request opens the title (see Opening),
// and it is a copy from then on if they give the title's id. Details
// that give none, or another, leave it out. A title without a TMDB or
// IMDb id has no copies; nor has a title without a year any by name.
//
// The copies are labelled as a group's versions (see labelled), with the
// audio language their name or category gives; one is kept per audio
// language and quality, the first in the provider's order; camera copies
// and telesyncs are left out. The library orders them with the other
// versions by its rules.
//
// Reading the copies of a title is one statement, by index, whatever the
// size of the list, and decodes no details but those of a series kept in
// memory (see descriptions.go): it asks the provider nothing. A movie
// matched by its list's id needs no request; a series needs its details
// once, for its episodes' files, kept as when it is opened; an entry
// matched by name one request, kept as well. Those requests are made in
// the background, one at a time, paced per host (see Pacer), each entry
// at most once per confirmationRetry, and confirmationsQueued at most
// wait at once: a title opened shows a copy that needed them the next
// time its versions are listed.

// CopyIDPrefix starts the identifiers a source that offers its titles as
// versions of the other libraries' is asked streams by (see CopyID).
const CopyIDPrefix = "polyfin-copy:"

// Wanted is what the library knows of a movie, or of an episode's series,
// that it asks a source's copies of: its type (movie or series), its
// TMDB and IMDb ids, its name and year, and an episode's season and
// number and air date (YYYY-MM-DD), "" when unknown.
type Wanted struct {
	Type            string
	TMDB, IMDb      string
	Name            string
	Year            int
	Season, Episode int
	Aired           string
}

// CopyID is the identifier a source is asked the streams of its copies of
// w by.
func CopyID(w Wanted) string {
	values := url.Values{"type": {w.Type}}
	set := func(key, value string) {
		if value != "" {
			values.Set(key, value)
		}
	}
	set("tmdb", w.TMDB)
	set("imdb", w.IMDb)
	set("name", w.Name)
	if w.Year > 0 {
		set("year", strconv.Itoa(w.Year))
	}
	if w.Type == typeSeries {
		set("season", strconv.Itoa(w.Season))
		set("episode", strconv.Itoa(w.Episode))
		set("aired", w.Aired)
	}
	return CopyIDPrefix + values.Encode()
}

// parseCopyID reads a CopyID.
func parseCopyID(id string) (Wanted, bool) {
	rest, ok := strings.CutPrefix(id, CopyIDPrefix)
	if !ok {
		return Wanted{}, false
	}
	values, err := url.ParseQuery(rest)
	if err != nil {
		return Wanted{}, false
	}
	w := Wanted{Type: values.Get("type"), TMDB: numeric(values.Get("tmdb")), IMDb: imdbID(values.Get("imdb")), Name: values.Get("name"),
		Aired: values.Get("aired")}
	w.Year, _ = strconv.Atoi(values.Get("year"))
	w.Season, _ = strconv.Atoi(values.Get("season"))
	w.Episode, _ = strconv.Atoi(values.Get("episode"))
	if w.Type != typeMovie && w.Type != typeSeries {
		return Wanted{}, false
	}
	return w, true
}

const (
	// maxConfirmations bounds the entries whose details one title's
	// copies ask, and copyCandidates the entries read for a title.
	maxConfirmations = 3
	copyCandidates   = 50
	// confirmationsQueued bounds the details waiting to be asked, and
	// confirmationRetry is how long an entry asked is not asked again.
	confirmationsQueued = 100
	confirmationRetry   = time.Hour
	// confirmationTimeout bounds one request of details, its wait for
	// its turn included.
	confirmationTimeout = 2 * time.Minute
)

// copyQuery reads, for each title of the arrays $2 to $6, by its place
// among them, the entries of source $1 of its type $2 that may be its
// copies, the entries its ids name first, 50 at most: those of its TMDB
// id $3 or IMDb id $4, and those of its name $5 as matching compares it,
// of its year $6 or one apart, or of no year,
// while the source offers its titles so and shows them; not those an
// administrator kept apart, whose list's TMDB id is wrong. Each comes
// with its audio language, whether it is a low-quality copy, the version
// of its source descriptions are kept at (see sourceState), and the ids
// and container of its details kept, with their version. The conditions
// name each index's predicate, so that the planner reads them by index
// whatever the parameters.
var copyQuery = `SELECT c.*, k.n FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::integer[])
		WITH ORDINALITY AS k(type, tmdb, imdb, match_name, year, n)
	CROSS JOIN LATERAL (SELECT ` + titleColumns + `, a.kind, a.manifest_url, a.manifest->>'name', ` + addons.ConfinedSQL("a") + `, i.user_agent,
		t.language, t.low_quality, i.xmin::text || ' ' || coalesce(i.fetched_at::text, ''), d.version AS details_version,
		coalesce(d.details->>'tmdb', ''), coalesce(d.details->>'imdb', ''), coalesce(d.details->>'extension', ''), t.position AS place
		FROM iptv_titles t JOIN iptv_sources i ON i.addon_id = t.addon_id JOIN addons a ON a.id = t.addon_id
		LEFT JOIN iptv_details d ON d.addon_id = t.addon_id AND d.type = t.type AND d.key = t.key
		WHERE t.addon_id = $1 AND t.type = k.type AND i.library_versions AND a.kind = 'xtream' AND ` + shownTitle + `
		AND (t.tmdb <> '' AND t.tmdb = k.tmdb OR t.imdb <> '' AND t.imdb = k.imdb
			OR t.match_name <> '' AND t.match_name = k.match_name AND (t.year IS NULL OR t.year BETWEEN k.year - 1 AND k.year + 1))
		AND NOT EXISTS (SELECT 1 FROM iptv_titles_apart p WHERE p.addon_id = t.addon_id AND p.type = t.type AND p.key = t.key)
		ORDER BY (t.tmdb <> '' AND t.tmdb = k.tmdb OR t.imdb <> '' AND t.imdb = k.imdb) DESC, t.position LIMIT ` + strconv.Itoa(copyCandidates) + `) c
	ORDER BY k.n, c.place`

// copyCandidate is an entry copyQuery read.
type copyCandidate struct {
	storedTitle
	language      string
	lowQuality    bool
	sourceVersion string
	// detailsVersion is that of its details kept, nil for none; their
	// ids and container follow.
	detailsVersion                             *string
	detailsTMDB, detailsIMDb, detailsExtension string
}

// copyVerdict is what an entry is to a title: a copy, not one, or not
// known until its details are asked.
type copyVerdict int

const (
	notCopy copyVerdict = iota
	isCopy
	unconfirmed
)

// agreement tells whether two lists of ids name the same title: 1 when
// one id both give is the same, -1 when one both give differs, which
// wins, 0 when they give none in common.
func agreement(tmdb, imdb string, w Wanted) int {
	result := 0
	for _, pair := range [][2]string{{tmdb, w.TMDB}, {imdb, w.IMDb}} {
		switch {
		case pair[0] == "" || pair[1] == "":
		case pair[0] != pair[1]:
			return -1
		default:
			result = 1
		}
	}
	return result
}

// verdict tells whether c is a copy of w, by the ids its list and its
// details kept give (see above): details of another version of the entry
// count as none.
func (c copyCandidate) verdict(w Wanted) copyVerdict {
	listed := agreement(c.TMDB, c.IMDb, w)
	if listed < 0 {
		return notCopy
	}
	if c.detailsVersion == nil || *c.detailsVersion != c.Version {
		if listed > 0 {
			return isCopy
		}
		return unconfirmed
	}
	switch detailed := agreement(c.detailsTMDB, c.detailsIMDb, w); {
	case detailed < 0:
		return notCopy
	case listed > 0 || detailed > 0:
		return isCopy
	}
	return notCopy
}

// answerable reports whether w may have copies: it has a TMDB or an IMDb
// id, and an episode its numbers, specials (season 0) excepted, which
// catalogs and providers number differently.
func (w Wanted) answerable() bool {
	return (w.TMDB != "" || w.IMDb != "") && (w.Type == typeMovie || w.Season > 0 && w.Episode > 0)
}

// copyStreams lists the streams of a source's copies of w (see above).
func (s *Service) copyStreams(ctx context.Context, source accounts.ID, w Wanted) ([]stremio.Stream, error) {
	if !w.answerable() {
		return nil, nil
	}
	candidates, err := s.copyCandidates(ctx, source, []Wanted{w})
	if err != nil {
		return nil, err
	}
	return s.copiesOf(ctx, source, w, candidates[0])
}

// copiesAhead answers, for the CopyIDs among ids, what Streams answers
// for each, in one statement for them all (see StreamsAhead), into
// result.
func (s *Service) copiesAhead(ctx context.Context, source accounts.ID, ids []string, result map[string][]stremio.Stream) error {
	var wanted []Wanted
	var asked []string
	for _, id := range ids {
		if w, ok := parseCopyID(id); ok && w.answerable() {
			wanted, asked = append(wanted, w), append(asked, id)
		} else if ok {
			result[id] = nil
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	candidates, err := s.copyCandidates(ctx, source, wanted)
	if err != nil {
		return err
	}
	for i, w := range wanted {
		if result[asked[i]], err = s.copiesOf(ctx, source, w, candidates[i]); err != nil {
			return err
		}
	}
	return nil
}

// copyCandidates reads the entries of a source that may be copies of each
// of wanted, at its place (see copyQuery).
func (s *Service) copyCandidates(ctx context.Context, source accounts.ID, wanted []Wanted) ([][]copyCandidate, error) {
	types, tmdb, imdb, names, years := make([]string, len(wanted)), make([]string, len(wanted)), make([]string, len(wanted)),
		make([]string, len(wanted)), make([]int, len(wanted))
	for i, w := range wanted {
		types[i], tmdb[i], imdb[i], years[i] = w.Type, w.TMDB, w.IMDb, w.Year
		if w.Year > 0 {
			// A title of no year has no copies by name.
			names[i] = FoldName(w.Name)
		}
	}
	rows, err := s.db.Query(ctx, copyQuery, source, types, tmdb, imdb, names, years)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := make([][]copyCandidate, len(wanted))
	for rows.Next() {
		var c copyCandidate
		var n int
		var place float64
		if err := scanTitle(rows, &c.storedTitle, &c.kind, &c.manifestAddress, &c.manifest, &c.confined, &c.userAgent, &c.language, &c.lowQuality,
			&c.sourceVersion, &c.detailsVersion, &c.detailsTMDB, &c.detailsIMDb, &c.detailsExtension, &place, &n); err != nil {
			return nil, err
		}
		c.manifestAddress = s.addons.OpenAddress(c.manifestAddress)
		candidates[n-1] = append(candidates[n-1], c)
	}
	return candidates, rows.Err()
}

// copiesOf lists the streams of the copies of w among candidates, the
// entries copyCandidates read for it; when the request opens the title,
// those whose details are to be asked are queued (see confirm).
func (s *Service) copiesOf(ctx context.Context, source accounts.ID, w Wanted, candidates []copyCandidate) ([]stremio.Stream, error) {
	var (
		copies []copyVersion
		due    []storedTitle
		kept   = map[string]bool{}
	)
	for _, c := range candidates {
		switch c.verdict(w) {
		case notCopy:
			continue
		case unconfirmed:
			due = append(due, c.storedTitle)
			continue
		}
		if c.lowQuality {
			continue
		}
		var stream stremio.Stream
		quality := c.Quality
		account := accountOf(c.kind, c.manifestAddress)
		if w.Type == typeMovie {
			extension := cmp.Or(c.Extension, c.detailsExtension)
			if extension == "" {
				// Only its details tell its file's container.
				due = append(due, c.storedTitle)
				continue
			}
			stream = c.vodStream(quality, account.vodURL("movie", c.Key, extension), nil)
		} else {
			d, err := s.description(ctx, sourceState{version: c.sourceVersion}, source, typeSeries, c.Key)
			if errors.Is(err, stremio.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if d.fetchDue(s.now()) {
				// Unknown, or old: its episodes are read in the background,
				// those kept listed meanwhile.
				due = append(due, c.storedTitle)
			}
			e, ok := numbered(d.details)[episodeNumbers{w.Season, w.Episode}]
			if !ok || !sameEpisode(w, e) {
				continue
			}
			quality = cmp.Or(e.Quality, quality)
			stream = c.vodStream(quality, account.vodURL("series", e.Key, e.Extension), nil)
		}
		// One copy per audio language and quality.
		if key := c.language + " " + sameQuality(quality); !kept[key] {
			kept[key] = true
			copies = append(copies, copyVersion{stream: stream, quality: quality, category: c.Category, language: c.language})
		}
	}
	if len(due) > 0 && IsOpening(ctx) {
		s.confirm(ctx, source, due[:min(len(due), maxConfirmations)])
	}
	return labelledCopies(copies), nil
}

// copyVersion is a copy's file, with what labels it.
type copyVersion struct {
	stream                      stremio.Stream
	quality, category, language string
}

// labelledCopies are the streams of copies, each labelled by its quality,
// its entry's category and its audio language, as a group's versions are
// (see labelled): the language as the version rules read it, by its
// English name, or MULTI.
func labelledCopies(copies []copyVersion) []stremio.Stream {
	streams := make([]stremio.Stream, len(copies))
	for i, c := range copies {
		var parts []string
		for _, part := range []string{c.quality, c.category, languageLabel(c.language)} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		streams[i] = c.stream
		streams[i].Description = strings.Join(parts, " · ")
	}
	return streams
}

// sameQuality is the resolution a quality label names, UHD and 4K alike.
func sameQuality(quality string) string {
	if quality == "UHD" {
		return "4K"
	}
	return quality
}

// languageTokens are the language and country codes lists write before
// names or in brackets, by the language they say a title is in; MULTI
// says several.
var languageTokens = func() map[string]string {
	tokens := map[string]string{}
	for code, words := range map[string][]string{
		"eng": {"EN", "ENG", "UK", "GB", "US", "USA", "ENGLISH"},
		"fre": {"FR", "FRA", "FRE", "VF", "VFF", "VFQ", "TRUEFRENCH", "FRENCH"},
		"ger": {"DE", "GER", "DEU", "GERMAN"},
		"spa": {"ES", "ESP", "SPA", "LAT", "LATINO", "SPANISH"},
		"ita": {"IT", "ITA", "ITALIAN"},
		"por": {"PT", "POR", "BR", "PORTUGUESE"},
		"dut": {"NL", "NLD", "DUT", "DUTCH"},
		"pol": {"PL", "POL", "POLISH"},
		"tur": {"TR", "TUR", "TURKISH"},
		"ara": {"AR", "ARA", "ARABIC"},
		"rus": {"RU", "RUS", "RUSSIAN"},
		"gre": {"GR", "GRE", "ELL", "GREEK"},
		"rum": {"RO", "ROM", "RUM", "RON"},
		"swe": {"SE", "SWE", "SWEDISH"},
		"nor": {"NO", "NOR"},
		"dan": {"DK", "DAN", "DANISH"},
		"fin": {"FI", "FIN", "FINNISH"},
		"hun": {"HU", "HUN"},
		"cze": {"CZ", "CZE", "CES"},
		"jpn": {"JP", "JPN", "JAPANESE"},
		"kor": {"KR", "KOR", "KOREAN"},
		"chi": {"CN", "CHI", "ZHO"},
		"hin": {"IN", "HIN", "HINDI"},
		"heb": {"IL", "HEB"},
		"ukr": {"UA", "UKR"},
		"mul": {"MULTI"},
	} {
		for _, word := range words {
			tokens[word] = code
		}
	}
	return tokens
}()

// flagLanguages are the languages of the countries flags name, those of
// one main language.
var flagLanguages = map[string]string{
	"FR": "fre", "GB": "eng", "US": "eng", "AU": "eng", "IE": "eng", "ES": "spa", "MX": "spa", "AR": "spa", "CO": "spa", "DE": "ger",
	"AT": "ger", "IT": "ita", "PT": "por", "BR": "por", "NL": "dut", "PL": "pol", "TR": "tur", "RU": "rus", "GR": "gre", "RO": "rum",
	"SE": "swe", "NO": "nor", "DK": "dan", "FI": "fin", "HU": "hun", "CZ": "cze", "JP": "jpn", "KR": "kor", "CN": "chi", "IN": "hin",
	"IL": "heb", "UA": "ukr", "SA": "ara", "AE": "ara", "EG": "ara",
}

var (
	// leadingToken is a code a name starts with: "EN - ", "|FR|",
	// "[DE]", "(IT)", "ES:" or "PT|"; bracketedToken one in brackets or
	// bars anywhere, such as "Name (2020) [MULTI]".
	leadingToken   = regexp.MustCompile(`^\s*(?:\|\|?\s*([A-Za-z]{2,10})\s*\|\|?|\[\s*([A-Za-z]{2,10})\s*\]|\(\s*([A-Za-z]{2,10})\s*\)|([A-Z]{2,10})\s*(?:-|–|—|:|\||/))`)
	bracketedToken = regexp.MustCompile(`[\[(|]\s*([A-Za-z]{2,10})\s*[\])|]`)
)

// entryLanguage is the ISO 639-2 code of the audio language an entry's
// name as the list gives it, else its category, says: by a code it starts
// with, a flag, or a code in brackets; "mul" for MULTI, "" for none.
func entryLanguage(raw, category string) string {
	for _, text := range []string{raw, category} {
		if match := leadingToken.FindStringSubmatch(text); match != nil {
			if code := languageTokens[strings.ToUpper(cmp.Or(match[1], match[2], match[3], match[4]))]; code != "" {
				return code
			}
		}
		if country, _, _ := flagCountry(text); country != "" {
			if code := flagLanguages[country]; code != "" {
				return code
			}
		}
		for _, match := range bracketedToken.FindAllStringSubmatch(text, -1) {
			if code := languageTokens[strings.ToUpper(match[1])]; code != "" {
				return code
			}
		}
	}
	return ""
}

// languageNames are the English names of languages by their ISO 639-2
// code, as the version rules read them.
var languageNames = sync.OnceValue(func() map[string]string {
	names := map[string]string{}
	for _, l := range localization.Languages() {
		name, _, _ := strings.Cut(l.Name, ";")
		// "Modern Greek (1453-)" reads "Greek", as the version rules do.
		name, _, _ = strings.Cut(name, " (")
		names[l.Bibliographic] = strings.TrimPrefix(strings.TrimSpace(name), "Modern ")
	}
	return names
})

// languageLabel names a language in a version's label: by its English
// name, MULTI for several.
func languageLabel(code string) string {
	if code == "mul" {
		return "MULTI"
	}
	return languageNames()[code]
}

var (
	// lowQualityTags are the tags of camera copies and telesyncs, in any
	// case; bareTS a telesync's "TS", in capitals only, as names write
	// "ts" otherwise; nameYear a year in a name.
	lowQualityTags = regexp.MustCompile(`(?i)\b(?:HD-?CAM|HQ-?CAM|CAM-?RIP|CAM|HD-?TS|TS-?RIP|TELESYNC|TELECINE|HD-?TC)\b`)
	bareTS         = regexp.MustCompile(`\bTS\b`)
	nameYear       = regexp.MustCompile(`\b(?:18|19|20)\d{2}\b`)
)

// lowQuality reports whether an entry's name as the list gives it says it
// is a camera copy or a telesync: by a tag in brackets, after a year, or
// in capitals before a separator, starting the name or its title, name
// ("HDCAM - ", which the title keeps), so that a movie named Cam is none.
func lowQuality(raw, name string) bool {
	title := -1
	if name != "" {
		title = strings.Index(raw, name)
	}
	for _, pattern := range []*regexp.Regexp{lowQualityTags, bareTS} {
		for _, at := range pattern.FindAllStringIndex(raw, -1) {
			before, after := strings.TrimRight(raw[:at[0]], " "), strings.TrimLeft(raw[at[1]:], " ")
			tag := raw[at[0]:at[1]]
			leading := (before == "" || at[0] == title) && tag == strings.ToUpper(tag) && strings.ContainsAny(after[:min(len(after), 1)], "-|:")
			if strings.HasSuffix(before, "[") || strings.HasSuffix(before, "(") || strings.HasPrefix(after, "]") || strings.HasPrefix(after, ")") ||
				nameYear.MatchString(before) || leading {
				return true
			}
		}
	}
	return false
}

// airedApart is how many days apart the library's and the provider's air
// dates of an episode may be: the same day, in another time zone or
// country, a day or two later. A provider numbering a two-part episode
// as one is a week apart for a weekly series.
const airedApart = 3

// sameEpisode reports whether e, the provider's episode of w's numbers, is
// w's episode as far as their air dates tell: when both give one, they
// are at most airedApart days apart. A provider whose numbers are
// shifted, as by a two-part episode listed as one, gives another
// episode's file under them. Titles are not compared: a provider names
// episodes in its own language, or tags them, as often as not.
func sameEpisode(w Wanted, e episodeDetails) bool {
	ours, err1 := time.Parse(time.DateOnly, w.Aired[:min(len(w.Aired), 10)])
	theirs, err2 := time.Parse(time.DateOnly, e.Released[:min(len(e.Released), 10)])
	return err1 != nil || err2 != nil || max(ours.Sub(theirs), theirs.Sub(ours)) <= airedApart*24*time.Hour
}

// confirming holds the details of entries asked in the background for the
// copies of titles (see above): those waiting, by provider host, which
// one worker each asks; how many wait over all hosts; the hosts whose
// worker runs; and when each entry was last queued.
type confirming struct {
	mu      sync.Mutex
	waiting map[string][]confirmation
	count   int
	running map[string]bool
	queued  map[descriptionKey]time.Time
}

// confirmation is an entry whose details are to be asked.
type confirmation struct {
	source accounts.ID
	title  storedTitle
}

// confirm queues the details of titles of a source to be asked in the
// background, but those asked lately or waiting, while fewer than
// confirmationsQueued wait over all hosts, and starts the worker of each
// host that has some and none running.
func (s *Service) confirm(ctx context.Context, source accounts.ID, titles []storedTitle) {
	c := &s.confirming
	c.mu.Lock()
	defer c.mu.Unlock()
	now := s.now()
	if c.queued == nil {
		c.queued, c.waiting, c.running = map[descriptionKey]time.Time{}, map[string][]confirmation{}, map[string]bool{}
	}
	if len(c.queued) > 10*confirmationsQueued {
		for key, at := range c.queued {
			if now.Sub(at) >= confirmationRetry {
				delete(c.queued, key)
			}
		}
	}
	for _, t := range titles {
		key := descriptionKey{source, t.Type, t.Key}
		if at, ok := c.queued[key]; ok && now.Sub(at) < confirmationRetry || c.count >= confirmationsQueued {
			continue
		}
		c.queued[key] = now
		host := hostOf(t.manifestAddress)
		c.waiting[host] = append(c.waiting[host], confirmation{source, t})
		c.count++
		if !c.running[host] {
			c.running[host] = true
			go s.confirmQueued(context.WithoutCancel(ctx), host)
		}
	}
}

// confirmQueued asks the details of the entries queued for a provider
// host, one at a time, as opening each would (see details), until none
// waits: a slow host holds only its own.
func (s *Service) confirmQueued(ctx context.Context, host string) {
	c := &s.confirming
	for {
		c.mu.Lock()
		if len(c.waiting[host]) == 0 {
			delete(c.waiting, host)
			delete(c.running, host)
			c.mu.Unlock()
			return
		}
		next := c.waiting[host][0]
		c.waiting[host] = c.waiting[host][1:]
		c.count--
		c.mu.Unlock()
		asked, cancel := context.WithTimeout(ctx, confirmationTimeout)
		// A failure is logged where details asks.
		_, _ = s.details(asked, next.source, next.title, true)
		cancel()
	}
}
