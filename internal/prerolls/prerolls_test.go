package prerolls

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

func id(n byte) accounts.ID { return accounts.ID{15: n} }

// A rule plays for a play only when each of its conditions holds, and
// tells every one that does not.
func TestARuleTellsWhyItDoesNotPlay(t *testing.T) {
	t.Parallel()
	family := id(9)
	member := accounts.User{ID: id(1), GroupID: &family}
	other := accounts.User{ID: id(2)}
	clips := []Clip{{ID: id(20)}}
	movie := Title{Genres: []string{"Drama", "Crime"}, Rating: "PG-13"}
	episode := Title{Episode: true, Genres: []string{"Animation"}, Rating: "TV-Y"}
	december := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	january := time.Date(2027, 1, 3, 20, 0, 0, 0, time.UTC)
	june := time.Date(2026, 6, 1, 20, 0, 0, 0, time.UTC)
	all := Rule{Enabled: true, Before: BeforeBoth, PerPlay: 1}
	tests := []struct {
		name  string
		rule  func(Rule) Rule
		user  accounts.User
		title Title
		at    time.Time
		clips []Clip
		want  []string
	}{
		{"every play", func(r Rule) Rule { return r }, other, movie, june, clips, nil},
		{"off", func(r Rule) Rule { r.Enabled = false; return r }, other, movie, june, clips, []string{ReasonOff}},
		{"movies before an episode", func(r Rule) Rule { r.Before = BeforeMovies; return r }, other, episode, june, clips, []string{ReasonKind}},
		{"episodes before a movie", func(r Rule) Rule { r.Before = BeforeEpisodes; return r }, other, movie, june, clips, []string{ReasonKind}},
		{"a genre in another case", func(r Rule) Rule { r.Genres = []string{"crime"}; return r }, other, movie, june, clips, nil},
		{"another genre", func(r Rule) Rule { r.Genres = []string{"Comedy"}; return r }, other, movie, june, clips, []string{ReasonGenre}},
		{"a rating", func(r Rule) Rule { r.Ratings = []string{"G", "pg-13"}; return r }, other, movie, june, clips, nil},
		{"another rating", func(r Rule) Rule { r.Ratings = []string{"R"}; return r }, other, movie, june, clips, []string{ReasonRating}},
		{"a title without a rating", func(r Rule) Rule { r.Ratings = []string{"R"}; return r }, other, Title{}, june, clips, []string{ReasonRating}},
		{"within the days", func(r Rule) Rule { r.From, r.To = 1201, 1231; return r }, other, movie, december, clips, nil},
		{"past the days", func(r Rule) Rule { r.From, r.To = 1201, 1231; return r }, other, movie, january, clips, []string{ReasonDate}},
		{"days over the new year", func(r Rule) Rule { r.From, r.To = 1215, 106; return r }, other, movie, january, clips, nil},
		{"outside days over the new year", func(r Rule) Rule { r.From, r.To = 1215, 106; return r }, other, movie, june, clips, []string{ReasonDate}},
		{"one of its users", func(r Rule) Rule { r.Users = []accounts.ID{member.ID}; return r }, member, movie, june, clips, nil},
		{"one of its groups", func(r Rule) Rule { r.Groups = []accounts.ID{family}; return r }, member, movie, june, clips, nil},
		{"someone else", func(r Rule) Rule { r.Users, r.Groups = []accounts.ID{member.ID}, []accounts.ID{family}; return r }, other, movie, june, clips,
			[]string{ReasonAudience}},
		{"no clip with a file", func(r Rule) Rule { return r }, other, movie, june, nil, []string{ReasonNoClips}},
		{"several reasons", func(r Rule) Rule { r.Enabled, r.Before, r.Genres = false, BeforeMovies, []string{"Comedy"}; return r }, other, episode, june,
			clips, []string{ReasonOff, ReasonKind, ReasonGenre}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, next := judge(test.rule(all), len(test.clips) != 0, test.user, test.title, test.at, nil)
			if !slices.Equal(got, test.want) || next != nil {
				t.Errorf("reasons %v, next %v; want %v", got, next, test.want)
			}
		})
	}
}

// A rule that waits plays again for a user once its hours passed since it
// last played for them; one of every play never waits.
func TestARuleWaitsItsHoursForAUser(t *testing.T) {
	t.Parallel()
	user := accounts.User{ID: id(1)}
	clips := []Clip{{ID: id(20)}}
	at := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	last := &played{at: at}
	rule := Rule{Enabled: true, Before: BeforeBoth, PerPlay: 1, EveryHours: 24}
	reasons, next := judge(rule, len(clips) != 0, user, Title{}, at.Add(23*time.Hour), last)
	if !slices.Equal(reasons, []string{ReasonWaiting}) || next == nil || !next.Equal(at.Add(24*time.Hour)) {
		t.Errorf("a day later but an hour: %v %v", reasons, next)
	}
	if reasons, next = judge(rule, len(clips) != 0, user, Title{}, at.Add(24*time.Hour), last); reasons != nil || next != nil {
		t.Errorf("a day later: %v %v", reasons, next)
	}
	rule.EveryHours = 0
	if reasons, _ = judge(rule, len(clips) != 0, user, Title{}, at.Add(time.Minute), last); reasons != nil {
		t.Errorf("every play: %v", reasons)
	}
}

// Clips in turn go on from where the last play stopped, round the list;
// shuffled clips are as many as asked, all different, of the rule's.
func TestClipsPlayInTurnOrShuffled(t *testing.T) {
	t.Parallel()
	clips := []Clip{{ID: id(1)}, {ID: id(2)}, {ID: id(3)}}
	ids := func(picked []Clip) []byte {
		var got []byte
		for _, c := range picked {
			got = append(got, c.ID[15])
		}
		return got
	}
	picked, next := pick(clips, 2, false, 0, nil)
	if !slices.Equal(ids(picked), []byte{1, 2}) || next != 2 {
		t.Errorf("first play: %v next %d", ids(picked), next)
	}
	picked, next = pick(clips, 2, false, next, nil)
	if !slices.Equal(ids(picked), []byte{3, 1}) || next != 1 {
		t.Errorf("second play: %v next %d", ids(picked), next)
	}
	// A rule that lost clips since goes on within those it has.
	picked, next = pick(clips[:2], 1, false, 5, nil)
	if !slices.Equal(ids(picked), []byte{2}) || next != 0 {
		t.Errorf("after clips went: %v next %d", ids(picked), next)
	}
	// More than it has plays each once.
	if picked, _ = pick(clips[:2], 3, false, 0, nil); len(picked) != 2 {
		t.Errorf("more than it has: %v", ids(picked))
	}
	last := func(n int) int { return n - 1 }
	picked, next = pick(clips, 2, true, 4, last)
	if !slices.Equal(ids(picked), []byte{3, 1}) || next != 4 {
		t.Errorf("shuffled: %v next %d", ids(picked), next)
	}
	if picked, _ = pick(clips, 3, true, 0, last); !slices.Equal(slices.Sorted(slices.Values(ids(picked))), []byte{1, 2, 3}) {
		t.Errorf("all shuffled: %v", ids(picked))
	}
	if !slices.Equal(ids(clips), []byte{1, 2, 3}) {
		t.Error("shuffling changed the rule's order")
	}
}

// A rule is saved with its name trimmed and its lists without repeats, or
// refused for what is wrong with it.
func TestRulesAreCheckedBeforeTheyAreSaved(t *testing.T) {
	t.Parallel()
	valid := Rule{Name: "  Holidays ", Before: BeforeMovies, Genres: []string{"Drama", " drama", "Crime"}, Ratings: []string{}, From: 229, To: 301,
		Users: []accounts.ID{id(1), id(1)}, Groups: []accounts.ID{}, Clips: []accounts.ID{id(3), id(4), id(3)}, PerPlay: 3, EveryHours: MaxEveryHours}
	rule, err := checked(valid)
	if err != nil || rule.Name != "Holidays" || !slices.Equal(rule.Genres, []string{"Drama", "Crime"}) || len(rule.Users) != 1 ||
		!slices.Equal(rule.Clips, []accounts.ID{id(3), id(4)}) {
		t.Fatalf("checked: %+v %v", rule, err)
	}
	tests := []struct {
		code   string
		change func(*Rule)
	}{
		{"invalid_name", func(r *Rule) { r.Name = " " }},
		{"invalid_name", func(r *Rule) { r.Name = "tab\there" }},
		{"invalid_before", func(r *Rule) { r.Before = "trailers" }},
		{"invalid_genres", func(r *Rule) { r.Genres = []string{""} }},
		{"invalid_ratings", func(r *Rule) { r.Ratings = make([]string, maxList+1) }},
		{"invalid_days", func(r *Rule) { r.From, r.To = 1201, 0 }},
		{"invalid_days", func(r *Rule) { r.From, r.To = 230, 301 }},
		{"invalid_days", func(r *Rule) { r.From, r.To = 1301, 1302 }},
		{"invalid_audience", func(r *Rule) { r.Users = make([]accounts.ID, maxList+1) }},
		{"invalid_clips", func(r *Rule) { r.Clips = nil }},
		{"invalid_per_play", func(r *Rule) { r.PerPlay = 0 }},
		{"invalid_per_play", func(r *Rule) { r.PerPlay = MaxPerPlay + 1 }},
		{"invalid_every_hours", func(r *Rule) { r.EveryHours = -1 }},
		{"invalid_every_hours", func(r *Rule) { r.EveryHours = MaxEveryHours + 1 }},
	}
	for _, test := range tests {
		rule := valid
		test.change(&rule)
		var invalid InvalidError
		if _, err := checked(rule); !errors.As(err, &invalid) || invalid.Code != test.code {
			t.Errorf("%+v: %v, want %s", rule, err, test.code)
		}
	}
}
