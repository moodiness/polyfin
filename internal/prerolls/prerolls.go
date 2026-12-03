// Package prerolls keeps the pre-rolls: short videos an administrator
// uploads, which the apps that ask for intros play before movies and
// episodes. Rules choose which: before movies, episodes or both, of some
// genres or content ratings, on some days of every year, for some users
// or groups, how many clips a play gets (one to three), shuffled or in
// turn, and how often a rule plays for a user: every play, or once in so
// many hours. The first rule, in the administrators' order, that plays
// for a play gives its clips; a rule waiting for a user leaves the play to
// the next. A user may turn pre-rolls off for themselves while the
// settings let them (see accounts.Settings.PrerollsOptional).
//
// Clips are kept in a folder of their own, and the rules and clips in
// memory: an app asking for the intros of a title gets them from there,
// with one read and one write of what the user's plays were.
package prerolls

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/moodiness/polyfin/internal/accounts"
)

// Bounds of the clips and rules.
const (
	// MaxClipBytes is the largest clip an administrator may upload: two
	// minutes of 4K video at 30 Mbit/s take 450 MB.
	MaxClipBytes = 500_000_000
	// MaxClips and MaxRules bound the clips and rules of the server, which
	// are kept in memory.
	MaxClips = 200
	MaxRules = 100
	// MaxNameLength bounds the names of clips and rules, in characters.
	MaxNameLength = 100
	// MaxPerPlay is the most clips a rule gives one play.
	MaxPerPlay = 3
	// MaxEveryHours is the longest a rule may wait before playing again
	// for a user: a year.
	MaxEveryHours = 8760
	// maxList bounds a rule's genres, ratings, users and groups, and
	// maxWord one genre or rating.
	maxList = 100
	maxWord = 100
)

// The titles a rule plays before.
const (
	BeforeMovies   = "movies"
	BeforeEpisodes = "episodes"
	BeforeBoth     = "both"
)

// Extensions are the extensions of the files a clip may be uploaded as.
var Extensions = []string{".mp4", ".m4v", ".mkv", ".mov", ".webm", ".ts", ".m2ts", ".avi", ".mpg", ".mpeg"}

var (
	// ErrNotFound reports a clip or a rule that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrNotVideo reports an upload ffprobe could not read as a video.
	ErrNotVideo = errors.New("the file is no video")
	// ErrUnsupportedFile reports an upload whose name has none of
	// Extensions.
	ErrUnsupportedFile = errors.New("the file is of a kind clips are not")
	// ErrTooManyClips and ErrTooManyRules report a server that holds
	// MaxClips clips, or MaxRules rules, already.
	ErrTooManyClips = errors.New("the server holds 200 clips at most")
	ErrTooManyRules = errors.New("the server holds 100 rules at most")
	// ErrInvalidOrder reports an order of the rules that does not name
	// each of them once.
	ErrInvalidOrder = errors.New("the order does not name every rule once")
)

// InvalidError reports a clip or a rule that cannot be saved; Code names
// what is wrong, as the admin API tells it: invalid_name, invalid_before,
// invalid_genres, invalid_ratings, invalid_days, invalid_audience,
// invalid_clips, invalid_per_play or invalid_every_hours.
type InvalidError struct{ Code string }

func (e InvalidError) Error() string { return "invalid pre-roll: " + e.Code }

// Clip is a clip an administrator uploaded: its name, its file in the
// folder of the clips, its size, its length, when it was added, and
// whether its file is missing, as after a restore on another system.
type Clip struct {
	ID      accounts.ID
	Name    string
	File    string
	Size    int64
	Runtime time.Duration
	AddedAt time.Time
	Missing bool
}

// Rule chooses the clips of some plays; see the package comment. From and
// To are month * 100 + day, both 0 for all year; when From comes after
// To, the days run over the new year. Clips are in their order.
type Rule struct {
	ID         accounts.ID
	Name       string
	Enabled    bool
	Before     string
	Genres     []string
	Ratings    []string
	From, To   int
	Users      []accounts.ID
	Groups     []accounts.ID
	Clips      []accounts.ID
	PerPlay    int
	Shuffle    bool
	EveryHours int
}

// Title is what rules know of the movie or episode played: an episode's
// genres and rating are its series'.
type Title struct {
	Episode bool
	Genres  []string
	Rating  string
}

// Why a rule plays nothing for a play (see Verdict).
const (
	ReasonOff      = "off"
	ReasonKind     = "kind"
	ReasonGenre    = "genre"
	ReasonRating   = "rating"
	ReasonDate     = "date"
	ReasonAudience = "audience"
	ReasonNoClips  = "no_clips"
	ReasonWaiting  = "waiting"
	ReasonEarlier  = "earlier"
)

// Verdict is how a rule judged a play: Reasons is empty for the rule that
// plays, else names each reason it does not; NextAt, for a rule waiting,
// is when it plays again for the user.
type Verdict struct {
	Rule    accounts.ID
	Reasons []string
	NextAt  *time.Time
}

// Choice is what plays before a title: the clips of Rule, none when no
// rule plays or the user turned pre-rolls off (OptedOut), with each rule's
// verdict in order.
type Choice struct {
	OptedOut bool
	Rule     *accounts.ID
	Clips    []Clip
	Verdicts []Verdict
}

// played is when a rule last played for a user, and the position of its
// next clip in turn.
type played struct {
	at   time.Time
	next int
}

// judge tells why rule plays nothing for user's play of title at now, in
// the server's time zone, nil when it plays, and when it plays again for
// a rule waiting. clips are the rule's clips that have a file.
func judge(rule Rule, clips []Clip, user accounts.User, title Title, now time.Time, last *played) ([]string, *time.Time) {
	var reasons []string
	if !rule.Enabled {
		reasons = append(reasons, ReasonOff)
	}
	if rule.Before == BeforeMovies && title.Episode || rule.Before == BeforeEpisodes && !title.Episode {
		reasons = append(reasons, ReasonKind)
	}
	if len(rule.Genres) > 0 && !slices.ContainsFunc(title.Genres, func(genre string) bool { return containsFold(rule.Genres, genre) }) {
		reasons = append(reasons, ReasonGenre)
	}
	if len(rule.Ratings) > 0 && (title.Rating == "" || !containsFold(rule.Ratings, title.Rating)) {
		reasons = append(reasons, ReasonRating)
	}
	if !rule.onDay(now) {
		reasons = append(reasons, ReasonDate)
	}
	if !rule.reaches(user) {
		reasons = append(reasons, ReasonAudience)
	}
	if len(clips) == 0 {
		reasons = append(reasons, ReasonNoClips)
	}
	if rule.EveryHours > 0 && last != nil {
		if next := last.at.Add(time.Duration(rule.EveryHours) * time.Hour); now.Before(next) {
			reasons = append(reasons, ReasonWaiting)
			return reasons, &next
		}
	}
	return reasons, nil
}

// onDay reports whether the rule plays on the day of at.
func (rule Rule) onDay(at time.Time) bool {
	if rule.From == 0 {
		return true
	}
	day := int(at.Month())*100 + at.Day()
	if rule.From <= rule.To {
		return day >= rule.From && day <= rule.To
	}
	return day >= rule.From || day <= rule.To
}

// reaches reports whether the rule plays for user: for everyone when it
// names no user nor group.
func (rule Rule) reaches(user accounts.User) bool {
	if len(rule.Users) == 0 && len(rule.Groups) == 0 {
		return true
	}
	return slices.Contains(rule.Users, user.ID) || user.GroupID != nil && slices.Contains(rule.Groups, *user.GroupID)
}

// pick takes count of clips for a play: at random, or in turn from next,
// and returns the position of the clip in turn after them.
func pick(clips []Clip, count int, shuffle bool, next int, random func(n int) int) ([]Clip, int) {
	count = min(count, len(clips))
	if shuffle {
		picked := slices.Clone(clips)
		for i := range count {
			j := i + random(len(picked)-i)
			picked[i], picked[j] = picked[j], picked[i]
		}
		return picked[:count], next
	}
	picked := make([]Clip, 0, count)
	start := next % len(clips)
	for i := range count {
		picked = append(picked, clips[(start+i)%len(clips)])
	}
	return picked, (start + count) % len(clips)
}

func containsFold(list []string, value string) bool {
	return slices.ContainsFunc(list, func(item string) bool { return strings.EqualFold(item, value) })
}

// validName trims a name, and reports whether it may name a clip or a
// rule: not empty, printable, MaxNameLength characters at most.
func validName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	return name, name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= MaxNameLength &&
		!strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
}

// validDay reports whether day, month * 100 + day, is a day of a year,
// the 29th of February included.
func validDay(day int) bool {
	month, date := day/100, day%100
	if month < 1 || month > 12 || date < 1 {
		return false
	}
	return date <= time.Date(2024, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// words trims a list of genres or ratings and drops its repeats, compared
// without regard to case; false for one too long or holding an empty word.
func words(list []string) ([]string, bool) {
	if len(list) > maxList {
		return nil, false
	}
	kept := make([]string, 0, len(list))
	for _, word := range list {
		word = strings.TrimSpace(word)
		if word == "" || utf8.RuneCountInString(word) > maxWord || !utf8.ValidString(word) {
			return nil, false
		}
		if !containsFold(kept, word) {
			kept = append(kept, word)
		}
	}
	return kept, true
}

// distinct drops the repeats of ids, in order.
func distinct(ids []accounts.ID) []accounts.ID {
	kept := make([]accounts.ID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(kept, id) {
			kept = append(kept, id)
		}
	}
	return kept
}

// checked returns rule as it is saved: its name trimmed and its lists
// without repeats, or the InvalidError of what is wrong. The clips it
// names must be clips of the server, which the store checks.
func checked(rule Rule) (Rule, error) {
	var ok bool
	if rule.Name, ok = validName(rule.Name); !ok {
		return Rule{}, InvalidError{"invalid_name"}
	}
	if rule.Before != BeforeMovies && rule.Before != BeforeEpisodes && rule.Before != BeforeBoth {
		return Rule{}, InvalidError{"invalid_before"}
	}
	if rule.Genres, ok = words(rule.Genres); !ok {
		return Rule{}, InvalidError{"invalid_genres"}
	}
	if rule.Ratings, ok = words(rule.Ratings); !ok {
		return Rule{}, InvalidError{"invalid_ratings"}
	}
	if (rule.From == 0) != (rule.To == 0) || rule.From != 0 && (!validDay(rule.From) || !validDay(rule.To)) {
		return Rule{}, InvalidError{"invalid_days"}
	}
	if len(rule.Users) > maxList || len(rule.Groups) > maxList {
		return Rule{}, InvalidError{"invalid_audience"}
	}
	rule.Users, rule.Groups = distinct(rule.Users), distinct(rule.Groups)
	if rule.Clips = distinct(rule.Clips); len(rule.Clips) == 0 || len(rule.Clips) > MaxClips {
		return Rule{}, InvalidError{"invalid_clips"}
	}
	if rule.PerPlay < 1 || rule.PerPlay > MaxPerPlay {
		return Rule{}, InvalidError{"invalid_per_play"}
	}
	if rule.EveryHours < 0 || rule.EveryHours > MaxEveryHours {
		return Rule{}, InvalidError{"invalid_every_hours"}
	}
	return rule, nil
}
