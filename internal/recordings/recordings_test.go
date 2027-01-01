package recordings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// guide answers the programmes it holds, and the streams it holds for any
// channel.
type guide struct {
	programs []library.Item
	versions []library.Version
}

func (g *guide) Programs(context.Context, accounts.User, time.Time, time.Time) ([]library.Item, error) {
	return g.programs, nil
}

func (g *guide) Versions(context.Context, accounts.User, accounts.ID) ([]library.Version, error) {
	return g.versions, nil
}

// recorder joins parts by concatenating them.
type recorder struct{}

func (recorder) Record(context.Context, accounts.ID, library.Version, string, string) error {
	return nil
}
func (recorder) Failed(accounts.ID) bool { return false }
func (recorder) ForgetFile(accounts.ID)  {}
func (recorder) TallestFirst(_ context.Context, versions []library.Version) []library.Version {
	return versions
}

// reversing is a recorder that tries a channel's streams in the reverse of
// the order given, telling the stream a recording reads first on read; its
// recordings last until stopped.
type reversing struct {
	recorder
	read chan library.Version
}

func (r reversing) Record(ctx context.Context, _ accounts.ID, version library.Version, _, _ string) error {
	select {
	case r.read <- version:
	default:
	}
	<-ctx.Done()
	return ctx.Err()
}

func (reversing) TallestFirst(_ context.Context, versions []library.Version) []library.Version {
	reversed := slices.Clone(versions)
	slices.Reverse(reversed)
	return reversed
}
func (recorder) FinishRecording(_ context.Context, parts []string, path string) error {
	var joined []byte
	for _, part := range parts {
		data, err := os.ReadFile(part)
		if err != nil {
			return err
		}
		joined = append(joined, data...)
	}
	return os.WriteFile(path, joined, 0o600)
}

type fixture struct {
	service *Service
	store   *accounts.Store
	guide   *guide
	user    accounts.User
	dir     string
	// folder is the recordings folder the service is given, f.dir at
	// first; empty turns recording off.
	folder *atomic.Pointer[string]
	// ended are the recordings the service told ended, changed the
	// recordings it told scheduled or cancelled, by the batch it told
	// them in.
	ended   *[]Ended
	changed *[][]Change
}

func newFixture(t testing.TB) fixture {
	t.Helper()
	pool := migrated.New(t)
	store, err := accounts.Open(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	user, err := store.CreateUser(t.Context(), accounts.NewUser{Name: "member", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{store: store, guide: &guide{}, user: user, dir: t.TempDir(), folder: &atomic.Pointer[string]{}, ended: &[]Ended{},
		changed: &[][]Change{}}
	f.folder.Store(&f.dir)
	f.service = New(Config{DB: pool, Folder: func() string { return *f.folder.Load() }, Guide: f.guide, Recorder: recorder{}, Users: store,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ended: func(_ context.Context, e Ended) { *f.ended = append(*f.ended, e) },
		Changed: func(_ context.Context, c []Change) { *f.changed = append(*f.changed, c) }})
	return f
}

func id(t *testing.T, s string) accounts.ID {
	t.Helper()
	parsed, err := accounts.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func program(t *testing.T, programID, name string, channel accounts.ID, start time.Time) library.Item {
	t.Helper()
	end := start.Add(time.Hour)
	return library.Item{ID: id(t, programID), Kind: library.KindProgram, Name: name, StartDate: &start, EndDate: &end,
		Channel: &library.Item{ID: channel, Kind: library.KindChannel}}
}

var (
	channelX = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	channelY = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// A guide refresh checks many airings against the same recorded history.
func BenchmarkSeriesHistory(b *testing.B) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := SeriesTimer{Programme: Programme{Name: "Daily"}, SeriesOptions: SeriesOptions{
		RecordNewOnly: true, RecordAnyChannel: true, RecordAnyTime: true,
	}}
	for _, n := range []int{20, 2000} {
		history := make([]Episode, n)
		for i := range history {
			history[i] = Episode{Season: 1, Episode: i + 1, Title: "Daily"}
		}
		airings := make([]library.Item, 200)
		channel := &library.Item{Kind: library.KindChannel}
		for i := range airings {
			start := now.Add(time.Duration(i) * time.Hour)
			episode := 1 + i%n
			if i%2 == 1 {
				episode += n
			}
			airings[i] = library.Item{Kind: library.KindProgram, Name: st.Name, Channel: channel, EpisodeTitle: "Daily",
				StartDate: &start, EndDate: new(start.Add(time.Hour)), ParentIndexNumber: 1, IndexNumber: episode}
		}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for b.Loop() {
				index := indexEpisodes(history)
				kept := 0
				for i := range airings {
					if matches(st, airings[i], index, now) {
						kept++
					}
				}
				if kept != len(airings)/2 {
					b.Fatal(kept)
				}
			}
		})
	}
}

// A series timer records the programmes of its title, on its channel at
// its time of day, or on any channel, or at any time, as Jellyfin's do.
func TestSeriesTimersMatchProgrammesByTitle(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	x, y := id(t, channelX), id(t, channelY)
	st := SeriesTimer{Programme: Programme{Channel: x, Name: "The Show", Start: time.Date(2026, 10, 4, 20, 0, 0, 0, time.UTC)}}
	cases := []struct {
		name        string
		program     library.Item
		strict, any bool
	}{
		{"same title, channel and time", program(t, "01000000000000000000000000000000", " the show ", x, now.Add(32*time.Hour+5*time.Minute)), true, true},
		{"another channel", program(t, "02000000000000000000000000000000", "The Show", y, now.Add(8*time.Hour)), false, true},
		{"another time", program(t, "03000000000000000000000000000000", "The Show", x, now.Add(3*time.Hour)), false, true},
		{"another title", program(t, "04000000000000000000000000000000", "Another Show", x, now.Add(8*time.Hour)), false, false},
		{"ended", program(t, "05000000000000000000000000000000", "The Show", x, now.Add(-16*time.Hour)), false, false},
	}
	for _, tc := range cases {
		if got := Matches(st, tc.program, nil, now); got != tc.strict {
			t.Errorf("%s: matched %v", tc.name, got)
		}
		loose := st
		loose.RecordAnyChannel, loose.RecordAnyTime = true, true
		if got := Matches(loose, tc.program, nil, now); got != tc.any {
			t.Errorf("%s, any channel and time: matched %v", tc.name, got)
		}
	}
	// Ten minutes from the time of day is too far.
	if Matches(st, program(t, "06000000000000000000000000000000", "The Show", x, now.Add(8*time.Hour+10*time.Minute)), nil, now) {
		t.Error("a programme ten minutes late matched")
	}
}

func TestSeriesTimeOfDaySpansMidnightAndDaylightSaving(t *testing.T) {
	t.Parallel()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 23, 12, 0, 0, 0, paris)
	st := SeriesTimer{Programme: Programme{Channel: id(t, channelX), Name: "Show"}}
	for _, tc := range []struct {
		start, airing time.Time
	}{
		{now.Add(14*time.Hour - 3*time.Minute), now.Add(38*time.Hour + 3*time.Minute)}, // midnight UTC
		{now.Add(12*time.Hour - 3*time.Minute), now.Add(12*time.Hour + 3*time.Minute)}, // midnight local
		{now, now.AddDate(0, 0, 3)}, // the clocks go back on 25 October
	} {
		st.Start = tc.start.UTC()
		p := program(t, "01000000000000000000000000000000", st.Name, st.Channel, tc.airing.UTC())
		if !Matches(st, p, nil, now) {
			t.Errorf("a series at %v missed %v", tc.start, tc.airing)
		}
	}
}

// A series timer records on the days it lists, in the server's time zone;
// none, or all of them, is every day.
func TestSeriesTimersKeepToTheirDays(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("UTC+2", 2*3600)
	// Sunday 4 October 2026, noon in the server's time zone.
	now := time.Date(2026, 10, 4, 12, 0, 0, 0, zone)
	x := id(t, channelX)
	weekdays := []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}
	st := SeriesTimer{Programme: Programme{Channel: x, Name: "The Show"}, SeriesOptions: SeriesOptions{RecordAnyTime: true, Days: weekdays}}
	friday := program(t, "01000000000000000000000000000000", "The Show", x, time.Date(2026, 10, 9, 20, 0, 0, 0, zone))
	saturday := program(t, "02000000000000000000000000000000", "The Show", x, time.Date(2026, 10, 10, 20, 0, 0, 0, zone))
	// Friday 23:30 in UTC, already Saturday in the server's time zone.
	lateFriday := program(t, "03000000000000000000000000000000", "The Show", x, time.Date(2026, 10, 9, 23, 30, 0, 0, time.UTC))
	if !Matches(st, friday, nil, now) || Matches(st, saturday, nil, now) || Matches(st, lateFriday, nil, now) {
		t.Error("a weekdays series timer records on another day, or not on Friday")
	}
	for _, days := range [][]string{nil, Days} {
		st.Days = days
		if !Matches(st, saturday, nil, now) {
			t.Errorf("days %v: Saturday not recorded", days)
		}
	}
}

// A series timer that records new episodes only leaves out repeats: those
// the guide marks previously shown, and, unmarked, those airing an episode
// it recorded, told by its numbers, else its title, else its description.
func TestSeriesTimersRecordNewEpisodesOnly(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	x := id(t, channelX)
	st := SeriesTimer{Programme: Programme{Channel: x, Name: "The Show"}, SeriesOptions: SeriesOptions{RecordAnyTime: true, RecordNewOnly: true}}
	recorded := []Episode{{Season: 1, Episode: 2, Title: "The Second", Description: "Second."}, {Title: "Untold"}, {Description: "Told only."}}
	airing := func(season, episode int, title, overview string, isNew, repeat bool) library.Item {
		p := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
		p.ParentIndexNumber, p.IndexNumber, p.EpisodeTitle, p.Overview, p.New, p.Repeat = season, episode, title, overview, isNew, repeat
		return p
	}
	cases := []struct {
		name    string
		program library.Item
		want    bool
	}{
		{"marked previously shown", airing(9, 9, "", "", false, true), false},
		{"marked new, an episode recorded", airing(1, 2, "", "", true, false), true},
		{"an episode number recorded", airing(1, 2, "Renamed", "", false, false), false},
		{"another episode number, a title recorded", airing(1, 3, "The Second", "Second.", false, false), true},
		{"another season", airing(2, 2, "", "", false, false), true},
		{"no number, a title recorded", airing(0, 0, " untold ", "", false, false), false},
		{"no number, another title, a description recorded", airing(0, 0, "Another", "Second.", false, false), true},
		{"no number nor title, a description recorded", airing(0, 0, "", "Told only.", false, false), false},
		{"nothing to tell it by", airing(0, 0, "", "", false, false), true},
	}
	for _, tc := range cases {
		if got := Matches(st, tc.program, recorded, now); got != tc.want {
			t.Errorf("%s: recorded %v", tc.name, got)
		}
		if got := matches(st, tc.program, indexEpisodes(recorded), now); got != tc.want {
			t.Errorf("%s: indexed history %v", tc.name, got)
		}
	}
	// Recording every episode, a series timer records repeats too.
	st.RecordNewOnly = false
	if !Matches(st, airing(1, 2, "", "", false, true), recorded, now) {
		t.Error("a repeat not recorded without new episodes only")
	}
}

// Series timers make timers from the guide of the user who made them, and
// keep those cancelled by hand cancelled.
func TestSeriesTimersMakeTimersFromTheGuide(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	x, y := id(t, channelX), id(t, channelY)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	f.guide.programs = []library.Item{first,
		program(t, "02000000000000000000000000000000", "The Show", x, now.Add(25*time.Hour)),
		program(t, "03000000000000000000000000000000", "The Show", y, now.Add(49*time.Hour)),
		program(t, "04000000000000000000000000000000", "Another", x, now.Add(2*time.Hour)),
	}
	options := Options{KeepUntil: KeepUntil[0], PrePadding: 30}
	st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), options, SeriesOptions{RecordAnyTime: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	programs := func() []string {
		timers, err := f.service.Timers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var result []string
		for _, timer := range timers {
			if timer.SeriesTimer == nil || *timer.SeriesTimer != st.ID || timer.PrePadding != 30 || timer.Manual != (timer.Status == StatusCancelled) {
				t.Errorf("a series timer's timer: %+v", timer)
			}
			result = append(result, timer.Program.String()[:2]+string(timer.Status[0]))
		}
		return result
	}
	if got := programs(); !slices.Equal(got, []string{"01N", "02N"}) {
		t.Errorf("timers on the series' channel: %v", got)
	}
	if err := f.service.UpdateSeriesTimer(ctx, st.ID, options, SeriesOptions{RecordAnyTime: true, RecordAnyChannel: true}); err != nil {
		t.Fatal(err)
	}
	if got := programs(); !slices.Equal(got, []string{"01N", "02N", "03N"}) {
		t.Errorf("timers on any channel: %v", got)
	}
	timers, _ := f.service.Timers(ctx)
	if _, err := f.service.CancelTimer(ctx, timers[1].ID); err != nil {
		t.Fatal(err)
	}
	f.service.RefreshSeriesTimers(ctx)
	timers, _ = f.service.Timers(ctx)
	if len(timers) != 3 || timers[1].Status != StatusCancelled {
		t.Errorf("a timer of the series cancelled by hand, after a refresh: %+v", timers)
	}
	// No longer recording any channel, the timer it made there goes.
	if err := f.service.UpdateSeriesTimer(ctx, st.ID, options, SeriesOptions{RecordAnyTime: true}); err != nil {
		t.Fatal(err)
	}
	if got := len(programs()); got != 2 {
		t.Errorf("timers once on its channel again: %d", got)
	}
	// Recording the cancelled episode by hand keeps its link to the
	// series, with the settings the caller chose for this airing.
	manual := Options{PrePadding: 60, PostPadding: 300, Priority: 4, KeepUntil: "UntilWatched"}
	rescheduled, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(f.guide.programs[1]), manual)
	if err != nil || rescheduled.ID != timers[1].ID || !rescheduled.Manual || rescheduled.Status != StatusNew ||
		rescheduled.SeriesTimer == nil || *rescheduled.SeriesTimer != st.ID || rescheduled.Options != manual ||
		!rescheduled.From().Equal(rescheduled.Start.Add(-time.Minute)) || !rescheduled.Until().Equal(rescheduled.End.Add(5*time.Minute)) {
		t.Fatalf("rescheduled episode: %+v %v", rescheduled, err)
	}
}

// A guide can keep a programme identifier when it corrects the airtime
// and description. A new request must also record under its maker's
// account, independently of the series timer that cancelled the airing.
func TestRescheduledTimerUsesCurrentGuideAndAccount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	start := time.Now().UTC().Truncate(time.Minute).Add(time.Hour)
	item := program(t, "01000000000000000000000000000000", "News", id(t, channelX), start)
	f.guide.programs = []library.Item{item}
	options := Options{KeepUntil: KeepUntil[0]}
	series, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(item), options, SeriesOptions{RecordAnyTime: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	timers, err := f.service.ProgramTimers(ctx, []accounts.ID{item.ID})
	if err != nil || len(timers) != 1 {
		t.Fatal(timers, err)
	}
	if cancelled, err := f.service.CancelTimer(ctx, timers[item.ID].ID); err != nil || !cancelled {
		t.Fatal(cancelled, err)
	}
	viewer, err := f.store.CreateUser(ctx, accounts.NewUser{Name: "viewer", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	updated := ProgrammeOf(item)
	updated.Start, updated.End = start.Add(15*time.Minute), start.Add(90*time.Minute)
	updated.Name, updated.EpisodeTitle, updated.Genres, updated.Rating = "Late News", "Results", []string{"Sports"}, "PG"
	rescheduled, err := f.service.CreateTimer(ctx, viewer.ID, updated, options)
	if err != nil || rescheduled.User != viewer.ID || rescheduled.SeriesTimer != nil ||
		!rescheduled.Start.Equal(updated.Start) || !rescheduled.End.Equal(updated.End) || rescheduled.Name != updated.Name ||
		rescheduled.EpisodeTitle != updated.EpisodeTitle || rescheduled.Rating != updated.Rating || !slices.Equal(rescheduled.Genres, updated.Genres) {
		t.Fatalf("new timer: %+v %v", rescheduled, err)
	}
	if err := f.service.CancelSeriesTimer(ctx, series.ID, nil); err != nil {
		t.Fatal(err)
	}
	if kept, err := f.service.Timer(ctx, rescheduled.ID); err != nil || kept.User != viewer.ID || kept.Status != StatusNew {
		t.Errorf("timer after the original series was cancelled: %+v %v", kept, err)
	}
}

// A recording a restart interrupted is kept, partial, and its timer
// records the rest of the programme; one that wrote nothing is dropped.
func TestRestartKeepsInterruptedRecordingsAsPartial(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now()
	airing := program(t, "01000000000000000000000000000000", "Airing", id(t, channelX), now.Add(-30*time.Minute))
	ended := program(t, "02000000000000000000000000000000", "Ended", id(t, channelX), now.Add(-3*time.Hour))
	var recorded []Recording
	for _, p := range []library.Item{airing, ended} {
		timer, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(p), Options{KeepUntil: KeepUntil[0]})
		if err != nil {
			t.Fatal(err)
		}
		var r Recording
		if err := f.service.db.QueryRow(ctx, `INSERT INTO live_recordings (timer_id, user_id, channel_id, program_id, name, start_at, end_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, timer.ID, f.user.ID, timer.Channel, timer.Program, timer.Name, timer.Start, timer.End).
			Scan(&r.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.db.Exec(ctx, "UPDATE live_timers SET status = 'InProgress' WHERE id = $1", timer.ID); err != nil {
			t.Fatal(err)
		}
		recorded = append(recorded, r)
	}
	// The airing programme's recording wrote two parts before the restart.
	for n, data := range []string{"first ", "second"} {
		if err := os.WriteFile(partPath(f.dir, recorded[0].ID, n), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.service.Recover(ctx)

	kept, err := f.service.Recording(ctx, recorded[0].ID)
	if err != nil || kept.InProgress() || !kept.Partial || kept.Size != int64(len("first second")) {
		t.Fatalf("an interrupted recording: %+v %v", kept, err)
	}
	if data, err := os.ReadFile(f.service.Path(kept)); err != nil || string(data) != "first second" {
		t.Errorf("its file: %q %v", data, err)
	}
	if files, _ := filepath.Glob(filepath.Join(f.dir, "*.ts")); len(files) != 0 {
		t.Errorf("parts left: %v", files)
	}
	if _, err := f.service.Recording(ctx, recorded[1].ID); err != ErrNotFound {
		t.Errorf("a recording that wrote nothing: %v", err)
	}
	// Both are told ended, for notifications: the one that wrote nothing
	// as failed, with whose and which programme each was.
	told := map[string]Ended{}
	for _, e := range *f.ended {
		told[e.Name] = e
	}
	if e := told["Airing"]; len(*f.ended) != 2 || e.Recording != recorded[0].ID || e.Failed || !e.Partial || e.User == nil || *e.User != f.user.ID ||
		e.Channel != id(t, channelX) || !e.Start.Equal(airing.StartDate.Truncate(time.Microsecond)) {
		t.Errorf("ended: %+v", *f.ended)
	}
	if e := told["Ended"]; e.Recording != recorded[1].ID || !e.Failed || e.User == nil || *e.User != f.user.ID {
		t.Errorf("failed: %+v", e)
	}
	timers, err := f.service.Timers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]Status{}
	for _, timer := range timers {
		statuses[timer.Name] = timer.Status
	}
	// The programme still airing is recorded again; the one that ended is
	// done.
	if len(statuses) != 1 || statuses["Airing"] != StatusNew {
		t.Errorf("timers after the restart: %v", statuses)
	}
}

// Recordings older than the settings keep them go, with their files; none
// go while the settings keep them forever.
func TestOldRecordingsAreSwept(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now()
	var ids []accounts.ID
	for _, age := range []int{10, 2} {
		var recording accounts.ID
		file := fmt.Sprintf("rec%d.mkv", age)
		if err := f.service.db.QueryRow(ctx, `INSERT INTO live_recordings (channel_id, name, start_at, end_at, started_at, ended_at, status, file)
			VALUES ($1, 'Old', $2, $2, $2, $2, 'Completed', $3) RETURNING id`, id(t, channelX), now.AddDate(0, 0, -age), file).Scan(&recording); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.dir, file), []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, recording)
	}
	if err := f.service.SweepRecordings(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.service.Recordings(ctx); len(list) != 2 {
		t.Fatalf("recordings kept forever were swept: %+v", list)
	}
	settings := f.store.Settings()
	settings.RecordingRetentionDays = 7
	if _, err := f.store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if err := f.service.SweepRecordings(ctx); err != nil {
		t.Fatal(err)
	}
	list, _ := f.service.Recordings(ctx)
	if len(list) != 1 || list[0].ID != ids[1] {
		t.Errorf("recordings after a sweep: %+v", list)
	}
	if files, _ := filepath.Glob(filepath.Join(f.dir, "*")); len(files) != 1 || filepath.Base(files[0]) != "rec2.mkv" {
		t.Errorf("files after a sweep: %v", files)
	}
}

// A recording still under way does not consume a slot in KeepUpTo.
// A recording made outside this series survives even with the same title.
func TestSeriesTimerKeepsItsLatestCompletedRecording(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now()
	p := Programme{Channel: id(t, channelX), Name: "Show", Start: now, End: now.Add(time.Hour)}
	st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, p, Options{KeepUntil: KeepUntil[0]}, SeriesOptions{KeepUpTo: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	record := func(series *accounts.ID, age time.Duration) accounts.ID {
		t.Helper()
		var rec accounts.ID
		start := now.Add(-age)
		if err := f.service.db.QueryRow(ctx, `INSERT INTO live_recordings (channel_id, series_timer_id, name, start_at, end_at, started_at)
			VALUES ($1, $2, $3, $4, $5, $4) RETURNING id`, p.Channel, series, p.Name, start, start.Add(time.Hour)).Scan(&rec); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(partPath(f.dir, rec, 0), []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
		if age >= time.Hour {
			f.service.finish(ctx, f.dir, rec, now, false, false)
		}
		return rec
	}
	standalone := record(nil, 48*time.Hour)
	old := record(&st.ID, 24*time.Hour)
	active := record(&st.ID, 10*time.Minute)
	last := record(&st.ID, time.Hour)
	list, err := f.service.Recordings(ctx)
	if err != nil || len(list) != 3 || list[0].ID != active || !list[0].InProgress() ||
		list[1].ID != last || list[1].InProgress() || list[2].ID != standalone {
		t.Fatalf("recordings retained: %+v %v", list, err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, old.String()+".mkv")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expired recording file: %v", err)
	}
	for _, file := range []string{partPath(f.dir, active, 0), f.service.Path(list[1]), f.service.Path(list[2])} {
		if data, err := os.ReadFile(file); err != nil || string(data) != "video" {
			t.Errorf("retained recording %s: %q %v", file, data, err)
		}
	}
}

// Recording follows the folder the settings give: off, the service is not
// available, and a timer due does not record; another folder is used at
// once.
func TestRecordingFollowsTheSettingsFolder(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	airing := program(t, "01000000000000000000000000000000", "Airing", id(t, channelX), time.Now().Add(-10*time.Minute))
	timer, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(airing), Options{KeepUntil: KeepUntil[0]})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	f.service.now = func() time.Time { return now }
	padded := program(t, "03000000000000000000000000000000", "Padded", id(t, channelX), now.Add(MaxPadding*time.Second+30*time.Second))
	if _, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(padded), Options{KeepUntil: KeepUntil[0], PrePadding: MaxPadding}); err != nil {
		t.Fatal(err)
	}
	off := ""
	f.folder.Store(&off)
	if f.service.Available() || f.service.Dir() != "" || f.service.Path(Recording{File: "a.mkv"}) != "" {
		t.Errorf("recording is on without a folder: %q", f.service.Dir())
	}
	later := program(t, "02000000000000000000000000000000", "Later", id(t, channelX), time.Now().Add(time.Hour))
	if _, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(later), Options{KeepUntil: KeepUntil[0]}); err != ErrUnavailable {
		t.Errorf("a timer made while recording is off: %v", err)
	}
	if wait := f.service.startDue(ctx); wait != 30*time.Second {
		t.Errorf("wait for a padded recording: %v", wait)
	}
	f.service.mu.Lock()
	started := len(f.service.active)
	f.service.mu.Unlock()
	if started != 0 || !f.service.skipped[timer.ID] {
		t.Errorf("a timer due while recording is off: %d started, skipped %v", started, f.service.skipped)
	}
	other := t.TempDir()
	f.folder.Store(&other)
	if !f.service.Available() || f.service.Dir() != other || f.service.Path(Recording{File: "a.mkv"}) != filepath.Join(other, "a.mkv") {
		t.Errorf("another folder: %q", f.service.Dir())
	}
}

// A timer seen by the scheduler may have been cancelled or changed by
// the time its goroutine starts.
func TestRecordingRechecksItsTimerBeforeStarting(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	p := Programme{Channel: id(t, channelX), Name: "Show", Start: time.Now().Add(5 * time.Minute), End: time.Now().Add(time.Hour)}
	for _, cancel := range []bool{false, true} {
		timer, err := f.service.CreateTimer(ctx, f.user.ID, p, Options{KeepUntil: KeepUntil[0], PrePadding: 600})
		if err != nil {
			t.Fatal(err)
		}
		if cancel {
			_, err = f.service.CancelTimer(ctx, timer.ID)
		} else {
			err = f.service.UpdateTimer(ctx, timer.ID, 0, 0)
		}
		if err != nil {
			t.Fatal(err)
		}
		run, stop := context.WithTimeout(ctx, 3*time.Second)
		f.service.record(run, timer.ID, &active{dir: f.dir})
		stop()
		if list, err := f.service.Recordings(ctx); err != nil || len(list) != 0 || len(*f.ended) != 0 {
			t.Fatalf("cancelled=%t: recordings %+v, ended %+v, %v", cancel, list, *f.ended, err)
		}
	}
}

func BenchmarkRecordingTimerPoll(b *testing.B) {
	f := newFixture(b)
	ctx := b.Context()
	if _, err := f.service.db.Exec(ctx, `INSERT INTO live_timers (user_id, channel_id, name, overview, start_at, end_at)
		SELECT $1, $2, 'Upcoming show', repeat('Description ', 20), now() + n * interval '1 minute', now() + (n+60) * interval '1 minute'
		FROM generate_series(120, 10119) n`, f.user.ID, accounts.ID{1}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if wait := f.service.startDue(ctx); wait != maxWait {
			b.Fatalf("wait = %v", wait)
		}
	}
}

func TestFinishKeepsVideoWhenJoiningAndRenamingFail(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	var recording accounts.ID
	if err := f.service.db.QueryRow(ctx, `INSERT INTO live_recordings (channel_id, name, start_at, end_at)
		VALUES ($1, 'Show', now(), now()) RETURNING id`, id(t, channelX)).Scan(&recording); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".mkv", ".ts"} {
		if err := os.Mkdir(filepath.Join(f.dir, recording.String()+ext), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(partPath(f.dir, recording, 0), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A failed database update must leave the part available to recovery.
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	f.service.finish(stopped, f.dir, recording, time.Now(), false, false)
	if !exists(partPath(f.dir, recording, 0)) || len(*f.ended) != 0 {
		t.Fatal("a failed save lost the part or announced a finished recording")
	}
	f.service.finish(ctx, f.dir, recording, time.Now(), false, false)
	r, err := f.service.Recording(ctx, recording)
	if err != nil || r.InProgress() {
		t.Fatalf("finished recording: %+v %v", r, err)
	}
	if data, err := os.ReadFile(f.service.Path(r)); err != nil || string(data) != "video" || r.Size != 5 {
		t.Fatalf("recording file: %q, size %d, %v", data, r.Size, err)
	}
}

// A recording shows under way together with its timer marked so and the
// file it writes: held while it marks its timer, as a busy runner may
// pause it between its writes, it is not seen yet; once seen, its timer
// is active and its file can be streamed.
func TestRecordingStartsWithItsTimer(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	airing := program(t, "01000000000000000000000000000000", "Airing", id(t, channelX), time.Now().Add(-10*time.Minute))
	timer, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(airing), Options{KeepUntil: KeepUntil[0]})
	if err != nil {
		t.Fatal(err)
	}
	// The timer's row is locked as an update of its status needs, not as
	// the recording's reference to it does: the recorder waits on it once
	// it marks the timer under way.
	hold, err := f.service.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, "SELECT FROM live_timers WHERE id = $1 FOR NO KEY UPDATE", timer.ID); err != nil {
		t.Fatal(err)
	}
	defer f.service.stopAndWait(timer.ID)
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	f.service.start(ctx, timer.ID, f.dir)
	for deadline, waiting := time.Now().Add(30*time.Second), 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the recorder never waited on its timer")
		}
		if err := f.service.db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if seen, err := f.service.Recordings(ctx); err != nil || len(seen) != 0 {
		t.Errorf("a recording seen before its timer is under way: %+v %v", seen, err)
	}

	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var seen []Recording
	for deadline := time.Now().Add(30 * time.Second); len(seen) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no recording started")
		}
		if seen, err = f.service.Recordings(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 1 || !seen[0].InProgress() || seen[0].Timer == nil || *seen[0].Timer != timer.ID {
		t.Fatalf("the recording under way: %+v", seen)
	}
	if marked, err := f.service.Timer(ctx, timer.ID); err != nil || marked.Status != StatusInProgress {
		t.Errorf("its timer: %s %v", marked.Status, err)
	}
	for _, id := range []accounts.ID{timer.ID, seen[0].ID} {
		if active, ok := f.service.Active(id); !ok || active.Recording != seen[0].ID || active.Part != partPath(f.dir, seen[0].ID, 0) {
			t.Errorf("the file it writes, by %s: %+v %v", id, active, ok)
		}
	}
}

// A series timer recording new episodes only remembers those it recorded
// in full, past their recordings, and drops their other airings; an
// episode recorded in part is recorded again.
func TestSeriesTimersSkipEpisodesRecordedInFull(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	x := id(t, channelX)
	airing := func(programID string, episode int, start time.Duration) library.Item {
		p := program(t, programID, "The Show", x, now.Add(start))
		p.ParentIndexNumber, p.IndexNumber = 1, episode
		return p
	}
	first, second := airing("01000000000000000000000000000000", 1, time.Hour), airing("02000000000000000000000000000000", 2, 2*time.Hour)
	f.guide.programs = []library.Item{first, second,
		airing("03000000000000000000000000000000", 1, 25*time.Hour), airing("04000000000000000000000000000000", 2, 26*time.Hour)}
	if _, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), Options{KeepUntil: KeepUntil[0]},
		SeriesOptions{RecordAnyTime: true, RecordNewOnly: true}, nil); err != nil {
		t.Fatal(err)
	}
	scheduled := func() []string {
		timers, err := f.service.Timers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var result []string
		for _, timer := range timers {
			if timer.Status == StatusNew {
				result = append(result, timer.Program.String()[:2])
			}
		}
		return result
	}
	if got := scheduled(); !slices.Equal(got, []string{"01", "02", "03", "04"}) {
		t.Fatalf("timers before any recording: %v", got)
	}
	// record has the programme's timer record it, as the scheduler does,
	// in full or in part.
	record := func(p library.Item, partial bool) accounts.ID {
		t.Helper()
		var recording accounts.ID
		if err := f.service.db.QueryRow(ctx, `WITH started AS (UPDATE live_timers SET status = 'InProgress' WHERE program_id = $1 RETURNING *)
			INSERT INTO live_recordings (timer_id, series_timer_id, user_id, channel_id, program_id, name, start_at, end_at, season, episode,
				episode_title)
			SELECT id, series_timer_id, user_id, channel_id, program_id, name, start_at, end_at, season, episode, episode_title FROM started
			RETURNING id`, p.ID).Scan(&recording); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(partPath(f.dir, recording, 0), []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.service.finish(ctx, f.dir, recording, time.Now(), partial, false)
		return recording
	}
	recorded := record(first, false)
	if got := scheduled(); !slices.Equal(got, []string{"02", "04"}) {
		t.Errorf("timers once the first episode is recorded in full: %v", got)
	}
	record(second, true)
	if got := scheduled(); !slices.Equal(got, []string{"04"}) {
		t.Errorf("timers once the second episode is recorded in part: %v", got)
	}
	// The episode stays recorded once its recording is deleted.
	if err := f.service.DeleteRecording(ctx, recorded); err != nil {
		t.Fatal(err)
	}
	if err := f.service.RefreshSeriesTimers(ctx); err != nil {
		t.Fatal(err)
	}
	if got := scheduled(); !slices.Equal(got, []string{"04"}) {
		t.Errorf("timers once the recording is deleted: %v", got)
	}
}

// Ratings are judged by the server's rating country: under Italy, VM18 is
// for adults only, past a limit of 13, while VM14 passes a limit of 14.
func TestAllowsJudgesByTheRatingCountry(t *testing.T) {
	t.Parallel()
	thirteen, fourteen := 13, 14
	user := accounts.User{Parental: accounts.ParentalControl{MaxRating: &thirteen}}
	if Allows(user, "IT", ProgramKind, "VM18", nil) {
		t.Error("VM18 allowed under Italy for a limit of 13")
	}
	user.Parental.MaxRating = &fourteen
	if !Allows(user, "IT", ProgramKind, "VM14", nil) {
		t.Error("VM14 refused under Italy for a limit of 14")
	}
}

// A recording reads a channel's streams in the order its recorder gives
// them, the tallest first (see playback.Service.TallestFirst), not in the
// order the channel lists them.
func TestARecordingReadsTheStreamsInItsRecordersOrder(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	listed := []library.Version{{ID: id(t, "0a000000000000000000000000000000"), Name: "720p"}, {ID: id(t, "0b000000000000000000000000000000"), Name: "1080p"}}
	f.guide.versions = listed
	rec := reversing{read: make(chan library.Version, 1)}
	f.service = New(Config{DB: f.service.db, Folder: func() string { return f.dir }, Guide: f.guide, Recorder: rec, Users: f.store,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ended: func(context.Context, Ended) {}})
	airing := program(t, "01000000000000000000000000000000", "Airing", id(t, channelX), time.Now().Add(-10*time.Minute))
	timer, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(airing), Options{KeepUntil: KeepUntil[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer f.service.stopAndWait(timer.ID)
	f.service.start(ctx, timer.ID, f.dir)
	select {
	case read := <-rec.read:
		if read.ID != listed[1].ID {
			t.Errorf("the recording read the %s stream first, want the 1080p one, first in its recorder's order", read.Name)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the recording read no stream")
	}
}

// busyTuner refuses a recording, then waits on its retry until stopped.
type busyTuner struct {
	recorder
	retrying chan struct{}
	attempts int
}

func (r *busyTuner) Record(ctx context.Context, _ accounts.ID, _ library.Version, _, _ string) error {
	r.attempts++
	if r.attempts == 1 {
		return iptv.ErrTunersRecording
	}
	close(r.retrying)
	<-ctx.Done()
	return ctx.Err()
}

func TestRecordingReportsTunerBusyAfterRetry(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	tuner := &busyTuner{retrying: make(chan struct{})}
	f.service.recorder, f.service.retry = tuner, time.Millisecond
	f.guide.versions = []library.Version{{ID: accounts.ID{1}}}
	p := Programme{Channel: id(t, channelX), Name: "News", Start: time.Now().Add(-time.Minute), End: time.Now().Add(time.Hour)}
	timer, err := f.service.CreateTimer(ctx, f.user.ID, p, Options{KeepUntil: KeepUntil[0]})
	if err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { f.service.Run(run); close(done) }()
	defer func() { cancel(); <-done }()
	select {
	case <-tuner.retrying:
	case <-time.After(30 * time.Second):
		t.Fatal("the tuner was never retried")
	}
	f.service.stopAndWait(timer.ID)
	if list, err := f.service.Recordings(ctx); err != nil || len(list) != 0 {
		t.Errorf("empty recording kept: %+v %v", list, err)
	}
	if current, err := f.service.Timer(ctx, timer.ID); err != nil || current.Status != StatusError {
		t.Errorf("failed timer: %+v %v", current, err)
	}
	if ended := *f.ended; len(ended) != 1 || !ended[0].Failed || !ended[0].NoTuner || ended[0].Name != p.Name ||
		ended[0].Channel != p.Channel || ended[0].User == nil || *ended[0].User != f.user.ID {
		t.Errorf("tuner failure notification: %+v", ended)
	}
}

// trying is a recorder whose every stream fails, telling those tried.
type trying struct {
	recorder
	tried *[]string
}

func (r trying) Record(_ context.Context, _ accounts.ID, version library.Version, _, _ string) error {
	*r.tried = append(*r.tried, version.Name)
	return errors.New("no answer")
}

// A recording of a linked channel tries each of its sources in order, as
// many streams of each as live playback tries, rather than stopping after
// the first source's.
func TestARecordingOfALinkedChannelTriesEachSource(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	tries := f.store.Settings().VersionAttempts
	var listed, want []string
	for _, source := range []string{"a", "b"} {
		for n := range tries + 1 {
			name := source + string(rune('1'+n))
			f.guide.versions = append(f.guide.versions, library.Version{ID: accounts.ID{byte(len(listed) + 1)}, Name: name, Origin: library.Origin{ID: source}})
			listed = append(listed, name)
			if n < tries {
				want = append(want, name)
			}
		}
	}
	var tried []string
	f.service = New(Config{DB: f.service.db, Folder: func() string { return f.dir }, Guide: f.guide, Recorder: trying{tried: &tried}, Users: f.store,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ended: func(context.Context, Ended) {}})
	airing := program(t, "01000000000000000000000000000000", "Airing", id(t, channelX), time.Now().Add(-10*time.Minute))
	timer, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(airing), Options{KeepUntil: KeepUntil[0]})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.recordPart(ctx, timer, id(t, "0c000000000000000000000000000000"), filepath.Join(f.dir, "part.ts")); err == nil {
		t.Error("a recording whose every stream failed succeeded")
	}
	if !slices.Equal(tried, want) {
		t.Errorf("of %q, the recording tried %q, want %q", listed, tried, want)
	}
}

// The timers a series timer makes by itself once it was made are told,
// once each; those made with it, and those made by hand it takes, are
// not.
func TestSeriesTimersTellTheTimersTheyMake(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	x := id(t, channelX)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	f.guide.programs = []library.Item{first}
	st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), Options{KeepUntil: KeepUntil[0]},
		SeriesOptions{RecordAnyTime: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(*f.changed) != 0 {
		t.Errorf("timers told as the series timer was made: %+v", *f.changed)
	}
	byHand := program(t, "02000000000000000000000000000000", "The Show", x, now.Add(25*time.Hour))
	if _, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(byHand), Options{KeepUntil: KeepUntil[0]}); err != nil {
		t.Fatal(err)
	}
	f.guide.programs = append(f.guide.programs, byHand,
		program(t, "03000000000000000000000000000000", "The Show", x, now.Add(49*time.Hour)))
	for range 2 {
		if err := f.service.RefreshSeriesTimers(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(*f.changed) != 1 || len((*f.changed)[0]) != 1 {
		t.Fatalf("timers told after the guide changed: %+v", *f.changed)
	}
	told := (*f.changed)[0][0]
	if told.Timer == nil || told.Series != nil || told.By != nil || told.Cancelled || told.Timer.Program == nil ||
		told.Timer.Program.String()[:2] != "03" || told.Timer.SeriesTimer == nil || *told.Timer.SeriesTimer != st.ID ||
		told.Timer.User != f.user.ID || told.Timer.Manual {
		t.Errorf("the timer told: %+v", told)
	}
}

// The timers one change of a series timer makes are told at once.
func TestASeriesTimerChangeTellsItsTimersAtOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	x, y := id(t, channelX), id(t, channelY)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	f.guide.programs = []library.Item{first}
	for i := range 12 {
		f.guide.programs = append(f.guide.programs,
			program(t, fmt.Sprintf("%02x000000000000000000000000000000", 0x10+i), "The Show", y, now.Add(time.Duration(2+i)*time.Hour)))
	}
	options := Options{KeepUntil: KeepUntil[0]}
	st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), options, SeriesOptions{RecordAnyTime: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.UpdateSeriesTimer(ctx, st.ID, options, SeriesOptions{RecordAnyTime: true, RecordAnyChannel: true}); err != nil {
		t.Fatal(err)
	}
	if len(*f.changed) != 1 || len((*f.changed)[0]) != 12 {
		t.Fatalf("batches told: %d", len(*f.changed))
	}
	for _, c := range (*f.changed)[0] {
		if c.Timer == nil || c.Timer.Channel != y || c.By != nil || c.Cancelled {
			t.Errorf("a timer told: %+v", c)
		}
	}
}

// A timer cancelled twice, one after the other or at the same time,
// reports one cancellation.
func TestCancellingATimerTwiceReportsItOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	x := id(t, channelX)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	second := program(t, "02000000000000000000000000000000", "The Show", x, now.Add(25*time.Hour))
	f.guide.programs = []library.Item{first, second}
	if _, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), Options{KeepUntil: KeepUntil[0]},
		SeriesOptions{RecordAnyTime: true}, nil); err != nil {
		t.Fatal(err)
	}
	timers, err := f.service.Timers(ctx)
	if err != nil || len(timers) != 2 {
		t.Fatalf("timers: %+v %v", timers, err)
	}
	// One after the other: the timer of a series timer stays, cancelled.
	if cancelled, err := f.service.CancelTimer(ctx, timers[0].ID); !cancelled || err != nil {
		t.Errorf("first cancellation: %v %v", cancelled, err)
	}
	if cancelled, err := f.service.CancelTimer(ctx, timers[0].ID); cancelled || err != nil {
		t.Errorf("second cancellation: %v %v", cancelled, err)
	}
	// At the same time.
	results := make(chan bool, 2)
	for range 2 {
		go func() {
			cancelled, err := f.service.CancelTimer(ctx, timers[1].ID)
			results <- cancelled && err == nil
		}()
	}
	if a, b := <-results, <-results; a == b {
		t.Errorf("cancellations at the same time: %v %v", a, b)
	}
}

// Deleting a user tells their series timers and their other timers
// cancelled, once the deletion is stored; a channel removed, the timers
// and series timers deleted with it.
func TestRecordingsThatGoWithTheirUserOrChannelAreTold(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	f.store.OnDelete(f.service.Leaving)
	now := time.Now().UTC().Truncate(time.Minute)
	x, y := id(t, channelX), id(t, channelY)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	alone := program(t, "02000000000000000000000000000000", "Another", y, now.Add(2*time.Hour))
	f.guide.programs = []library.Item{first, program(t, "03000000000000000000000000000000", "The Show", x, now.Add(25*time.Hour)), alone}
	st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), Options{KeepUntil: KeepUntil[0]}, SeriesOptions{RecordAnyTime: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	single, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(alone), Options{KeepUntil: KeepUntil[0]})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.DeleteUser(ctx, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if len(*f.changed) != 1 || len((*f.changed)[0]) != 2 {
		t.Fatalf("batches told for a deleted user: %+v", *f.changed)
	}
	byUser := (*f.changed)[0]
	if byUser[0].Series == nil || byUser[0].Series.ID != st.ID || byUser[1].Timer == nil || byUser[1].Timer.ID != single.ID {
		t.Errorf("told for a deleted user: %+v", byUser)
	}
	for _, c := range byUser {
		if !c.Cancelled || c.By != nil || c.Reason != ReasonUserDeleted {
			t.Errorf("a recording of a deleted user: %+v", c)
		}
	}

	// Of the timers deleted with a channel, its owner's of a series timer
	// deleted too are its own cancellation's; another user's it took are
	// told.
	other, mine := accounts.ID{0x51}, accounts.ID{0x52}
	f.service.ChannelsRemoved(ctx, []library.RemovedTimer{
		{ID: accounts.ID{0x61}, User: f.user.ID, Channel: x, SeriesTimer: &mine, Name: "The Show"},
		{ID: accounts.ID{0x62}, User: f.user.ID, Channel: x, SeriesTimer: &other, Name: "Elsewhere"},
		{ID: accounts.ID{0x63}, User: f.user.ID, Channel: x, Name: "Alone", Manual: true},
		{ID: accounts.ID{0x64}, User: accounts.ID{0x99}, Channel: y, SeriesTimer: &mine, Name: "Adopted", Manual: true},
		{ID: mine, User: f.user.ID, Channel: x, Name: "The Show", Series: true},
	})
	if len(*f.changed) != 2 {
		t.Fatalf("batches told: %d", len(*f.changed))
	}
	var names []string
	for _, c := range (*f.changed)[1] {
		if !c.Cancelled || c.By != nil || c.Reason != ReasonChannelRemoved {
			t.Errorf("a recording of a removed channel: %+v", c)
		}
		switch {
		case c.Series != nil:
			names = append(names, "series "+c.Series.Name)
		case c.Timer.Manual:
			names = append(names, "manual "+c.Timer.Name)
		default:
			names = append(names, "automatic "+c.Timer.Name)
		}
	}
	if !slices.Equal(names, []string{"automatic Elsewhere", "manual Alone", "manual Adopted", "series The Show"}) {
		t.Errorf("told for a removed channel: %v", names)
	}
}

// A user's timer that another user's series timer took goes with either
// user, and is told cancelled to its owner then.
func TestTimersTakenByAnotherUsersSeriesTimerAreToldWithEitherUser(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	f.store.OnDelete(f.service.Leaving)
	newUser := func(name string) accounts.User {
		user, err := f.store.CreateUser(ctx, accounts.NewUser{Name: name, Password: "correct horse"})
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	recorder, other := newUser("recorder"), newUser("other")
	now := time.Now().UTC().Truncate(time.Minute)
	x, y := id(t, channelX), id(t, channelY)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	second := program(t, "02000000000000000000000000000000", "The Show", y, now.Add(25*time.Hour))
	f.guide.programs = []library.Item{first, second}
	options := Options{KeepUntil: KeepUntil[0]}
	mine, err := f.service.CreateTimer(ctx, f.user.ID, ProgrammeOf(first), options)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := f.service.CreateTimer(ctx, other.ID, ProgrammeOf(second), options)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.service.CreateSeriesTimer(ctx, recorder.ID, ProgrammeOf(first), options, SeriesOptions{RecordAnyTime: true, RecordAnyChannel: true},
		[]accounts.ID{mine.ID, theirs.ID})
	if err != nil {
		t.Fatal(err)
	}
	// Deleting its owner tells it.
	if err := f.store.DeleteUser(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if len(*f.changed) != 1 || len((*f.changed)[0]) != 1 || (*f.changed)[0][0].Timer == nil || (*f.changed)[0][0].Timer.ID != theirs.ID ||
		(*f.changed)[0][0].Reason != ReasonUserDeleted {
		t.Fatalf("told for the timer's owner deleted: %+v", *f.changed)
	}
	// Deleting the series timer's owner tells the series timer, and the
	// timer it took, which goes with it.
	if err := f.store.DeleteUser(ctx, recorder.ID); err != nil {
		t.Fatal(err)
	}
	if len(*f.changed) != 2 || len((*f.changed)[1]) != 2 {
		t.Fatalf("told for the series timer's owner deleted: %+v", *f.changed)
	}
	var told []string
	for _, c := range (*f.changed)[1] {
		switch {
		case c.Series != nil && c.Series.ID == st.ID:
			told = append(told, "series")
		case c.Timer != nil && c.Timer.ID == mine.ID && c.Timer.User == f.user.ID:
			told = append(told, "mine")
		}
	}
	if !slices.Equal(told, []string{"series", "mine"}) {
		t.Errorf("told: %v", told)
	}
}

// A series timer cancelled takes its timers with it, but those it is told
// to keep: they stay their user's, as made by hand.
func TestACancelledSeriesTimerLeavesTheTimersItKeeps(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	x := id(t, channelX)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	f.guide.programs = []library.Item{first, program(t, "02000000000000000000000000000000", "The Show", x, now.Add(25*time.Hour))}
	st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), Options{KeepUntil: KeepUntil[0]}, SeriesOptions{RecordAnyTime: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	timers, err := f.service.Timers(ctx)
	if err != nil || len(timers) != 2 {
		t.Fatalf("the series timer's timers: %+v %v", timers, err)
	}
	kept := timers[1].ID
	if err := f.service.CancelSeriesTimer(ctx, st.ID, []accounts.ID{kept}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.SeriesTimer(ctx, st.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the series timer once cancelled: %v", err)
	}
	if _, err := f.service.Timer(ctx, timers[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the timer it took with it: %v", err)
	}
	if got, err := f.service.Timer(ctx, kept); err != nil || got.SeriesTimer != nil || !got.Manual || got.User != f.user.ID {
		t.Errorf("the timer it kept: %+v %v", got, err)
	}
}

// A series timer keeps the rating and the genres of the programme it was
// made from, which parental control and blocked genres judge it by; an
// unrated programme's are kept too, known as none. One made before they
// were kept tells that they are not known.
func TestSeriesTimersKeepTheirProgrammesRating(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	x := id(t, channelX)
	rated := ProgrammeOf(program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour)))
	rated.Rating, rated.Genres = "TV-MA", []string{"News"}
	unrated := ProgrammeOf(program(t, "02000000000000000000000000000000", "Another", x, now.Add(2*time.Hour)))
	unrated.Rating, unrated.Genres = "", nil
	var made []SeriesTimer
	for _, p := range []Programme{rated, unrated} {
		st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, p, Options{KeepUntil: KeepUntil[0]}, SeriesOptions{RecordAnyTime: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, st)
	}
	if got, err := f.service.SeriesTimer(ctx, made[0].ID); err != nil || !got.Rated || got.Rating != "TV-MA" || !slices.Equal(got.Genres, []string{"News"}) {
		t.Errorf("the rated programme's series timer: %+v %v", got, err)
	}
	if got, err := f.service.SeriesTimer(ctx, made[1].ID); err != nil || !got.Rated || got.Rating != "" || len(got.Genres) != 0 {
		t.Errorf("the unrated programme's series timer: %+v %v", got, err)
	}
	if _, err := f.service.db.Exec(ctx, "UPDATE live_series_timers SET rating = NULL, genres = NULL WHERE id = $1", made[0].ID); err != nil {
		t.Fatal(err)
	}
	if got, err := f.service.SeriesTimer(ctx, made[0].ID); err != nil || got.Rated || got.Rating != "" || got.Genres != nil {
		t.Errorf("a series timer made before ratings were kept: %+v %v", got, err)
	}
}

// A series timer takes the timers of its title its maker sees alone:
// another user's they do not see stays theirs, and cancelling the series
// timer does not cancel it.
func TestSeriesTimersTakeOnlyTheTimersTheirMakerSees(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	other, err := f.store.CreateUser(ctx, accounts.NewUser{Name: "other", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Minute)
	x, y := id(t, channelX), id(t, channelY)
	first := program(t, "01000000000000000000000000000000", "The Show", x, now.Add(time.Hour))
	f.guide.programs = []library.Item{first}
	options := Options{KeepUntil: KeepUntil[0]}
	seen, err := f.service.CreateTimer(ctx, other.ID, ProgrammeOf(program(t, "02000000000000000000000000000000", "The Show", x, now.Add(25*time.Hour))), options)
	if err != nil {
		t.Fatal(err)
	}
	hidden := program(t, "03000000000000000000000000000000", "the show", y, now.Add(49*time.Hour))
	unseen, err := f.service.CreateTimer(ctx, other.ID, ProgrammeOf(hidden), options)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.service.CreateSeriesTimer(ctx, f.user.ID, ProgrammeOf(first), options, SeriesOptions{RecordAnyTime: true, RecordAnyChannel: true},
		[]accounts.ID{seen.ID})
	if err != nil {
		t.Fatal(err)
	}
	// A later refresh can see the same programme, but may not adopt
	// another user's timer or overwrite manual options.
	f.guide.programs = append(f.guide.programs, hidden)
	options.PrePadding = 60
	if err := f.service.UpdateSeriesTimer(ctx, st.ID, options, st.SeriesOptions); err != nil {
		t.Fatal(err)
	}
	if got, err := f.service.Timer(ctx, seen.ID); err != nil || got.SeriesTimer == nil || *got.SeriesTimer != st.ID || !got.Manual || got.PrePadding != 0 {
		t.Errorf("a timer its maker sees: %+v %v", got, err)
	}
	if got, err := f.service.Timer(ctx, unseen.ID); err != nil || got.SeriesTimer != nil {
		t.Errorf("a timer its maker does not see: %+v %v", got, err)
	}
	if err := f.service.CancelSeriesTimer(ctx, st.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Timer(ctx, seen.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the timer it took, once it is cancelled: %v", err)
	}
	if got, err := f.service.Timer(ctx, unseen.ID); err != nil || got.User != other.ID || got.Status != StatusNew {
		t.Errorf("the timer it did not take, once it is cancelled: %+v %v", got, err)
	}
}
