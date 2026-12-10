// Package mediasegments finds where the intro, recap, credits and preview of
// a movie or an episode are, for the skip buttons of Jellyfin apps. It asks
// community databases, TheIntroDB, IntroDB, PublicMetaDB and SkipDB, by the
// title's IMDb or TMDB identifier, and AniSkip and Anime Skip, by the
// MyAnimeList or AniList entry the anime mapping gives an anime (see
// package anime), and keeps their answers in the database.
package mediasegments

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/pace"
)

// The databases, by the names POLYFIN_SEGMENTS gives them.
const (
	AniSkip      = "aniskip"
	AnimeSkip    = "animeskip"
	TheIntroDB   = "theintrodb"
	IntroDB      = "introdb"
	PublicMetaDB = "publicmetadb"
	SkipDB       = "skipdb"
)

// publicURLs are the base URLs of the databases' APIs.
var publicURLs = map[string]string{
	AniSkip:      "https://api.aniskip.com",
	AnimeSkip:    "https://api.anime-skip.com",
	TheIntroDB:   "https://api.theintrodb.org/v3",
	IntroDB:      "https://api.introdb.app",
	PublicMetaDB: "https://publicmetadb.com",
	SkipDB:       "https://api.skipdb.tv",
}

const (
	// foundFor keeps segments found: they rarely move once a few people
	// agreed on them.
	foundFor = 30 * 24 * time.Hour
	// nothingFor asks again a day after a database knew nothing, as
	// people keep adding titles.
	nothingFor = 24 * time.Hour
	// failedFor asks again an hour after a failure or a refusal, such as
	// a rate limit, without hammering a database that is down.
	failedFor = time.Hour
	// askTimeout bounds each database's answer: apps ask for segments
	// when playback starts, and do not wait long.
	askTimeout = 5 * time.Second
	// maxAnswer bounds the bytes read from a database.
	maxAnswer = 1 << 20
	// maxRateLimit bounds how long a database's Retry-After keeps it
	// unasked.
	maxRateLimit = 24 * time.Hour
	// skipRecords is how many PublicMetaDB records of a title are read,
	// the most a page holds.
	skipRecords = 200
	// maxAnimeSkipAnswer bounds the bytes read of an Anime Skip answer,
	// which lists every episode of a show: one of over a thousand
	// episodes takes about 400 kB.
	maxAnimeSkipAnswer = 8 << 20
	// animeSkipShowsFor keeps the episodes Anime Skip gave of a show,
	// for the next episodes played, and animeSkipShowsKept is how many
	// shows are kept at most.
	animeSkipShowsFor  = time.Hour
	animeSkipShowsKept = 16
	// animeSkipShowsAsked is how many of Anime Skip's shows of an AniList
	// entry are read at most: it may list the same entry more than once.
	animeSkipShowsAsked = 3
	// releaseTolerance bounds how far the length of a release that AniSkip
	// or Anime Skip timed segments on may be from the version's: by its
	// length divided by releaseTolerance, a tenth.
	releaseTolerance = 10
)

// Type is a kind of segment, named as Jellyfin names them.
type Type string

// The kinds of segment the databases know.
const (
	Intro   Type = "Intro"
	Recap   Type = "Recap"
	Outro   Type = "Outro"
	Preview Type = "Preview"
)

// Commercial is a commercial break, which the databases do not know: those
// of Live TV recordings are found in their files (see package
// commercials).
const Commercial Type = "Commercial"

// Segment is a part of a title that apps offer to skip, and where it
// comes from.
type Segment struct {
	Type       Type
	Start, End time.Duration
	Origin     Origin
}

// Finder is how a segment was found.
type Finder string

// The ways Polyfin finds segments.
const (
	// InDatabase is a segment a database gave (see Service.Segments).
	InDatabase Finder = "database"
	// InChapters is one a version's chapters name.
	InChapters Finder = "chapters"
	// InAudio is one found in the audio of a season's episodes (see
	// package audiosegments).
	InAudio Finder = "audio"
)

// Origin tells where a segment comes from: how it was found, empty when
// unknown, and for a database's, which one and its own rating of the
// segment.
type Origin struct {
	Found Finder
	// Database names the database of a segment found InDatabase, by the
	// name POLYFIN_SEGMENTS gives it.
	Database string
	// Confidence is the database's rating of the segment, from 0 to 1;
	// nil when it gives none.
	Confidence *float64
}

// Title identifies a movie or an episode to the databases.
type Title struct {
	// Item is the title's identifier in Polyfin, under which the answers
	// are kept.
	Item accounts.ID
	// IMDb ("tt…") and TMDB identify the movie, or the series of an
	// episode; either may be empty.
	IMDb, TMDB string
	// Season and Episode number an episode within its series; both are
	// zero for a movie.
	Season, Episode int
	// TMDBSeason and TMDBEpisode number the episode as TMDB does, which
	// PublicMetaDB is asked with (see SetTMDBNumbers): TMDBEpisode is 0
	// when TMDB numbers it Season and Episode too, -1 when no episode of
	// TMDB is surely it, and otherwise TMDB's number, in TMDBSeason.
	TMDBSeason, TMDBEpisode int
	// Runtime is the title's length when known: it picks the release the
	// segments were timed on, and ends the segments that last until the
	// end.
	Runtime time.Duration
	// Length is the length of the version the segments are for once it is
	// analyzed, 0 before: AniSkip's and Anime Skip's releases are picked
	// by it, else by Runtime (see fitRelease).
	Length time.Duration
	// MyAnimeList and AniList identify the anime entry the movie or the
	// episode is part of, as the anime mapping gives it (see package
	// anime), 0 when unknown; AnimeEpisode is the episode's number in the
	// entry, 1 for a movie. AniSkip knows anime by the first, Anime Skip
	// by the second. AnimeSeason and AnimeSeasonEpisode are the episode's
	// season and number on TVDB as the mapping places it, 0 when unknown:
	// they tell the seasons of one Anime Skip show apart (see
	// animeSkipRows).
	MyAnimeList, AniList, AnimeEpisode, AnimeSeason, AnimeSeasonEpisode int
}

func (t Title) movie() bool { return t.Season == 0 && t.Episode == 0 }

// SetTMDBNumbers sets how TMDB numbers the episode t is, from the season
// and number TMDB gives it and whether TMDB surely has it, as
// library.EpisodeNumbering.ToTMDB tells them.
func (t *Title) SetTMDBNumbers(season, episode int, ok bool) {
	switch {
	case t.movie():
		return
	case !ok:
		t.TMDBSeason, t.TMDBEpisode = 0, -1
	case season != t.Season || episode != t.Episode:
		t.TMDBSeason, t.TMDBEpisode = season, episode
	default:
		t.TMDBSeason, t.TMDBEpisode = 0, 0
	}
}

// tmdbPlace is the season and number PublicMetaDB is asked an episode
// with, TMDB's, and false when no episode of TMDB is surely it.
func (t Title) tmdbPlace() (season, episode int, ok bool) {
	switch {
	case t.TMDBEpisode < 0:
		return 0, 0, false
	case t.TMDBEpisode > 0:
		return t.TMDBSeason, t.TMDBEpisode, true
	}
	return t.Season, t.Episode, true
}

// askedAs names what database is asked about t, as its answer is kept with
// (see answer.Asked): for PublicMetaDB, the episode by TMDB's numbers,
// empty for a movie; for AniSkip and Anime Skip, the anime entry and its
// episode ("mal:5:3", "anilist:7:3"), with its TVDB season for Anime Skip
// when known ("anilist:7:3:s2"), empty when unknown; empty for the others.
func (t Title) askedAs(database string) string {
	switch {
	case database == PublicMetaDB && !t.movie():
		season, episode, _ := t.tmdbPlace()
		return placeName(season, episode)
	case database == AniSkip && t.MyAnimeList > 0 && t.AnimeEpisode > 0:
		return "mal:" + strconv.Itoa(t.MyAnimeList) + ":" + strconv.Itoa(t.AnimeEpisode)
	case database == AnimeSkip && t.AniList > 0 && t.AnimeEpisode > 0:
		asked := "anilist:" + strconv.Itoa(t.AniList) + ":" + strconv.Itoa(t.AnimeEpisode)
		if t.AnimeSeason > 0 {
			asked += ":s" + strconv.Itoa(t.AnimeSeason) + "e" + strconv.Itoa(t.AnimeSeasonEpisode)
		}
		return asked
	}
	return ""
}

// knownTo reports whether database may be asked about t: AniSkip by its
// MyAnimeList entry, Anime Skip by its AniList one, the others by an IMDb
// or TMDB identifier, an episode with its season and number, and
// PublicMetaDB only when an episode of TMDB is surely t.
func (t Title) knownTo(database string) bool {
	switch database {
	case AniSkip, AnimeSkip:
		return t.askedAs(database) != ""
	}
	if t.IMDb == "" && t.TMDB == "" || !t.movie() && (t.Season < 1 || t.Episode < 1) {
		return false
	}
	_, _, placed := t.tmdbPlace()
	return database != PublicMetaDB || placed
}

// placeName names an episode's season and number: "2x3".
func placeName(season, episode int) string {
	return strconv.Itoa(season) + "x" + strconv.Itoa(episode)
}

// Source is a database and the base URL of its API.
type Source struct {
	Name, URL string
}

// Sources returns the databases named, at their public addresses, in the
// order given. Unknown names are left out.
func Sources(names []string) []Source {
	sources := make([]Source, 0, len(names))
	for _, name := range names {
		if base, ok := publicURLs[name]; ok {
			sources = append(sources, Source{Name: name, URL: base})
		}
	}
	return sources
}

// ErrKeyRefused reports an API key a database refused.
var ErrKeyRefused = errors.New("API key refused")

// Service finds the segments of titles.
type Service struct {
	db *pgxpool.Pool
	// sources are the databases the service knows, at their addresses;
	// the settings choose which are asked, and in what order.
	sources []Source
	// settings hold the keys, the order of preference and the databases
	// turned off, read at each request so that a change applies at once.
	settings  func() accounts.Settings
	client    *http.Client
	userAgent string
	logger    *slog.Logger
	flight    singleflight.Group
	now       func() time.Time

	mu sync.Mutex
	// refused holds, by database, the last key it refused: PublicMetaDB
	// and Anime Skip are not asked with it again, and TheIntroDB is asked
	// without it.
	refused map[string]string
	// limited holds, by database, when one that answered 429 with a
	// Retry-After may be asked again.
	limited map[string]time.Time
	// publicMetaDBPace spaces the requests to PublicMetaDB, nil none (see
	// UsePublicMetaDBPace).
	publicMetaDBPace *pace.Pace
	// animeSkipShows keeps, by AniList identifier, the episodes Anime Skip
	// gave lately of the shows of an anime entry: it answers a whole show
	// at once, and the next episodes played are read from here.
	animeSkipShows map[int]animeSkipShow
}

// New returns a service asking those of sources the settings turn on, in
// the order of preference they save, and keeping their answers in db.
// PublicMetaDB is asked only while settings hold a key for it, and Anime
// Skip only while they hold a client ID. Its transport is its own, a clone
// of the default one: whoever closes the idle connections of
// http.DefaultTransport cannot break its requests (#958).
func New(db *pgxpool.Pool, sources []Source, version string, logger *slog.Logger, settings func() accounts.Settings) *Service {
	return &Service{db: db, sources: sources, settings: settings, client: &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()},
		userAgent: "Polyfin/" + version, logger: logger, now: time.Now, refused: map[string]string{}, limited: map[string]time.Time{},
		animeSkipShows: map[int]animeSkipShow{}}
}

// UsePublicMetaDBPace has each request to PublicMetaDB wait for its turn
// on p, which the other parts of the server asking PublicMetaDB share:
// its limit counts every request of the server's address. A rate limit it
// answers holds p too. Call it before the service is used.
func (s *Service) UsePublicMetaDBPace(p *pace.Pace) {
	s.publicMetaDBPace = p
}

// getPublicMetaDB asks PublicMetaDB as get does, once its pace, if any,
// gives the request its turn: an error if ctx ends first, or its deadline
// comes before the turn. A rate limit it answers holds the pace until its
// Retry-After.
func (s *Service) getPublicMetaDB(ctx context.Context, target, key string, body any) (found bool, err error) {
	p := s.publicMetaDBPace
	if p == nil {
		return s.get(ctx, target, key, body)
	}
	if err := p.Wait(ctx); err != nil {
		return false, err
	}
	found, err = s.get(ctx, target, key, body)
	var limited *rateLimited
	if errors.As(err, &limited) {
		p.Hold(limited.until.Sub(s.now()))
	}
	return found, err
}

// Asks reports whether the settings turn a segment database on; a nil
// service asks none.
func (s *Service) Asks() bool {
	return s != nil && len(s.on(s.settings())) > 0
}

// AsksPublicMetaDB reports whether the settings have PublicMetaDB asked,
// which knows episodes by TMDB's numbers (see Title.SetTMDBNumbers); a
// nil service asks it not.
func (s *Service) AsksPublicMetaDB() bool {
	return s != nil && slices.ContainsFunc(s.used(s.settings()), func(source Source) bool { return source.Name == PublicMetaDB })
}

// AsksAnime reports whether the settings have AniSkip or Anime Skip asked,
// which know anime by the entries the anime mapping gives (see
// Title.MyAnimeList); a nil service asks neither.
func (s *Service) AsksAnime() bool {
	return s != nil && slices.ContainsFunc(s.used(s.settings()), func(source Source) bool {
		return source.Name == AniSkip || source.Name == AnimeSkip
	})
}

// on are the sources settings turn on, in the order of preference they
// save; an empty order keeps that of the sources known.
func (s *Service) on(settings accounts.Settings) []Source {
	sources := slices.DeleteFunc(slices.Clone(s.sources), func(source Source) bool {
		return slices.Contains(settings.SegmentSourcesOff, source.Name)
	})
	slices.SortStableFunc(sources, func(a, b Source) int {
		return cmp.Compare(rank(settings.SegmentOrder, a.Name), rank(settings.SegmentOrder, b.Name))
	})
	return sources
}

// mark is a segment as a database gave it.
type mark struct {
	Type    Type  `json:"type"`
	StartMS int64 `json:"start_ms"`
	// EndMS is nil for a segment that lasts until the end of the title.
	EndMS *int64 `json:"end_ms,omitempty"`
	// Confidence is the database's rating of the segment, from 0 to 1,
	// when it gives one. Answers kept before it was read have none.
	Confidence *float64 `json:"confidence,omitempty"`
	// ReleaseMS is the length of the release the segment was timed on,
	// for AniSkip and Anime Skip, which give segments of several releases
	// (see fitRelease); 0 for the other databases.
	ReleaseMS int64 `json:"release_ms,omitempty"`
	// Mixed is set for AniSkip's mixed intros and credits, which run over
	// the episode's own scenes: a plain one is preferred.
	Mixed bool `json:"mixed,omitempty"`
}

// answer is what a database said about a title, and when to ask again.
type answer struct {
	Marks   []mark    `json:"marks"`
	Expires time.Time `json:"expires"`
	// Asked names what the database was asked about (see Title.askedAs):
	// for PublicMetaDB the episode, by TMDB's numbers ("2x3"), and for
	// AniSkip and Anime Skip the anime entry and its episode. PublicMetaDB
	// answers kept before it was written have none: they were asked with
	// the episode's own numbers.
	Asked string `json:"asked,omitempty"`
}

var (
	imdbPattern = regexp.MustCompile(`^tt[0-9]{7,8}$`)
	tmdbPattern = regexp.MustCompile(`^[1-9][0-9]{0,7}$`)
)

// Segments returns the segments of a title, sorted by start, from what the
// databases answered: for each type, those of the first database in order
// of preference that has any. A database that fails only leaves its
// segments out. Only the databases that know the title the way it is
// identified are asked (see Title.knownTo): AniSkip and Anime Skip only
// about the anime the mapping knows, the others never about a title
// known by its anime entry alone.
func (s *Service) Segments(ctx context.Context, title Title) []Segment {
	if !imdbPattern.MatchString(title.IMDb) {
		title.IMDb = ""
	}
	if !tmdbPattern.MatchString(title.TMDB) {
		title.TMDB = ""
	}
	settings := s.settings()
	sources := slices.DeleteFunc(s.used(settings), func(source Source) bool { return !title.knownTo(source.Name) })
	if len(sources) == 0 {
		return nil
	}
	answers := s.load(ctx, title.Item)
	forgetOtherEpisode(answers, title)
	if stale := s.stale(sources, answers, settings); len(stale) > 0 {
		// What PublicMetaDB, AniSkip and Anime Skip are asked about is
		// part of the key, so that a request renumbered meanwhile is not
		// given the answers about another episode.
		key := title.Item.String() + "|" + title.askedAs(PublicMetaDB) + "|" + title.askedAs(AniSkip) + "|" + title.askedAs(AnimeSkip)
		result, _, _ := s.flight.Do(key, func() (any, error) {
			// The answers are kept even once the request that asked is
			// canceled, as when an app stops waiting.
			return s.refresh(context.WithoutCancel(ctx), title, answers, stale, settings), nil
		})
		answers = result.(map[string]answer)
	}
	return merge(answers, sources, title.Runtime, cmp.Or(title.Length, title.Runtime))
}

// forgetOtherEpisode drops from the answers kept about an episode
// PublicMetaDB's, when it was asked about another episode than TMDB's
// place of it now, as before its series' numbering was known or changed,
// or when no episode of TMDB is surely it: it is then asked again, if at
// all, and its segments of another episode are neither given nor kept.
// AniSkip's and Anime Skip's go alike when the anime mapping now places
// the title in another entry or episode.
func forgetOtherEpisode(answers map[string]answer, title Title) {
	for _, database := range []string{AniSkip, AnimeSkip} {
		if kept, ok := answers[database]; ok && title.askedAs(database) != "" && kept.Asked != title.askedAs(database) {
			delete(answers, database)
		}
	}
	kept, ok := answers[PublicMetaDB]
	if !ok || title.movie() {
		return
	}
	_, _, placed := title.tmdbPlace()
	if !placed || cmp.Or(kept.Asked, placeName(title.Season, title.Episode)) != title.askedAs(PublicMetaDB) {
		delete(answers, PublicMetaDB)
	}
}

// used are the sources whose answers count: those the settings turn on, in
// their order, but PublicMetaDB while no key for it is saved, and Anime
// Skip while no client ID is.
func (s *Service) used(settings accounts.Settings) []Source {
	return slices.DeleteFunc(s.on(settings), func(source Source) bool {
		return source.Name == PublicMetaDB && settings.PublicMetaDBKey == "" || source.Name == AnimeSkip && settings.AnimeSkipKey == ""
	})
}

// rank is the place of name in order, past its end when missing.
func rank(order []string, name string) int {
	if i := slices.Index(order, name); i >= 0 {
		return i
	}
	return len(order)
}

// load reads the answers kept for a title; none when there are none or the
// database cannot be read, so that the sources are asked.
func (s *Service) load(ctx context.Context, item accounts.ID) map[string]answer {
	var data []byte
	err := s.db.QueryRow(ctx, "SELECT answers FROM media_segments WHERE item_id = $1", item).Scan(&data)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			s.logger.Warn("Reading media segments failed", "error", err)
		}
		return map[string]answer{}
	}
	answers := map[string]answer{}
	if err := json.Unmarshal(data, &answers); err != nil {
		return map[string]answer{}
	}
	return answers
}

// stale returns the sources to ask about a title: those never asked, or
// whose answer expired. A database is not asked while the rate limit it set
// lasts, nor PublicMetaDB with a key it refused, nor Anime Skip with a
// client ID it refused; as they were not asked, they are once they may be.
func (s *Service) stale(sources []Source, answers map[string]answer, settings accounts.Settings) []Source {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var stale []Source
	for _, source := range sources {
		if kept, ok := answers[source.Name]; ok && now.Before(kept.Expires) {
			continue
		}
		if now.Before(s.limited[source.Name]) || source.Name == PublicMetaDB && settings.PublicMetaDBKey == s.refused[PublicMetaDB] ||
			source.Name == AnimeSkip && settings.AnimeSkipKey == s.refused[AnimeSkip] {
			continue
		}
		stale = append(stale, source)
	}
	return stale
}

// refresh asks the stale sources, all at once, and keeps their answers with
// the others'. A source that fails keeps the segments it gave before, if
// any, and is asked again after failedFor, or once the rate limit its
// Retry-After sets ends if later. A PublicMetaDB refusing the key, or an
// Anime Skip refusing the client ID, leaves no answer: the title is asked
// again with the next one.
func (s *Service) refresh(ctx context.Context, title Title, answers map[string]answer, stale []Source, settings accounts.Settings) map[string]answer {
	now := s.now()
	fresh := maps.Clone(answers)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, source := range stale {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, askTimeout)
			defer cancel()
			marks, err := s.ask(ctx, source, title, settings)
			result := answer{Marks: marks, Expires: now.Add(nothingFor)}
			var limited *rateLimited
			switch {
			case source.Name == PublicMetaDB && errors.Is(err, ErrKeyRefused):
				s.refuse(PublicMetaDB, settings.PublicMetaDBKey)
				return
			case source.Name == AnimeSkip && errors.Is(err, ErrKeyRefused):
				s.refuse(AnimeSkip, settings.AnimeSkipKey)
				return
			case errors.As(err, &limited):
				s.logger.Info("A segment database limits requests", "database", source.Name, "until", limited.until)
				s.limit(source.Name, limited.until)
				result = answer{Marks: answers[source.Name].Marks, Expires: now.Add(failedFor)}
			case err != nil:
				s.logger.Info("A segment database did not answer", "database", source.Name, "error", err)
				result = answer{Marks: answers[source.Name].Marks, Expires: now.Add(failedFor)}
			case len(marks) > 0:
				result.Expires = now.Add(foundFor)
			}
			result.Asked = title.askedAs(source.Name)
			mu.Lock()
			fresh[source.Name] = result
			mu.Unlock()
		})
	}
	wg.Wait()
	data, err := json.Marshal(fresh)
	if err == nil {
		_, err = s.db.Exec(ctx, `INSERT INTO media_segments (item_id, answers) VALUES ($1, $2)
			ON CONFLICT (item_id) DO UPDATE SET answers = excluded.answers, updated_at = now()`, title.Item, data)
	}
	if err != nil {
		s.logger.Warn("Saving media segments failed", "error", err)
	}
	return fresh
}

// refuse remembers that database refused key, which it is not asked with
// again, and logs it once per key rather than once per title.
func (s *Service) refuse(database, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused[database] == key {
		return
	}
	s.refused[database] = key
	switch database {
	case PublicMetaDB:
		s.logger.Warn("PublicMetaDB refused the API key: it is not asked for segments until another key is saved in the settings")
	case AnimeSkip:
		s.logger.Warn("Anime Skip refused the client ID: it is not asked for segments until another client ID is saved in the settings")
	case TheIntroDB:
		s.logger.Warn("TheIntroDB refused the API key: it is asked without one until another key is saved in the settings")
	}
}

// usable is key unless database refused it.
func (s *Service) usable(database, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused[database] == key {
		return ""
	}
	return key
}

// limit leaves a database unasked until until.
func (s *Service) limit(name string, until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if until.After(s.limited[name]) {
		s.limited[name] = until
	}
}

// merge picks, for each type, the segments of the first source that has
// any, and places them in the title. Segments lasting until the end of a
// title of unknown runtime are left out, as their end is unknown, and so
// are those that cannot be right (see plausible); the next source may
// then have that type. Of the sources that time segments on several
// releases, those of the release that fits length are taken (see
// fitRelease).
func merge(answers map[string]answer, sources []Source, runtime, length time.Duration) []Segment {
	marks := make([][]mark, len(sources))
	for i, source := range sources {
		marks[i] = fitRelease(answers[source.Name].Marks, length)
	}
	var segments []Segment
	for _, kind := range []Type{Recap, Intro, Outro, Preview} {
		for i, source := range sources {
			before := len(segments)
			for _, m := range marks[i] {
				if m.Type != kind {
					continue
				}
				segment := Segment{Type: kind, Start: time.Duration(m.StartMS) * time.Millisecond, End: runtime,
					Origin: Origin{Found: InDatabase, Database: source.Name, Confidence: m.Confidence}}
				if m.EndMS != nil {
					segment.End = time.Duration(*m.EndMS) * time.Millisecond
				}
				if segment.End > segment.Start && plausible(segment, runtime) {
					segments = append(segments, segment)
				}
			}
			if len(segments) > before {
				break
			}
		}
	}
	slices.SortStableFunc(segments, func(a, b Segment) int { return cmp.Compare(a.Start, b.Start) })
	return segments
}

// fitRelease leaves, of marks timed on releases of known lengths, as
// AniSkip's and Anime Skip's are, those of one release for each type: the
// release whose length is within a tenth of length, plain segments before
// mixed ones, then the closest, then the first listed. A type no release
// of which fits is left out, as its times may not fit the version played.
// With length unknown, the first listed plain release of each type is
// taken. Marks without a release length, as the other databases' are,
// are kept as they are.
func fitRelease(marks []mark, length time.Duration) []mark {
	if !slices.ContainsFunc(marks, func(m mark) bool { return m.ReleaseMS > 0 }) {
		return marks
	}
	target := length.Milliseconds()
	off := func(m mark) int64 {
		if target <= 0 {
			return 0
		}
		return max(m.ReleaseMS-target, target-m.ReleaseMS)
	}
	var kept []mark
	for _, kind := range []Type{Recap, Intro, Outro, Preview} {
		var best *mark
		for i := range marks {
			m := &marks[i]
			if m.Type != kind || m.ReleaseMS <= 0 || target > 0 && off(*m)*releaseTolerance > target {
				continue
			}
			if best == nil || cmp.Or(compareBool(m.Mixed, best.Mixed), cmp.Compare(off(*m), off(*best))) < 0 {
				best = m
			}
		}
		if best == nil {
			continue
		}
		for _, m := range marks {
			if m.Type == kind && m.ReleaseMS == best.ReleaseMS && m.Mixed == best.Mixed {
				kept = append(kept, m)
			}
		}
	}
	return kept
}

// plausible reports whether a database's segment can be what its type
// says, in a title of runtime, 0 when unknown. Credits and previews never
// start at the title's beginning: TheIntroDB gives such a start for none,
// and so do some records of the other databases, as one of PublicMetaDB
// giving credits over a whole episode. No segment lasts more than half the
// title.
func plausible(segment Segment, runtime time.Duration) bool {
	if (segment.Type == Outro || segment.Type == Preview) && segment.Start == 0 {
		return false
	}
	return runtime <= 0 || segment.End-segment.Start <= runtime/2
}

// ask asks a source for a title's segments: none when it knows nothing of
// the title.
func (s *Service) ask(ctx context.Context, source Source, title Title, settings accounts.Settings) ([]mark, error) {
	switch source.Name {
	case AniSkip:
		return s.askAniSkip(ctx, source.URL, title)
	case AnimeSkip:
		return s.askAnimeSkip(ctx, source.URL, title, settings.AnimeSkipKey)
	case TheIntroDB:
		return s.askTheIntroDB(ctx, source.URL, title, settings.TheIntroDBKey)
	case IntroDB:
		return s.askIntroDB(ctx, source.URL, title)
	case PublicMetaDB:
		return s.askPublicMetaDB(ctx, source.URL, title, settings.PublicMetaDBKey)
	case SkipDB:
		return s.askSkipDB(ctx, source.URL, title)
	default:
		return nil, nil
	}
}

// span is a segment as TheIntroDB gives it, in milliseconds. A missing
// start is the beginning of the title; a missing end, its end.
type span struct {
	StartMS *int64 `json:"start_ms"`
	EndMS   *int64 `json:"end_ms"`
}

// askTheIntroDB asks TheIntroDB, by TMDB identifier when known as it
// prefers, else by IMDb identifier, with key unless it refused it. A key it
// refuses is logged and the question asked again without it, as TheIntroDB
// answers without a key too.
func (s *Service) askTheIntroDB(ctx context.Context, base string, title Title, key string) ([]mark, error) {
	query := url.Values{}
	if title.TMDB != "" {
		query.Set("tmdb_id", title.TMDB)
	} else {
		query.Set("imdb_id", title.IMDb)
	}
	if !title.movie() {
		query.Set("season", strconv.Itoa(title.Season))
		query.Set("episode", strconv.Itoa(title.Episode))
	}
	if title.Runtime > 0 {
		query.Set("duration_ms", strconv.FormatInt(title.Runtime.Milliseconds(), 10))
	}
	var body struct {
		Intro   []span `json:"intro"`
		Recap   []span `json:"recap"`
		Credits []span `json:"credits"`
		Preview []span `json:"preview"`
	}
	target := base + "/media?" + query.Encode()
	key = s.usable(TheIntroDB, key)
	found, err := s.get(ctx, target, key, &body)
	if key != "" && errors.Is(err, ErrKeyRefused) {
		s.refuse(TheIntroDB, key)
		found, err = s.get(ctx, target, "", &body)
	}
	if err != nil || !found {
		return nil, err
	}
	var marks []mark
	// TheIntroDB marks "no segment" with an intro or recap ending at 0,
	// or credits or a preview starting at 0.
	for kind, spans := range map[Type][]span{Intro: body.Intro, Recap: body.Recap} {
		for _, sp := range spans {
			if sp.EndMS != nil && *sp.EndMS > 0 {
				marks = append(marks, mark{Type: kind, StartMS: deref(sp.StartMS), EndMS: sp.EndMS})
			}
		}
	}
	for kind, spans := range map[Type][]span{Outro: body.Credits, Preview: body.Preview} {
		for _, sp := range spans {
			if sp.StartMS != nil && *sp.StartMS > 0 {
				marks = append(marks, mark{Type: kind, StartMS: *sp.StartMS, EndMS: sp.EndMS})
			}
		}
	}
	return marks, nil
}

func deref(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

// askIntroDB asks IntroDB, which knows titles by IMDb identifier only. Its
// post-credits scenes are left out: Jellyfin has no such type, and they are
// what a viewer stays for.
func (s *Service) askIntroDB(ctx context.Context, base string, title Title) ([]mark, error) {
	if title.IMDb == "" {
		return nil, nil
	}
	query := url.Values{"imdb_id": {title.IMDb}}
	if title.movie() {
		query.Set("is_movie", "true")
	} else {
		query.Set("season", strconv.Itoa(title.Season))
		query.Set("episode", strconv.Itoa(title.Episode))
	}
	type segment struct {
		StartMS int64 `json:"start_ms"`
		EndMS   int64 `json:"end_ms"`
	}
	// IntroDB answers null for the segments it does not know.
	var body struct {
		Intro *segment `json:"intro"`
		Recap *segment `json:"recap"`
		Outro *segment `json:"outro"`
	}
	if found, err := s.get(ctx, base+"/segments?"+query.Encode(), "", &body); err != nil || !found {
		return nil, err
	}
	var marks []mark
	for kind, sg := range map[Type]*segment{Intro: body.Intro, Recap: body.Recap, Outro: body.Outro} {
		if sg != nil && sg.EndMS > sg.StartMS {
			marks = append(marks, mark{Type: kind, StartMS: sg.StartMS, EndMS: new(sg.EndMS)})
		}
	}
	return marks, nil
}

// skipRecord is a contributor's skip timestamps for a title on PublicMetaDB,
// timed on a streaming or a physical release, in milliseconds. A segment
// not submitted has a null start and end.
type skipRecord struct {
	ID             string   `json:"id"`
	Source         string   `json:"source"`
	Created        string   `json:"created"`
	IntroStartMS   *float64 `json:"intro_start_ms"`
	IntroEndMS     *float64 `json:"intro_end_ms"`
	RecapStartMS   *float64 `json:"recap_start_ms"`
	RecapEndMS     *float64 `json:"recap_end_ms"`
	CreditsStartMS *float64 `json:"credits_start_ms"`
	CreditsEndMS   *float64 `json:"credits_end_ms"`
	PreviewStartMS *float64 `json:"preview_start_ms"`
	PreviewEndMS   *float64 `json:"preview_end_ms"`
}

// marks are the segments a record gives: those with a start and an end
// after it. Its credits are the outro.
func (r skipRecord) marks() []mark {
	var marks []mark
	for _, sp := range []struct {
		kind       Type
		start, end *float64
	}{
		{Intro, r.IntroStartMS, r.IntroEndMS},
		{Recap, r.RecapStartMS, r.RecapEndMS},
		{Outro, r.CreditsStartMS, r.CreditsEndMS},
		{Preview, r.PreviewStartMS, r.PreviewEndMS},
	} {
		if sp.start == nil || sp.end == nil {
			continue
		}
		start, end := int64(math.Round(*sp.start)), int64(math.Round(*sp.end))
		if start >= 0 && end > start {
			marks = append(marks, mark{Type: sp.kind, StartMS: start, EndMS: &end})
		}
	}
	return marks
}

// askPublicMetaDB asks PublicMetaDB, which knows titles by TMDB identifier
// only, and episodes by TMDB's numbers, with the server's key. An episode
// no episode of TMDB is surely is not asked about.
func (s *Service) askPublicMetaDB(ctx context.Context, base string, title Title, key string) ([]mark, error) {
	season, episode, placed := title.tmdbPlace()
	if title.TMDB == "" || !placed {
		return nil, nil
	}
	query := url.Values{"tmdb_id": {title.TMDB}, "media_type": {"movie"}, "perPage": {strconv.Itoa(skipRecords)}}
	if !title.movie() {
		query.Set("media_type", "tv")
		query.Set("season", strconv.Itoa(season))
		query.Set("episode", strconv.Itoa(episode))
	}
	var body struct {
		Items []skipRecord `json:"items"`
	}
	if found, err := s.getPublicMetaDB(ctx, base+"/api/external/skips?"+query.Encode(), key, &body); err != nil || !found {
		return nil, err
	}
	return pickSkips(body.Items), nil
}

// pickSkips returns the segments of the one record a title's segments are
// taken from. PublicMetaDB keeps a record per contributor and release kind,
// a contributor posting again updating theirs, and lists them all without
// their votes. Records are not mixed, as segments timed on different
// releases do not line up. Among the records giving segments, preferred
// are in turn: one timed on a streaming release, as the versions addons
// offer mostly are; one giving more segments; the latest created; and the
// smallest identifier, so that an answer gives the same segments whatever
// the order of its records.
func pickSkips(records []skipRecord) []mark {
	type candidate struct {
		marks     []mark
		streaming bool
		created   time.Time
		id        string
	}
	var best *candidate
	for _, record := range records {
		c := candidate{marks: record.marks(), streaming: record.Source == "streaming", id: record.ID}
		if len(c.marks) == 0 {
			continue
		}
		// An unreadable date counts as the oldest.
		c.created = created(record.Created)
		if best == nil || cmp.Or(
			-compareBool(c.streaming, best.streaming),
			-cmp.Compare(len(c.marks), len(best.marks)),
			-c.created.Compare(best.created),
			cmp.Compare(c.id, best.id),
		) < 0 {
			best = &c
		}
	}
	if best == nil {
		return nil
	}
	return best.marks
}

// created reads a record's creation date: RFC 3339, or with a space between
// the day and the time, as PublicMetaDB writes it. It is the zero time when
// unreadable.
func created(text string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05.999999999Z07:00"} {
		if t, err := time.Parse(layout, text); err == nil {
			return t
		}
	}
	return time.Time{}
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

// skipDBSegment is a segment as SkipDB gives it, in milliseconds, with how
// it was matched to the duration asked with, and SkipDB's confidence in it.
type skipDBSegment struct {
	StartMS float64 `json:"start_ms"`
	// EndMS is nil for credits or a preview lasting until the end.
	EndMS      *float64 `json:"end_ms"`
	Match      string   `json:"match"`
	Confidence *float64 `json:"confidence"`
}

// rating is a database's confidence in a segment when it is one, from 0
// to 1; nil otherwise.
func rating(confidence *float64) *float64 {
	if confidence == nil || !(*confidence >= 0 && *confidence <= 1) {
		return nil
	}
	return new(*confidence)
}

// skipDBTypes are SkipDB's segment types, by the keys of its answers.
var skipDBTypes = map[string]Type{"intro": Intro, "recap": Recap, "outro": Outro, "preview": Preview}

// askSkipDB asks SkipDB, which knows titles by IMDb identifier only, with
// the title's runtime in seconds when known: SkipDB then gives the segments
// timed on the release of the closest duration, shifted earlier when it
// differs by a few seconds. A segment whose release differs too much is
// "out-of-range" and left out, as its times may not fit the version played.
// SkipDB answers null for a type never submitted, and 0 to 0 for one it
// knows the title lacks.
func (s *Service) askSkipDB(ctx context.Context, base string, title Title) ([]mark, error) {
	if title.IMDb == "" {
		return nil, nil
	}
	query := url.Values{"imdb_id": {title.IMDb}}
	if !title.movie() {
		query.Set("season", strconv.Itoa(title.Season))
		query.Set("episode", strconv.Itoa(title.Episode))
	}
	if seconds := math.Round(title.Runtime.Seconds()); seconds > 0 {
		query.Set("duration", strconv.FormatFloat(seconds, 'f', 0, 64))
	}
	var body struct {
		Segments map[string]*skipDBSegment `json:"segments"`
	}
	if found, err := s.get(ctx, base+"/api/segments?"+query.Encode(), "", &body); err != nil || !found {
		return nil, err
	}
	var marks []mark
	for key, sg := range body.Segments {
		kind, ok := skipDBTypes[key]
		if !ok || sg == nil || sg.Match == "out-of-range" {
			continue
		}
		start, confidence := int64(math.Round(sg.StartMS)), rating(sg.Confidence)
		if sg.EndMS == nil {
			if (kind == Outro || kind == Preview) && start > 0 {
				marks = append(marks, mark{Type: kind, StartMS: start, Confidence: confidence})
			}
			continue
		}
		if end := int64(math.Round(*sg.EndMS)); start >= 0 && end > start {
			marks = append(marks, mark{Type: kind, StartMS: start, EndMS: &end, Confidence: confidence})
		}
	}
	return marks, nil
}

// aniSkipTypes are AniSkip's skip types, as Polyfin asks for them, and
// whether each is mixed: an intro or credits running over the episode's
// own scenes.
var aniSkipTypes = map[string]struct {
	kind  Type
	mixed bool
}{"op": {Intro, false}, "ed": {Outro, false}, "recap": {Recap, false}, "mixed-op": {Intro, true}, "mixed-ed": {Outro, true}}

// askAniSkip asks AniSkip, which knows anime by their MyAnimeList entry
// and the entry's own numbering of its episodes, a movie being its
// episode 1. It is asked for the segments of every release of the episode
// (episodeLength=0): each keeps the length of the release it was timed on,
// by which the release fitting the version is picked (see fitRelease).
// AniSkip answers 404 about an episode it knows nothing of.
func (s *Service) askAniSkip(ctx context.Context, base string, title Title) ([]mark, error) {
	if title.askedAs(AniSkip) == "" {
		return nil, nil
	}
	query := url.Values{"types": {"op", "ed", "recap", "mixed-op", "mixed-ed"}, "episodeLength": {"0"}}
	var body struct {
		Found   bool `json:"found"`
		Results []struct {
			Interval struct {
				StartTime float64 `json:"startTime"`
				EndTime   float64 `json:"endTime"`
			} `json:"interval"`
			SkipType      string  `json:"skipType"`
			EpisodeLength float64 `json:"episodeLength"`
		} `json:"results"`
	}
	target := base + "/v2/skip-times/" + strconv.Itoa(title.MyAnimeList) + "/" + strconv.Itoa(title.AnimeEpisode) + "?" + query.Encode()
	if found, err := s.get(ctx, target, "", &body); err != nil || !found || !body.Found {
		return nil, err
	}
	var marks []mark
	for _, result := range body.Results {
		skip, ok := aniSkipTypes[result.SkipType]
		start, end, release := milliseconds(result.Interval.StartTime), milliseconds(result.Interval.EndTime), milliseconds(result.EpisodeLength)
		if ok && start >= 0 && end > start && release > 0 {
			marks = append(marks, mark{Type: skip.kind, StartMS: start, EndMS: &end, ReleaseMS: release, Mixed: skip.mixed})
		}
	}
	return marks, nil
}

// milliseconds rounds seconds to milliseconds.
func milliseconds(seconds float64) int64 {
	return int64(math.Round(seconds * 1000))
}

// animeSkipTypes are the types of Anime Skip's timestamps that give
// segments. Its other types, such as Canon, Filler or Branding, give none,
// and end the segment before them.
var animeSkipTypes = map[string]Type{
	"Intro": Intro, "New Intro": Intro, "Mixed Intro": Intro, "Recap": Recap,
	"Credits": Outro, "New Credits": Outro, "Mixed Credits": Outro, "Preview": Preview,
}

// animeSkipLink is a link of a show of Anime Skip to its entry on another
// service: "anilist.co" and the entry's identifier there.
type animeSkipLink struct {
	Service   string `json:"service"`
	ServiceID string `json:"serviceId"`
}

// animeSkipPoint is a timestamp of Anime Skip: where a part of an episode
// starts, in seconds, and its type.
type animeSkipPoint struct {
	At   float64 `json:"at"`
	Type struct {
		Name string `json:"name"`
	} `json:"type"`
}

// animeSkipEpisode is an episode of a show on Anime Skip, by its number and
// its season, as Anime Skip writes it ("" when it gives none), and the
// segments its timestamps give.
type animeSkipEpisode struct {
	number int
	season string
	marks  []mark
}

// animeSkipShow is what Anime Skip gave of the shows of an anime entry,
// and when.
type animeSkipShow struct {
	episodes []animeSkipEpisode
	at       time.Time
}

// askAnimeSkip asks Anime Skip, with the client ID, which knows anime by
// their AniList entry, for the episode numbered as the entry numbers it, a
// movie being its episode 1 (see animeSkipRows). Several of its episodes
// may have that number, timed on releases of different lengths: each
// segment keeps the length of its release, by which the release fitting
// the version is picked (see fitRelease).
func (s *Service) askAnimeSkip(ctx context.Context, base string, title Title, clientID string) ([]mark, error) {
	if title.askedAs(AnimeSkip) == "" {
		return nil, nil
	}
	episodes, err := s.animeSkipEpisodes(ctx, base, title.AniList, clientID)
	if err != nil {
		return nil, err
	}
	var marks []mark
	for _, episode := range animeSkipRows(episodes, title.AnimeEpisode, title.AnimeSeason, title.AnimeSeasonEpisode) {
		marks = append(marks, episode.marks...)
	}
	return marks, nil
}

// animeSkipRows are the episodes of an AniList entry's shows that may be
// its episode number, which is episode seasonEpisode of season on TVDB
// (0 when unknown). A show linked to one entry may hold several seasons,
// each numbering its episodes from 1. When the episodes of that number
// are all of one season, or all without one, they are all kept.
// Otherwise only those of season are, if any, and only when the entry
// numbers the episode as TVDB's season does: an entry that starts
// mid-season numbers its episodes otherwise, and the season's episode of
// that number is another one. None are kept when season is unknown, the
// numbers differ, or some of them have no season, as which episode the
// entry means cannot be told.
func animeSkipRows(episodes []animeSkipEpisode, number, season, seasonEpisode int) []animeSkipEpisode {
	var rows []animeSkipEpisode
	for _, episode := range episodes {
		if episode.number == number {
			rows = append(rows, episode)
		}
	}
	if !slices.ContainsFunc(rows, func(row animeSkipEpisode) bool { return row.season != rows[0].season }) {
		return rows
	}
	if season <= 0 || seasonEpisode != number || slices.ContainsFunc(rows, func(row animeSkipEpisode) bool { return row.season == "" }) {
		return nil
	}
	return slices.DeleteFunc(rows, func(row animeSkipEpisode) bool { return row.season != strconv.Itoa(season) })
}

// animeSkipEpisodes are the episodes giving segments of the shows Anime
// Skip links to the AniList entry anilist, the first animeSkipShowsAsked
// of them: those read lately, else asked. Anime Skip finds shows by the
// start of the identifier, so only those whose link names the entry
// exactly count. An episode of the same number, season and release as one
// before is left out.
func (s *Service) animeSkipEpisodes(ctx context.Context, base string, anilist int, clientID string) ([]animeSkipEpisode, error) {
	now := s.now()
	s.mu.Lock()
	kept, ok := s.animeSkipShows[anilist]
	s.mu.Unlock()
	if ok && now.Sub(kept.at) < animeSkipShowsFor {
		return kept.episodes, nil
	}
	id := strconv.Itoa(anilist)
	var found struct {
		Shows []struct {
			ID    string          `json:"id"`
			Links []animeSkipLink `json:"externalLinks"`
		} `json:"findShowsByExternalId"`
	}
	if err := s.animeSkipQuery(ctx, base, clientID, `query ($id: String!) { findShowsByExternalId(service: ANILIST, serviceId: $id) { id externalLinks { service serviceId } } }`,
		map[string]any{"id": id}, &found); err != nil {
		return nil, err
	}
	var episodes []animeSkipEpisode
	type row struct {
		number  int
		season  string
		release int64
	}
	seen := map[row]bool{}
	asked := 0
	for _, show := range found.Shows {
		named := slices.ContainsFunc(show.Links, func(link animeSkipLink) bool {
			return link.ServiceID == id && strings.Contains(strings.ToLower(link.Service), "anilist")
		})
		if !named || asked == animeSkipShowsAsked {
			continue
		}
		asked++
		var body struct {
			Episodes []struct {
				Season       string           `json:"season"`
				Number       string           `json:"number"`
				BaseDuration float64          `json:"baseDuration"`
				Timestamps   []animeSkipPoint `json:"timestamps"`
			} `json:"findEpisodesByShowId"`
		}
		if err := s.animeSkipQuery(ctx, base, clientID,
			`query ($show: ID!) { findEpisodesByShowId(showId: $show) { season number baseDuration timestamps { at type { name } } } }`,
			map[string]any{"show": show.ID}, &body); err != nil {
			return nil, err
		}
		for _, episode := range body.Episodes {
			number, err := strconv.Atoi(strings.TrimSpace(episode.Number))
			// Seasons are compared as numbers when they are: "01" is "1".
			season := strings.TrimSpace(episode.Season)
			if n, bad := strconv.Atoi(season); bad == nil {
				season = strconv.Itoa(n)
			}
			key := row{number, season, milliseconds(episode.BaseDuration)}
			if err != nil || number <= 0 || seen[key] {
				continue
			}
			if marks := animeSkipMarks(episode.Timestamps, key.release); len(marks) > 0 {
				seen[key] = true
				episodes = append(episodes, animeSkipEpisode{number: number, season: season, marks: marks})
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.animeSkipShows, func(_ int, show animeSkipShow) bool { return now.Sub(show.at) >= animeSkipShowsFor })
	if len(s.animeSkipShows) >= animeSkipShowsKept {
		oldest := 0
		for key, show := range s.animeSkipShows {
			if oldest == 0 || show.at.Before(s.animeSkipShows[oldest].at) {
				oldest = key
			}
		}
		delete(s.animeSkipShows, oldest)
	}
	s.animeSkipShows[anilist] = animeSkipShow{episodes: episodes, at: now}
	return episodes, nil
}

// animeSkipMarks are the segments that an episode's timestamps give, timed
// on a release lasting release milliseconds. A timestamp is where a part
// starts: a part of a type that gives segments runs to the next timestamp
// of another type, the last part to the end.
func animeSkipMarks(points []animeSkipPoint, release int64) []mark {
	if release <= 0 {
		return nil
	}
	points = slices.Clone(points)
	slices.SortStableFunc(points, func(a, b animeSkipPoint) int { return cmp.Compare(a.At, b.At) })
	var marks []mark
	for i := 0; i < len(points); {
		kind := animeSkipTypes[points[i].Type.Name]
		next := i + 1
		for next < len(points) && animeSkipTypes[points[next].Type.Name] == kind {
			next++
		}
		m := mark{Type: kind, StartMS: max(milliseconds(points[i].At), 0), ReleaseMS: release}
		if next < len(points) {
			m.EndMS = new(milliseconds(points[next].At))
		}
		if kind != "" && (m.EndMS == nil || *m.EndMS > m.StartMS) {
			marks = append(marks, m)
		}
		i = next
	}
	return marks
}

// animeSkipQuery asks Anime Skip's GraphQL API query, with variables and
// the client ID, and reads the data it answers into data. An answer
// giving errors fails.
func (s *Service) animeSkipQuery(ctx context.Context, base, clientID, query string, variables map[string]any, data any) error {
	payload, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Client-ID", clientID)
	body := struct {
		Data   any `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}{Data: data}
	found, err := s.do(request, &body, maxAnimeSkipAnswer)
	switch {
	case err != nil:
		return err
	case !found:
		return errors.New("HTTP 404")
	case len(body.Errors) > 0:
		return fmt.Errorf("the answer gives an error: %s", body.Errors[0].Message)
	}
	return nil
}

// CheckKey asks database, TheIntroDB, PublicMetaDB or Anime Skip, one
// question with key, an API key or Anime Skip's client ID: ErrKeyRefused
// when it refuses the key, another error when it could not be asked. A key
// it accepts is asked with again, even one it refused before.
func (s *Service) CheckKey(ctx context.Context, database, key string) error {
	base := publicURLs[database]
	for _, source := range s.sources {
		if source.Name == database {
			base = source.URL
		}
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	var err error
	switch database {
	case PublicMetaDB:
		// The skip timestamps of a known movie, which take a key.
		var body json.RawMessage
		_, err = s.getPublicMetaDB(ctx, base+"/api/external/skips?media_type=movie&perPage=1&tmdb_id=550", key, &body)
	case TheIntroDB:
		err = s.checkTheIntroDBKey(ctx, base, key)
	case AnimeSkip:
		// The types of timestamps, a short answer that takes a client ID.
		var body json.RawMessage
		err = s.animeSkipQuery(ctx, base, key, `{ allTimestampTypes { id } }`, map[string]any{}, &body)
	default:
		return fmt.Errorf("%s takes no key", database)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused[database] == key {
		delete(s.refused, database)
	}
	return nil
}

// checkTheIntroDBKey submits nothing to TheIntroDB with key. Its media
// answers ignore a key they do not know, while a submission checks the key
// before its body: an empty body, which submits nothing, is refused as
// invalid (400 or 422) once the key is accepted, and the key refused with
// 401, or 403 for a locked account. Any other answer leaves the key
// unchecked. Submissions are /v4's alone: the frozen /v3 that base names,
// whose media answers are still read, keeps GET /media only.
func (s *Service) checkTheIntroDBKey(ctx context.Context, base, key string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, theIntroDBv4(base)+"/submit", strings.NewReader("{}"))
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", s.userAgent)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := s.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxAnswer))
	switch status := response.StatusCode; status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("HTTP %d: %w", status, ErrKeyRefused)
	default:
		return fmt.Errorf("HTTP %d", status)
	}
}

// theIntroDBv4 is the /v4 address of TheIntroDB whose /v3 is base: base
// with its version replaced, or followed by /v4 when it names none, as a
// test's address.
func theIntroDBv4(base string) string {
	base = strings.TrimRight(base, "/")
	if i := strings.LastIndex(base, "/"); i >= 0 {
		last := base[i+1:]
		if len(last) > 1 && last[0] == 'v' && strings.Trim(last[1:], "0123456789") == "" {
			base = base[:i]
		}
	}
	return base + "/v4"
}

// rateLimited reports a database that answered 429 with a Retry-After, and
// when it may be asked again.
type rateLimited struct {
	until time.Time
}

func (e *rateLimited) Error() string {
	return "HTTP 429 until " + e.until.Format(time.RFC3339)
}

// retryAfter reads a Retry-After header, in seconds or as a date, into
// when a database may be asked again, at most maxRateLimit after now.
func retryAfter(value string, now time.Time) (time.Time, bool) {
	var until time.Time
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds >= 0 {
		until = now.Add(time.Duration(seconds) * time.Second)
	} else if date, err := http.ParseTime(value); err == nil {
		until = date
	} else {
		return time.Time{}, false
	}
	if latest := now.Add(maxRateLimit); until.After(latest) {
		until = latest
	}
	return until, true
}

// get reads a database's JSON answer into body, sending key, if any, as a
// bearer token. found is false when the database answered that it knows
// nothing of the title. A refused key is ErrKeyRefused, and a 429 with a
// Retry-After a *rateLimited.
func (s *Service) get(ctx context.Context, target, key string, body any) (found bool, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false, err
	}
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	return s.do(request, body, maxAnswer)
}

// do sends request, and reads the JSON answer into body, as get does, up to
// limit bytes.
func (s *Service) do(request *http.Request, body any, limit int64) (found bool, err error) {
	request.Header.Set("User-Agent", s.userAgent)
	request.Header.Set("Accept", "application/json")
	response, err := s.client.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	switch status := response.StatusCode; {
	case status == http.StatusNotFound:
		return false, nil
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return false, fmt.Errorf("HTTP %d: %w", status, ErrKeyRefused)
	case status == http.StatusTooManyRequests:
		if until, ok := retryAfter(response.Header.Get("Retry-After"), s.now()); ok {
			return false, &rateLimited{until: until}
		}
		return false, fmt.Errorf("HTTP %d", status)
	case status != http.StatusOK:
		return false, fmt.Errorf("HTTP %d", status)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, limit)).Decode(body); err != nil {
		return false, fmt.Errorf("read the answer: %w", err)
	}
	return true, nil
}
