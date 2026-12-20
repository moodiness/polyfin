package anime

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Source names a database that identifies anime entries or titles.
type Source string

// The sources the mapping knows. Stremio identifiers name anime by the
// first three: kitsu:<id>, mal:<id> and anidb:<id>.
const (
	Kitsu       Source = "kitsu"
	MyAnimeList Source = "mal"
	AniDB       Source = "anidb"
	AniList     Source = "anilist"
	TVDB        Source = "tvdb"
	IMDb        Source = "imdb"
	// TMDB numbers its shows and its movies apart: the same number may be
	// a show and a movie.
	TMDBShow  Source = "tmdb_tv"
	TMDBMovie Source = "tmdb_movie"
)

// IDs are the identifiers of one AniDB entry, as the identifier list
// gives them; zero or empty where it gives none.
type IDs struct {
	AniDB, Kitsu, MyAnimeList, AniList int
	// TVDB is the series the entry is part of on TVDB, TMDBShow the show
	// on TMDB.
	TVDB, TMDBShow int
	// TMDBMovies are the movies on TMDB the entry is, IMDb its titles on
	// IMDb: a movie's, or the series the entry is part of.
	TMDBMovies []int
	IMDb       []string
	// Movie is set for an entry AniDB counts as a movie.
	Movie bool
}

// idList is the identifier list, with an index by each identifier.
type idList struct {
	entries []IDs
	// first holds, for the anime sources, the entry of each identifier;
	// many holds, for TVDB and TMDB's, every entry of each identifier.
	first map[Source]map[int]int32
	many  map[Source]map[int][]int32
	imdb  map[string][]int32
}

// lookup lists the entries source identifies by id.
func (l *idList) lookup(source Source, id string) []IDs {
	if l == nil {
		return nil
	}
	var found []int32
	switch source {
	case IMDb:
		found = l.imdb[strings.TrimSpace(id)]
	case TVDB, TMDBShow, TMDBMovie:
		n, err := strconv.Atoi(strings.TrimSpace(id))
		if err != nil {
			return nil
		}
		found = l.many[source][n]
	default:
		n, err := strconv.Atoi(strings.TrimSpace(id))
		if err != nil {
			return nil
		}
		if i, ok := l.first[source][n]; ok {
			found = []int32{i}
		}
	}
	result := make([]IDs, 0, len(found))
	for _, i := range found {
		result = append(result, l.entries[i])
	}
	return result
}

// flexInt decodes an identifier given as a number, a numeric string or
// null; anything else reads as zero.
type flexInt int

func (n *flexInt) UnmarshalJSON(data []byte) error {
	value, err := strconv.Atoi(strings.Trim(string(bytes.TrimSpace(data)), `"`))
	if err != nil || value < 0 {
		value = 0
	}
	*n = flexInt(value)
	return nil
}

// imdbIDs decodes IMDb identifiers given as an array, or as one string
// that may list several separated by commas, as older lists did.
type imdbIDs []string

func (ids *imdbIDs) UnmarshalJSON(data []byte) error {
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		var one string
		if json.Unmarshal(data, &one) != nil {
			*ids = nil
			return nil
		}
		list = strings.Split(one, ",")
	}
	*ids = nil
	for _, id := range list {
		if id = strings.TrimSpace(id); strings.HasPrefix(id, "tt") && !slices.Contains(*ids, id) {
			*ids = append(*ids, id)
		}
	}
	return nil
}

// tmdbIDs decodes the TMDB identifiers of an entry: {"tv": n, "movie":
// [n…]}, or a lone number as older lists gave, whose kind the entry's
// type tells.
type tmdbIDs struct {
	TV     int
	Movies []int
	lone   int
}

func (t *tmdbIDs) UnmarshalJSON(data []byte) error {
	*t = tmdbIDs{}
	var lone flexInt
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] != '{' {
		_ = lone.UnmarshalJSON(trimmed)
		t.lone = int(lone)
		return nil
	}
	var both struct {
		TV    flexInt         `json:"tv"`
		Movie json.RawMessage `json:"movie"`
	}
	if json.Unmarshal(data, &both) != nil {
		return nil
	}
	t.TV = int(both.TV)
	var movies []flexInt
	if json.Unmarshal(both.Movie, &movies) != nil {
		var one flexInt
		_ = json.Unmarshal(both.Movie, &one)
		movies = []flexInt{one}
	}
	for _, id := range movies {
		if id > 0 {
			t.Movies = append(t.Movies, int(id))
		}
	}
	return nil
}

// idEntry is an entry of the identifier list as it reads.
type idEntry struct {
	Type    string  `json:"type"`
	AniDB   flexInt `json:"anidb_id"`
	Kitsu   flexInt `json:"kitsu_id"`
	MAL     flexInt `json:"mal_id"`
	AniList flexInt `json:"anilist_id"`
	TVDB    flexInt `json:"tvdb_id"`
	// TheTVDB is how older lists named tvdb_id.
	TheTVDB flexInt `json:"thetvdb_id"`
	IMDb    imdbIDs `json:"imdb_id"`
	TMDB    tmdbIDs `json:"themoviedb_id"`
}

// errNoEntries reports a list read whole that holds no entry: an answer
// that is not the list.
var errNoEntries = errors.New("the list holds no entry")

// readIDs reads the identifier list, a JSON array of entries, one entry at
// a time.
func readIDs(r io.Reader) (*idList, error) {
	decoder := json.NewDecoder(r)
	if token, err := decoder.Token(); err != nil || token != json.Delim('[') {
		return nil, errors.New("the identifier list is not a JSON array")
	}
	l := &idList{
		first: map[Source]map[int]int32{AniDB: {}, Kitsu: {}, MyAnimeList: {}, AniList: {}},
		many:  map[Source]map[int][]int32{TVDB: {}, TMDBShow: {}, TMDBMovie: {}},
		imdb:  map[string][]int32{},
	}
	for decoder.More() {
		var e idEntry
		if err := decoder.Decode(&e); err != nil {
			return nil, err
		}
		ids := IDs{AniDB: int(e.AniDB), Kitsu: int(e.Kitsu), MyAnimeList: int(e.MAL), AniList: int(e.AniList),
			TVDB: int(cmpOr(e.TVDB, e.TheTVDB)), TMDBShow: e.TMDB.TV, TMDBMovies: e.TMDB.Movies, IMDb: e.IMDb,
			Movie: strings.EqualFold(e.Type, "movie")}
		if e.TMDB.lone > 0 {
			if ids.Movie {
				ids.TMDBMovies = []int{e.TMDB.lone}
			} else {
				ids.TMDBShow = e.TMDB.lone
			}
		}
		if ids.AniDB == 0 && ids.Kitsu == 0 && ids.MyAnimeList == 0 && ids.AniList == 0 {
			continue
		}
		i := int32(len(l.entries))
		for _, source := range [...]struct {
			source Source
			id     int
		}{{AniDB, ids.AniDB}, {Kitsu, ids.Kitsu}, {MyAnimeList, ids.MyAnimeList}, {AniList, ids.AniList}} {
			if _, taken := l.first[source.source][source.id]; source.id > 0 && !taken {
				l.first[source.source][source.id] = i
			}
		}
		if ids.TVDB > 0 {
			l.many[TVDB][ids.TVDB] = append(l.many[TVDB][ids.TVDB], i)
		}
		if ids.TMDBShow > 0 {
			l.many[TMDBShow][ids.TMDBShow] = append(l.many[TMDBShow][ids.TMDBShow], i)
		}
		// A repeated number is still one movie. The index is built in
		// entry order, so only its last element can be this entry.
		movies := ids.TMDBMovies[:0]
		for _, id := range ids.TMDBMovies {
			previous := l.many[TMDBMovie][id]
			if len(previous) == 0 || previous[len(previous)-1] != i {
				l.many[TMDBMovie][id] = append(previous, i)
				movies = append(movies, id)
			}
		}
		ids.TMDBMovies = movies
		l.entries = append(l.entries, ids)
		for _, id := range ids.IMDb {
			l.imdb[id] = append(l.imdb[id], i)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the identifier list")
	}
	if len(l.entries) == 0 {
		return nil, errNoEntries
	}
	l.entries = slices.Clip(l.entries)
	return l, nil
}

func cmpOr[T comparable](a, b T) T {
	var zero T
	if a != zero {
		return a
	}
	return b
}

// Place is where an AniDB episode is on TVDB: episode Number of season
// Season of series TVDB, or, when Absolute, the episode numbered Number
// in TVDB's absolute numbering of the series, which counts its regular
// episodes from its first, across its seasons.
type Place struct {
	TVDB           int
	Season, Number int
	Absolute       bool
}

// episodeList is the episode list: how the episodes of each AniDB entry
// are numbered on TVDB.
type episodeList struct {
	entries map[int32]*seriesMap
	// byTVDB lists the AniDB entries of each TVDB series, in order.
	byTVDB map[int32][]int32
}

// seriesMap is how the episodes of an AniDB entry are numbered on TVDB:
// in season, absolute when it is absoluteSeason, after adding offset,
// unless a mapping says otherwise.
type seriesMap struct {
	tvdb     int32
	season   int16
	offset   int32
	mappings []mapping
	// Only explicit pairs are indexed. Ranges stay compact even when
	// the list gives them very large endpoints.
	named   map[episodeKey]episodeKey
	reverse map[episodeKey]int32
}

// absoluteSeason marks an entry numbered as TVDB's absolute numbering.
const absoluteSeason = -1

// mapping maps a range of AniDB episodes to a TVDB season.
type mapping struct {
	anidbSeason, tvdbSeason int16
	start, end, offset      int32
}

type episodeKey struct {
	season int16
	number int32
}

// mapped reports an explicit mapping, including an exclusion (number
// zero). It is also used to check whether a reverse lookup may fall back
// to a range or default numbering.
func (m *seriesMap) mapped(season int16, number int32) (episodeKey, bool) {
	if to, ok := m.named[episodeKey{season, number}]; ok {
		return to, true
	}
	for _, mp := range m.mappings {
		if mp.anidbSeason == season && mp.start <= number && number <= mp.end {
			return episodeKey{mp.tvdbSeason, number + mp.offset}, true
		}
	}
	return episodeKey{}, false
}

// place finds where the episode number of anidb is on TVDB: the regular
// episodes, or the specials when special.
func (l *episodeList) place(anidb int, special bool, number int) (Place, bool) {
	if l == nil || number <= 0 || number > maxID || anidb <= 0 || anidb > maxID {
		return Place{}, false
	}
	m := l.entries[int32(anidb)]
	if m == nil {
		return Place{}, false
	}
	season := int16(1)
	if special {
		season = 0
	}
	if to, ok := m.mapped(season, int32(number)); ok {
		if to.number <= 0 {
			return Place{}, false
		}
		return Place{TVDB: int(m.tvdb), Season: int(to.season), Number: int(to.number)}, true
	}
	// Specials are where the mapping-list puts them, nowhere else.
	if special {
		return Place{}, false
	}
	tvdb := number + int(m.offset)
	if tvdb <= 0 || tvdb > maxID {
		return Place{}, false
	}
	if m.season == absoluteSeason {
		return Place{TVDB: int(m.tvdb), Number: tvdb, Absolute: true}, true
	}
	return Place{TVDB: int(m.tvdb), Season: int(m.season), Number: tvdb}, true
}

// entry finds the AniDB entry, and the number of its regular episode,
// that is episode number of season of the TVDB series tvdb, or, when
// absolute is set, the episode of that absolute number: an episode the
// mapping-list names one by one first, then its ranges, then the entries'
// default season and offset, then those numbered as TVDB's absolute
// numbering. Of several entries whose default season holds the episode,
// the one starting nearest before it wins, as a season split in parts
// over entries is mapped.
func (l *episodeList) entry(tvdb, season, number, absolute int) (anidb, episode int, ok bool) {
	if l == nil || tvdb <= 0 || tvdb > maxID || season < 0 || number <= 0 || number > maxID {
		return 0, 0, false
	}
	ids := l.byTVDB[int32(tvdb)]
	if season < 1<<15 {
		wanted := episodeKey{int16(season), int32(number)}
		for _, id := range ids {
			if n := l.entries[id].reverse[wanted]; n > 0 {
				return int(id), int(n), true
			}
		}
		for _, id := range ids {
			m := l.entries[id]
			for _, mp := range m.mappings {
				if mp.anidbSeason != 1 || mp.tvdbSeason != wanted.season {
					continue
				}
				n := wanted.number - mp.offset
				if mp.start <= n && n <= mp.end {
					if to, _ := m.mapped(1, n); to == wanted {
						return int(id), int(n), true
					}
				}
			}
		}
	}
	// TVDB's specials are found only where the mapping-list names them:
	// the entries whose episodes default to them hold a few each.
	nearest := func(wanted int16, n int) (int, int, bool) {
		var best *seriesMap
		bestID := int32(0)
		for _, id := range ids {
			m := l.entries[id]
			if m.season == wanted && n-int(m.offset) >= 1 && (best == nil || m.offset > best.offset) {
				best, bestID = m, id
			}
		}
		if best == nil {
			return 0, 0, false
		}
		candidate := n - int(best.offset)
		if candidate > maxID {
			return 0, 0, false
		}
		if _, overridden := best.mapped(1, int32(candidate)); overridden {
			return 0, 0, false
		}
		return int(bestID), candidate, true
	}
	if season > 0 && season < 1<<15 {
		if id, n, found := nearest(int16(season), number); found {
			return id, n, true
		}
	}
	if season > 0 && absolute > 0 && absolute <= maxID {
		return nearest(absoluteSeason, absolute)
	}
	return 0, 0, false
}

// maxID bounds the identifiers and numbers kept, which fit in 32 bits.
const maxID = 1<<31 - 1

// episodeEntry is an anime element of the episode list as it reads.
type episodeEntry struct {
	AniDB         string `xml:"anidbid,attr"`
	TVDB          string `xml:"tvdbid,attr"`
	DefaultSeason string `xml:"defaulttvdbseason,attr"`
	Offset        string `xml:"episodeoffset,attr"`
	Mappings      []struct {
		AniDBSeason string `xml:"anidbseason,attr"`
		TVDBSeason  string `xml:"tvdbseason,attr"`
		Start       string `xml:"start,attr"`
		End         string `xml:"end,attr"`
		Offset      string `xml:"offset,attr"`
		Pairs       string `xml:",chardata"`
	} `xml:"mapping-list>mapping"`
}

// number reads a number of the list, ok false when text is not one.
func number(text string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	return n, err == nil && n >= -maxID && n <= maxID
}

// readEpisodes reads the episode list, an XML document of anime elements,
// one element at a time. Entries that are not part of a TVDB series (a
// movie, or one TVDB does not list) are left out.
func readEpisodes(r io.Reader) (*episodeList, error) {
	decoder := xml.NewDecoder(r)
	l := &episodeList{entries: map[int32]*seriesMap{}}
	sawList := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "anime-list":
			sawList = true
			continue
		case "anime":
		default:
			continue
		}
		var e episodeEntry
		if err := decoder.DecodeElement(&e, &start); err != nil {
			return nil, err
		}
		anidb, ok := number(e.AniDB)
		tvdb, isSeries := number(e.TVDB)
		if !ok || anidb <= 0 || !isSeries || tvdb <= 0 {
			continue
		}
		m := &seriesMap{tvdb: int32(tvdb)}
		switch season, ok := number(e.DefaultSeason); {
		case strings.TrimSpace(e.DefaultSeason) == "a":
			m.season = absoluteSeason
		case ok && season >= 0 && season < 1<<15:
			m.season = int16(season)
		default:
			m.season = 1
		}
		if offset, ok := number(e.Offset); ok {
			m.offset = int32(offset)
		}
		for _, raw := range e.Mappings {
			anidbSeason, ok1 := number(raw.AniDBSeason)
			tvdbSeason, ok2 := number(raw.TVDBSeason)
			// Mappings to TMDB seasons only are not TVDB's.
			if !ok1 || !ok2 || anidbSeason < 0 || anidbSeason > 1 || tvdbSeason < 0 || tvdbSeason >= 1<<15 {
				continue
			}
			mp := mapping{anidbSeason: int16(anidbSeason), tvdbSeason: int16(tvdbSeason)}
			start, okStart := number(raw.Start)
			end, okEnd := number(raw.End)
			if okStart && okEnd && start > 0 && end >= start {
				offset, _ := number(raw.Offset)
				mp.start, mp.end, mp.offset = int32(start), int32(end), int32(offset)
				m.mappings = append(m.mappings, mp)
			}
			m.addPairs(mp.anidbSeason, mp.tvdbSeason, raw.Pairs)
		}
		l.entries[int32(anidb)] = m
	}
	l.byTVDB = map[int32][]int32{}
	for anidb, m := range l.entries {
		l.byTVDB[m.tvdb] = append(l.byTVDB[m.tvdb], anidb)
	}
	for _, ids := range l.byTVDB {
		slices.Sort(ids)
	}
	if !sawList || len(l.entries) == 0 {
		return nil, errNoEntries
	}
	return l, nil
}

// addPairs reads the episodes a mapping names one by one: ";1-5;2-6;", the
// AniDB episode then the TVDB one, 0 for none. Of an AniDB episode that
// spans several TVDB episodes ("1-1+2"), the first counts.
func (m *seriesMap) addPairs(fromSeason, toSeason int16, text string) {
	for item := range strings.SplitSeq(text, ";") {
		anidbText, tvdbText, ok := strings.Cut(strings.TrimSpace(item), "-")
		if !ok {
			continue
		}
		tvdbText, _, _ = strings.Cut(tvdbText, "+")
		anidb, ok1 := number(anidbText)
		tvdb, ok2 := number(tvdbText)
		if !ok1 || !ok2 || anidb <= 0 || tvdb < 0 {
			continue
		}
		from := episodeKey{fromSeason, int32(anidb)}
		to := episodeKey{toSeason, int32(tvdb)}
		// In both directions the first pair wins. Only regular AniDB
		// episodes with a TVDB number are discoverable in reverse.
		if _, taken := m.named[from]; taken {
			continue
		}
		if m.named == nil {
			m.named = make(map[episodeKey]episodeKey)
		}
		m.named[from] = to
		if fromSeason == 1 && tvdb > 0 && m.reverse[to] == 0 {
			if m.reverse == nil {
				m.reverse = make(map[episodeKey]int32)
			}
			m.reverse[to] = from.number
		}
	}
}
