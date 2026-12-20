package prerolls

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

func TestListingRulesCannotChangeWhoSeesAClip(t *testing.T) {
	t.Parallel()
	s := New(Config{})
	s.kept = &snapshot{
		clips: map[accounts.ID]Clip{id(2): {ID: id(2)}, id(3): {ID: id(3), Missing: true}},
		rules: []Rule{{ID: id(1), Enabled: true, Before: BeforeBoth, PerPlay: 1, Clips: []accounts.ID{id(3), id(2)},
			Users: []accounts.ID{id(4)}, Groups: []accounts.ID{id(5)}, Genres: []string{"Drama"}, Ratings: []string{"G"}}},
	}
	rules, err := s.Rules(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rules[0].Clips[1], rules[0].Users[0], rules[0].Groups[0] = id(6), id(7), id(8)
	rules[0].Genres[0], rules[0].Ratings[0] = "Action", "R"
	title := Title{Genres: []string{"Drama"}, Rating: "G"}
	for _, viewer := range []accounts.User{{ID: id(4)}, {ID: id(9), GroupID: new(id(5))}} {
		got, _ := s.decide(s.kept, nil, Choice{}, viewer, title, time.Now())
		if len(got.Clips) != 1 || got.Clips[0].ID != id(2) {
			t.Errorf("the original rule changed: %+v", got)
		}
	}
}

func BenchmarkPrerollChoice(b *testing.B) {
	for _, size := range []struct{ rules, clips int }{{1, 1}, {20, 20}, {MaxRules, MaxClips}} {
		b.Run(fmt.Sprintf("%dx%d", size.rules, size.clips), func(b *testing.B) {
			s := New(Config{})
			now := time.Now()
			kept := &snapshot{clips: map[accounts.ID]Clip{}}
			var clips []accounts.ID
			for i := range size.clips {
				key := id(byte(i + 1))
				kept.clips[key] = Clip{ID: key, Missing: i%5 == 4}
				clips = append(clips, key)
			}
			for i := range size.rules {
				kept.rules = append(kept.rules, Rule{ID: id(byte(i + 1)), Enabled: true, Before: BeforeBoth, Clips: clips, PerPlay: 1})
			}
			for b.Loop() {
				got, _ := s.decide(kept, nil, Choice{}, accounts.User{}, Title{}, now)
				if len(got.Verdicts) != size.rules || len(got.Clips) != 1 || got.Clips[0].ID != clips[0] {
					b.Fatal(got)
				}
			}
		})
	}
}

// fakeProbe reads the length a test clip's text gives, "video 12s", and
// refuses any other file as no video.
func fakeProbe(_ context.Context, path string) (time.Duration, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	length, ok := strings.CutPrefix(string(data), "video ")
	if !ok {
		return 0, errors.New("no video track")
	}
	return time.ParseDuration(length)
}

type testStore struct {
	*Store
	accounts *accounts.Store
	folder   string
	now      time.Time
	optional bool
}

func newTestStore(t *testing.T) *testStore {
	t.Helper()
	pool := migrated.New(t)
	users, err := accounts.Open(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s := &testStore{accounts: users, folder: filepath.Join(t.TempDir(), "prerolls"), optional: true,
		now: time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)}
	s.Store = New(Config{DB: pool, Folder: s.folder, Probe: fakeProbe, Now: func() time.Time { return s.now },
		Settings: func() accounts.Settings { return accounts.Settings{PrerollsOptional: s.optional} },
		Random:   func(n int) int { return n - 1 }})
	return s
}

func (s *testStore) user(t *testing.T, name string) accounts.User {
	t.Helper()
	user, err := s.accounts.CreateUser(t.Context(), accounts.NewUser{Name: name, Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func (s *testStore) clip(t *testing.T, name string) Clip {
	t.Helper()
	clip, err := s.AddClip(t.Context(), name, name+".mp4", strings.NewReader("video 12s"))
	if err != nil {
		t.Fatal(err)
	}
	return clip
}

func (s *testStore) rule(t *testing.T, rule Rule) Rule {
	t.Helper()
	rule, err := s.CreateRule(t.Context(), rule)
	if err != nil {
		t.Fatal(err)
	}
	return rule
}

func names(clips []Clip) []string {
	var got []string
	for _, c := range clips {
		got = append(got, c.Name)
	}
	return got
}

// An upload that ffprobe reads as a video is kept, its length read and
// its name given or taken from its file; another, or a file of another
// kind, is refused and leaves nothing behind.
func TestUploadedClipsAreKeptOnlyWhenTheyAreVideos(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	clip, err := s.AddClip(ctx, "", `C:\Clips\Winter lights.MKV`, strings.NewReader("video 12.5s"))
	if err != nil || clip.Name != "Winter lights" || clip.Runtime != 12500*time.Millisecond || clip.Size != int64(len("video 12.5s")) ||
		clip.File != clip.ID.String()+".mkv" {
		t.Fatalf("added: %+v %v", clip, err)
	}
	if data, err := os.ReadFile(s.Path(clip)); err != nil || string(data) != "video 12.5s" {
		t.Errorf("file: %q %v", data, err)
	}
	if _, err := s.AddClip(ctx, "Notes", "notes.mp4", strings.NewReader("plain text")); !errors.Is(err, ErrNotVideo) {
		t.Errorf("a file that is no video: %v", err)
	}
	if _, err := s.AddClip(ctx, "Empty", "empty.mp4", strings.NewReader("")); !errors.Is(err, ErrNotVideo) {
		t.Errorf("an empty file: %v", err)
	}
	if _, err := s.AddClip(ctx, "Picture", "picture.png", strings.NewReader("video 3s")); !errors.Is(err, ErrUnsupportedFile) {
		t.Errorf("a picture: %v", err)
	}
	var invalid InvalidError
	if _, err := s.AddClip(ctx, strings.Repeat("n", MaxNameLength+1), "long.mp4", strings.NewReader("video 3s")); !errors.As(err, &invalid) {
		t.Errorf("a name too long: %v", err)
	}
	entries, _ := os.ReadDir(s.folder)
	if len(entries) != 1 || entries[0].Name() != clip.File {
		t.Errorf("files left: %v", entries)
	}
	clips, err := s.Clips(ctx)
	if err != nil || !slices.Equal(names(clips), []string{"Winter lights"}) {
		t.Errorf("clips: %v %v", names(clips), err)
	}
	if renamed, err := s.RenameClip(ctx, clip.ID, " Snow "); err != nil || renamed.Name != "Snow" {
		t.Errorf("renamed: %+v %v", renamed, err)
	}
	if _, err := s.RenameClip(ctx, id(1), "Other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("renaming no clip: %v", err)
	}

	// What an upload cut short left goes as the server starts.
	if err := os.WriteFile(filepath.Join(s.folder, "upload-1.part"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Clean(); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(s.folder); len(entries) != 1 {
		t.Errorf("files after cleaning: %v", entries)
	}

	// A file's name gives the clip a name it may hold: plain spaces, no
	// control characters, 100 characters at most.
	for file, want := range map[string]string{
		"Screen Recording 2026-12-03 at 5.42.10\u202fPM.mov": "Screen Recording 2026-12-03 at 5.42.10 PM",
		"Winter\u00a0: family\u200b.mp4":                     "Winter : family",
		strings.Repeat("Snow ", 25) + ".mp4":                 strings.TrimSpace(strings.Repeat("Snow ", 20)),
	} {
		if clip, err := s.AddClip(ctx, "", file, strings.NewReader("video 3s")); err != nil || clip.Name != want {
			t.Errorf("named after %q: %q %v", file, clip.Name, err)
		}
	}
}

// The first rule in order that plays gives its clips; one that waits for
// the user leaves the play to the next, until its hours passed. Clips in
// turn go on from one play to the next, for each user; a test moves
// nothing.
func TestTheFirstRuleThatPlaysGivesItsClips(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	member, other := s.user(t, "member"), s.user(t, "other")
	logo, snow, stars, bells := s.clip(t, "Logo"), s.clip(t, "Snow"), s.clip(t, "Stars"), s.clip(t, "Bells")
	holidays := s.rule(t, Rule{Name: "Holidays", Enabled: true, Before: BeforeMovies, From: 1201, To: 106,
		Clips: []accounts.ID{snow.ID, stars.ID, bells.ID}, PerPlay: 2, EveryHours: 6})
	always := s.rule(t, Rule{Name: "Always", Enabled: true, Before: BeforeBoth, Clips: []accounts.ID{logo.ID}, PerPlay: 1})
	movie := Title{Genres: []string{"Drama"}}

	play := func(user accounts.User, title Title) Choice {
		t.Helper()
		choice, err := s.Play(ctx, user, title)
		if err != nil {
			t.Fatal(err)
		}
		return choice
	}
	choice := play(member, movie)
	if choice.Rule == nil || *choice.Rule != holidays.ID || !slices.Equal(names(choice.Clips), []string{"Snow", "Stars"}) {
		t.Fatalf("first play: %+v", choice)
	}
	if len(choice.Verdicts) != 2 || len(choice.Verdicts[0].Reasons) != 0 || !slices.Equal(choice.Verdicts[1].Reasons, []string{ReasonEarlier}) {
		t.Errorf("verdicts: %+v", choice.Verdicts)
	}
	// An episode is none of the holidays' titles.
	if choice := play(member, Title{Episode: true}); choice.Rule == nil || *choice.Rule != always.ID {
		t.Errorf("an episode: %+v", choice)
	}
	// An hour later, the holidays wait for the member: the next rule plays.
	s.now = s.now.Add(time.Hour)
	choice = play(member, movie)
	if choice.Rule == nil || *choice.Rule != always.ID || !slices.Equal(names(choice.Clips), []string{"Logo"}) {
		t.Errorf("an hour later: %+v", choice)
	}
	if next := choice.Verdicts[0].NextAt; !slices.Equal(choice.Verdicts[0].Reasons, []string{ReasonWaiting}) || next == nil ||
		!next.Equal(time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)) {
		t.Errorf("the holidays' verdict: %+v", choice.Verdicts[0])
	}
	// The other user is not waited for, and starts the clips from the first.
	if choice := play(other, movie); !slices.Equal(names(choice.Clips), []string{"Snow", "Stars"}) {
		t.Errorf("another user: %+v", choice)
	}
	// A test of the member's next play past the wait tells the clips in
	// turn, and moves nothing.
	later := s.now.Add(6 * time.Hour)
	for range 2 {
		test, err := s.Test(ctx, member, movie, later)
		if err != nil || test.Rule == nil || *test.Rule != holidays.ID || !slices.Equal(names(test.Clips), []string{"Bells", "Snow"}) {
			t.Fatalf("test: %+v %v", test, err)
		}
	}
	s.now = later
	if choice := play(member, movie); !slices.Equal(names(choice.Clips), []string{"Bells", "Snow"}) {
		t.Errorf("past the wait: %+v", choice)
	}
	// Past the holidays, only the other rule plays.
	if test, err := s.Test(ctx, member, movie, time.Date(2027, 2, 1, 20, 0, 0, 0, time.UTC)); err != nil || test.Rule == nil ||
		*test.Rule != always.ID || !slices.Contains(test.Verdicts[0].Reasons, ReasonDate) {
		t.Errorf("in February: %+v %v", test, err)
	}

	// Put first, the rule of every play wins every play.
	if err := s.OrderRules(ctx, []accounts.ID{always.ID, holidays.ID}); err != nil {
		t.Fatal(err)
	}
	s.now = s.now.Add(24 * time.Hour)
	if choice := play(member, movie); choice.Rule == nil || *choice.Rule != always.ID {
		t.Errorf("reordered: %+v", choice)
	}
	for _, order := range [][]accounts.ID{{always.ID}, {always.ID, always.ID}, {always.ID, id(7)}} {
		if err := s.OrderRules(ctx, order); !errors.Is(err, ErrInvalidOrder) {
			t.Errorf("order %v: %v", order, err)
		}
	}

	// A clip deleted leaves its rules and its file goes; a rule whose
	// clips all went plays nothing.
	if err := s.DeleteClip(ctx, logo.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path(logo)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the deleted clip's file: %v", err)
	}
	rules, err := s.Rules(ctx)
	if err != nil || len(rules) != 2 || len(rules[0].Clips) != 0 {
		t.Fatalf("rules: %+v %v", rules, err)
	}
	if choice := play(member, movie); choice.Rule == nil || *choice.Rule != holidays.ID ||
		!slices.Equal(choice.Verdicts[0].Reasons, []string{ReasonNoClips}) {
		t.Errorf("without the logo: %+v", choice)
	}
	// A clip whose file is missing, as after a restore elsewhere, plays
	// nowhere.
	for _, clip := range []Clip{snow, stars, bells} {
		if err := os.Remove(s.Path(clip)); err != nil {
			t.Fatal(err)
		}
	}
	s.changed()
	clips, _ := s.Clips(ctx)
	if len(clips) != 3 || !clips[0].Missing {
		t.Errorf("clips without files: %+v", clips)
	}
	if choice := play(member, movie); choice.Rule != nil {
		t.Errorf("without files: %+v", choice)
	}
}

// Two plays of a user at once wait for one another: a rule of once a day
// gives its clips to one of them only.
func TestPlaysOfAUserAtOnceWaitForOneAnother(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	logo := s.clip(t, "Logo")
	s.rule(t, Rule{Name: "Daily", Enabled: true, Before: BeforeBoth, Clips: []accounts.ID{logo.ID}, PerPlay: 1, EveryHours: 24})
	users := make([]accounts.User, 40)
	for i := range users {
		users[i] = s.user(t, fmt.Sprintf("member%d", i))
	}
	var wg sync.WaitGroup
	given := make([]atomic.Int32, len(users))
	for i, user := range users {
		for range 2 {
			wg.Go(func() {
				choice, err := s.Play(ctx, user, Title{})
				if err != nil {
					t.Error(err)
				}
				if choice.Rule != nil {
					given[i].Add(1)
				}
			})
		}
	}
	wg.Wait()
	for i := range given {
		if n := given[i].Load(); n != 1 {
			t.Errorf("user %d got the clips %d times", i, n)
		}
	}
}

// A user who turned pre-rolls off gets none, while the server lets users
// choose; nothing of their plays is kept. Once it does not, they get them.
func TestUsersMayTurnPrerollsOffWhenTheServerLetsThem(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	member := s.user(t, "member")
	member, err := s.accounts.UpdateUser(ctx, member.ID, accounts.UserChanges{PrerollsOff: new(true)}, nil)
	if err != nil || !member.PrerollsOff {
		t.Fatalf("turned off: %+v %v", member, err)
	}
	logo := s.clip(t, "Logo")
	rule := s.rule(t, Rule{Name: "Always", Enabled: true, Before: BeforeBoth, Clips: []accounts.ID{logo.ID}, PerPlay: 1, EveryHours: 1})
	choice, err := s.Play(ctx, member, Title{})
	if err != nil || !choice.OptedOut || choice.Rule != nil || len(choice.Clips) != 0 {
		t.Fatalf("turned off: %+v %v", choice, err)
	}
	// A test tells what would play, had they not.
	test, err := s.Test(ctx, member, Title{}, s.now)
	if err != nil || !test.OptedOut || len(test.Clips) != 0 || len(test.Verdicts) != 1 || len(test.Verdicts[0].Reasons) != 0 {
		t.Errorf("test: %+v %v", test, err)
	}
	s.optional = false
	if choice, err := s.Play(ctx, member, Title{}); err != nil || choice.OptedOut || choice.Rule == nil || *choice.Rule != rule.ID {
		t.Errorf("once the server does not let users choose: %+v %v", choice, err)
	}
	// That play was kept, and the rule waits for them.
	if choice, err := s.Play(ctx, member, Title{}); err != nil || choice.Rule != nil {
		t.Errorf("right after: %+v %v", choice, err)
	}
}

// A rule naming a clip that is none of the server's is refused, and so is
// a rule past the bound.
func TestRulesNameClipsOfTheServer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	logo := s.clip(t, "Logo")
	var invalid InvalidError
	if _, err := s.CreateRule(ctx, Rule{Name: "Other", Before: BeforeBoth, Clips: []accounts.ID{logo.ID, id(5)}, PerPlay: 1}); !errors.As(err, &invalid) ||
		invalid.Code != "invalid_clips" {
		t.Errorf("an unknown clip: %v", err)
	}
	if rules, _ := s.Rules(ctx); len(rules) != 0 {
		t.Errorf("rules kept: %+v", rules)
	}
	rule := s.rule(t, Rule{Name: "First", Before: BeforeBoth, Clips: []accounts.ID{logo.ID}, PerPlay: 1})
	rule.Name, rule.Genres, rule.Users, rule.From, rule.To = "Renamed", []string{"Drama"}, []accounts.ID{id(3)}, 1224, 1226
	if updated, err := s.UpdateRule(ctx, rule); err != nil || updated.Name != "Renamed" {
		t.Fatalf("updated: %+v %v", updated, err)
	}
	rules, err := s.Rules(ctx)
	if err != nil || len(rules) != 1 || rules[0].Name != "Renamed" || rules[0].Enabled || !slices.Equal(rules[0].Genres, []string{"Drama"}) ||
		rules[0].From != 1224 || rules[0].To != 1226 || !slices.Equal(rules[0].Users, []accounts.ID{id(3)}) {
		t.Errorf("read back: %+v %v", rules, err)
	}
	rule.ID = id(9)
	if _, err := s.UpdateRule(ctx, rule); !errors.Is(err, ErrNotFound) {
		t.Errorf("updating no rule: %v", err)
	}
	if err := s.DeleteRule(ctx, id(9)); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting no rule: %v", err)
	}
	for range MaxRules - 1 {
		s.rule(t, Rule{Name: "More", Before: BeforeBoth, Clips: []accounts.ID{logo.ID}, PerPlay: 1})
	}
	if _, err := s.CreateRule(ctx, Rule{Name: "One more", Before: BeforeBoth, Clips: []accounts.ID{logo.ID}, PerPlay: 1}); !errors.Is(err, ErrTooManyRules) {
		t.Errorf("past the bound: %v", err)
	}
}
