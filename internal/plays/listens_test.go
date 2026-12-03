package plays

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
)

// listenSongs are the songs the listens of the tests are of: each on an
// album, by one or two artists, the last artist known by no item.
var listenSongs = func() []Listen {
	artists := []Artist{{ID: accounts.ID{0x61}, Name: "Sine Quartet"}, {ID: accounts.ID{0x62}, Name: "Amber Club"},
		{ID: accounts.ID{0x63}, Name: "Velmor"}, {Name: "Guest Voice"}}
	var songs []Listen
	for i := range 15 {
		song := Listen{Song: accounts.ID{0x50, byte(i)}, Name: "Song " + string(rune('A'+i)), AlbumID: accounts.ID{0x70, byte(i % 5)},
			Album: "Album " + string(rune('A'+i%5)), Artists: []Artist{artists[i%3]}}
		if i%4 == 0 {
			song.Artists = append(song.Artists, artists[3])
		}
		if i%7 == 0 {
			song.Artists = append(song.Artists, artists[(i+1)%3])
		}
		songs = append(songs, song)
	}
	// One song is on no album.
	songs[14].AlbumID, songs[14].Album = accounts.ID{}, ""
	return songs
}()

// keepListens keeps, between from and until, listens of alice and bob at
// times and of songs drawn by a fixed sequence, and returns them.
func (h historyHarness) keepListens(t *testing.T, from, until time.Time, n int) []Listen {
	t.Helper()
	seed := uint64(7)
	next := func(bound uint64) uint64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return (seed >> 33) % bound
	}
	span := uint64(until.Sub(from) / time.Second)
	var kept []Listen
	for range n {
		l := listenSongs[next(uint64(len(listenSongs)))]
		l.User = h.alice.ID
		if next(3) == 0 {
			l.User = h.bob.ID
		}
		l.Started = from.Add(time.Duration(next(span)) * time.Second)
		l.Played = time.Duration(60+next(240)) * time.Second
		l.Ended = l.Started.Add(l.Played)
		l.App, l.Device = "Web", "Phone"
		h.RecordListen(t.Context(), l)
		kept = append(kept, l)
	}
	return kept
}

// expectedMusic sums listens as MusicStatistics should, in zone, a zone
// whose offsets are whole hours: then a listen counts in the same hour
// whether it is read from the sums or alone.
func expectedMusic(listens []Listen, f Filter, zone *time.Location) MusicStatistics {
	var st MusicStatistics
	users := map[accounts.ID]*UserFigures{}
	ranks := map[string]map[accounts.ID]*RankedMusic{rankSong: {}, rankAlbum: {}, rankArtist: {}}
	add := func(kind string, id accounts.ID, l Listen) {
		r := ranks[kind][id]
		if r == nil {
			r = &RankedMusic{ID: id}
			ranks[kind][id] = r
		}
		r.Listens++
		r.Played += l.Played
	}
	for _, l := range listens {
		if !f.Since.IsZero() && l.Started.Before(f.Since) || !f.Until.IsZero() && !l.Started.Before(f.Until) || f.User != nil && l.User != *f.User {
			continue
		}
		st.Listens++
		st.Played += l.Played
		if users[l.User] == nil {
			users[l.User] = &UserFigures{User: l.User}
		}
		users[l.User].Plays++
		users[l.User].Played += l.Played
		local := l.Started.In(zone)
		st.Hours[(int(local.Weekday())+6)%7*24+local.Hour()] += l.Played
		add(rankSong, l.Song, l)
		if l.AlbumID != (accounts.ID{}) {
			add(rankAlbum, l.AlbumID, l)
		}
		for _, a := range l.Artists {
			if a.ID != (accounts.ID{}) {
				add(rankArtist, a.ID, l)
			}
		}
	}
	for _, u := range users {
		st.Users = append(st.Users, *u)
	}
	slices.SortFunc(st.Users, func(a, b UserFigures) int { return cmp.Compare(b.Played, a.Played) })
	top := func(kind string) []RankedMusic {
		var list []RankedMusic
		for _, r := range ranks[kind] {
			list = append(list, *r)
		}
		slices.SortFunc(list, func(a, b RankedMusic) int {
			return cmp.Or(cmp.Compare(b.Listens, a.Listens), cmp.Compare(b.Played, a.Played), bytes.Compare(a.ID[:], b.ID[:]))
		})
		return list[:min(len(list), topCount)]
	}
	st.Songs, st.Albums, st.Artists = top(rankSong), top(rankAlbum), top(rankArtist)
	return st
}

// sameMusic compares the figures got with those wanted, but for names.
func sameMusic(t *testing.T, name string, got, want MusicStatistics) {
	t.Helper()
	if got.Listens != want.Listens || got.Played != want.Played || got.Hours != want.Hours {
		t.Errorf("%s: %d listens, %v, hours %v; want %d, %v, hours %v", name, got.Listens, got.Played, got.Hours, want.Listens, want.Played, want.Hours)
	}
	if len(got.Users) != len(want.Users) {
		t.Errorf("%s: users %+v, want %+v", name, got.Users, want.Users)
	}
	for i := range min(len(got.Users), len(want.Users)) {
		if got.Users[i].User != want.Users[i].User || got.Users[i].Plays != want.Users[i].Plays || got.Users[i].Played != want.Users[i].Played {
			t.Errorf("%s: user %d %+v, want %+v", name, i, got.Users[i], want.Users[i])
		}
	}
	for _, kind := range []struct {
		name      string
		got, want []RankedMusic
	}{{"songs", got.Songs, want.Songs}, {"albums", got.Albums, want.Albums}, {"artists", got.Artists, want.Artists}} {
		if len(kind.got) != len(kind.want) {
			t.Errorf("%s: %d %s, want %d", name, len(kind.got), kind.name, len(kind.want))
			continue
		}
		for i, r := range kind.got {
			w := kind.want[i]
			if r.ID != w.ID || r.Listens != w.Listens || r.Played != w.Played || r.Name == "" {
				t.Errorf("%s: %s %d %+v, want %+v", name, kind.name, i, r, w)
			}
		}
	}
}

// The figures of any period, read from the sums of its whole hours and
// months and from the listens of its edges, or from the totals less the
// listens before it, are those of its listens, for everyone and for one
// user.
func TestMusicStatisticsAreThoseOfTheListens(t *testing.T) {
	t.Parallel()
	h := newHistoryHarness(t)
	listens := h.keepListens(t, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), h.now.Add(-time.Hour), 900)
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	// Kept 100 days, a period over 50 days until now ranks from the
	// totals, less the listens before it.
	settings := h.store.Settings()
	settings.PlaybackHistoryDays = 100
	if _, err := h.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
	}
	for _, test := range []struct {
		name string
		f    Filter
	}{
		{"all", Filter{}},
		{"7 days", Filter{Since: h.now.Add(-7*24*time.Hour - 17*time.Minute)}},
		{"30 days of bob", Filter{User: &h.bob.ID, Since: h.now.Add(-30*24*time.Hour - 17*time.Minute)}},
		{"60 days", Filter{Since: h.now.Add(-60*24*time.Hour - 17*time.Minute)}},
		{"60 days of bob", Filter{User: &h.bob.ID, Since: h.now.Add(-60*24*time.Hour - 17*time.Minute)}},
		{"over months", Filter{Since: at(7, 15, 10, 23), Until: at(9, 20, 8, 41)}},
		{"within a month", Filter{Since: at(8, 3, 5, 10), Until: at(8, 19, 22, 50)}},
		{"within an hour", Filter{Since: at(8, 3, 5, 10), Until: at(8, 3, 5, 50)}},
		{"until", Filter{User: &h.alice.ID, Until: at(8, 1, 0, 0)}},
	} {
		for _, zone := range []*time.Location{time.UTC, paris} {
			got, err := h.MusicStatistics(t.Context(), test.f, Day, zone)
			if err != nil {
				t.Fatal(err)
			}
			sameMusic(t, test.name+" in "+zone.String(), got, expectedMusic(listens, test.f, zone))
		}
	}

	// The days are those of the time zone; the listens of a day sum
	// those of its users.
	got, err := h.MusicStatistics(t.Context(), Filter{}, Day, paris)
	if err != nil {
		t.Fatal(err)
	}
	days := map[string]time.Duration{}
	for _, l := range listens {
		days[l.Started.In(paris).Format(time.DateOnly)] += l.Played
	}
	if len(got.Buckets) != len(days) {
		t.Errorf("%d days, want %d", len(got.Buckets), len(days))
	}
	for _, b := range got.Buckets {
		var users time.Duration
		for _, played := range b.Users {
			users += played
		}
		if b.Played != days[b.Start] || users != b.Played {
			t.Errorf("day %s: %v, by its users %v; want %v", b.Start, b.Played, users, days[b.Start])
		}
	}
}

// The listens older than the history keeps are deleted with their sums,
// and the sums of the hour and the month they end in hold only the listens
// kept, read whole or through the totals; a deleted user's listens go with
// them; the history turned off keeps none.
func TestOldListensAndThoseOfADeletedUserGo(t *testing.T) {
	t.Parallel()
	h := newHistoryHarness(t)
	listens := h.keepListens(t, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), h.now.Add(-time.Hour), 600)
	settings := h.store.Settings()
	settings.PlaybackHistoryDays = 60
	if _, err := h.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	// The sweep runs within an hour: of two listens of that hour, a
	// minute apart from the oldest kept, one goes and one stays.
	sweptAt := h.now.Add(-25 * time.Minute)
	h.History.now = func() time.Time { return sweptAt }
	oldest := sweptAt.AddDate(0, 0, -60)
	for _, user := range []accounts.User{h.alice, h.bob} {
		for _, at := range []time.Time{oldest.Add(-time.Minute), oldest.Add(time.Minute)} {
			l := listenSongs[3]
			l.User, l.App, l.Device = user.ID, "Web", "Phone"
			l.Started, l.Played = at, 2*time.Minute
			l.Ended = at.Add(l.Played)
			h.RecordListen(t.Context(), l)
			listens = append(listens, l)
		}
	}
	if _, err := h.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	kept := slices.DeleteFunc(slices.Clone(listens), func(l Listen) bool { return l.Started.Before(oldest) })
	if len(kept) == len(listens) || len(kept) == 0 {
		t.Fatalf("%d of %d listens kept: the test keeps none older, or none", len(kept), len(listens))
	}
	// All the history, and a long period of bob's until now, rank from
	// the totals; a period until a time reads the sums of each month and
	// hour, the month and the hour of the oldest kept among them.
	for _, f := range []Filter{{}, {User: &h.bob.ID, Since: oldest.Add(-24 * time.Hour)}, {Until: h.now.Add(-time.Hour)},
		{User: &h.alice.ID, Until: oldest.Add(time.Hour)}} {
		got, err := h.MusicStatistics(t.Context(), f, Day, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		sameMusic(t, "after the sweep", got, expectedMusic(kept, f, time.UTC))
	}
	if _, total, err := h.Listens(t.Context(), Filter{}, 0, 1); err != nil || total != len(kept) {
		t.Errorf("%d listens listed, want %d (%v)", total, len(kept), err)
	}

	if err := h.store.DeleteUser(t.Context(), h.bob.ID); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := h.db.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM music_listens WHERE user_id = $1) +
		(SELECT count(*) FROM music_listen_hours WHERE user_id = $1) + (SELECT count(*) FROM music_listen_months WHERE user_id = $1)`,
		h.bob.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Errorf("%d rows left of a deleted user's listens", rows)
	}

	settings.PlaybackHistory = false
	if _, err := h.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	before, _, _ := h.listenTotal(t.Context(), Filter{})
	h.keepListens(t, h.now.Add(-2*time.Hour), h.now.Add(-time.Hour), 3)
	if after, _, _ := h.listenTotal(t.Context(), Filter{}); after != before {
		t.Errorf("%d listens, then %d: the history is off", before, after)
	}
}

// Listens are listed the latest first with their song, album and
// artists, and exported in the CSV with the playbacks, of kind song,
// with their album and artists and no position.
func TestListensAreListedAndExported(t *testing.T) {
	t.Parallel()
	h := newHistoryHarness(t)
	h.played(t, h.alice, movie, 3*time.Hour, time.Hour, DirectPlay)
	song := listenSongs[0]
	for i, user := range []accounts.User{h.alice, h.bob, h.alice} {
		l := song
		l.User, l.App, l.Device = user.ID, "Web", "Phone"
		l.Started = h.now.Add(-time.Duration(2-i) * time.Hour)
		l.Ended, l.Played = l.Started.Add(3*time.Minute), 3*time.Minute
		h.RecordListen(t.Context(), l)
	}
	entries, total, err := h.Listens(t.Context(), Filter{User: &h.alice.ID}, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(entries) != 1 || entries[0].UserName != "alice" || !entries[0].Started.Equal(h.now) || entries[0].Album != song.Album ||
		len(entries[0].Artists) != len(song.Artists) || entries[0].Artists[1].Name != "Guest Voice" || entries[0].Artists[1].ID != (accounts.ID{}) {
		t.Errorf("alice's latest listen: %+v of %d, want the latest of 2", entries, total)
	}

	var out bytes.Buffer
	if err := h.WriteCSV(t.Context(), &out, Filter{User: &h.alice.ID}); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&out).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 || records[0][18] != "album" || records[0][19] != "artists" {
		t.Fatalf("exported %q, want a header, alice's two listens and her movie", records)
	}
	first := records[1]
	if first[3] != Song || first[4] != song.Name || first[11] != "180" || first[12] != "" || first[18] != song.Album ||
		first[19] != "Sine Quartet, Guest Voice, Amber Club" || records[3][3] != Movie || records[3][18] != "" {
		t.Errorf("exported %q", records)
	}
}

// Listens are kept, cleaned up and summed alike whatever the time zone of
// the database's sessions, those whose offset is no whole number of hours
// too: hours and months are those of UTC. The clean-up takes away the
// listens of the first hours of a month in UTC, which are still the month
// before west of it.
func TestListensAreKeptWhateverTheTimeZoneOfTheDatabase(t *testing.T) {
	t.Parallel()
	for _, zone := range []string{"Asia/Kolkata", "Australia/Adelaide", "America/St_Johns", "Asia/Kathmandu", "America/New_York"} {
		t.Run(zone, func(t *testing.T) {
			t.Parallel()
			h := newHistoryHarness(t)
			config := h.db.Config()
			config.ConnConfig.RuntimeParams = map[string]string{"timezone": zone}
			pool, err := pgxpool.NewWithConfig(t.Context(), config)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)
			sweptAt := time.Date(2026, 10, 1, 2, 30, 0, 0, time.UTC)
			h.History = NewHistory(pool, h.store.Settings, h.logger)
			h.History.now = func() time.Time { return sweptAt }
			settings := h.store.Settings()
			settings.PlaybackHistoryDays = 30
			if _, err := h.store.UpdateSettings(t.Context(), settings); err != nil {
				t.Fatal(err)
			}
			oldest := sweptAt.AddDate(0, 0, -30)
			var listens []Listen
			for i, at := range []time.Time{oldest.Add(-3 * time.Hour), oldest.Add(-2 * time.Hour), oldest.Add(-20 * time.Minute),
				oldest.Add(20 * time.Minute), oldest.Add(14 * 24 * time.Hour)} {
				l := listenSongs[i]
				l.User, l.App, l.Device = h.alice.ID, "Web", "Phone"
				l.Started, l.Played = at, 3*time.Minute
				l.Ended = at.Add(l.Played)
				h.RecordListen(t.Context(), l)
				listens = append(listens, l)
			}
			if n, _, err := h.listenTotal(t.Context(), Filter{}); err != nil || n != len(listens) {
				t.Fatalf("%d listens kept of %d (%v)", n, len(listens), err)
			}
			if _, err := h.Sweep(t.Context()); err != nil {
				t.Fatal(err)
			}
			kept := listens[3:]
			for _, f := range []Filter{{}, {Until: sweptAt}} {
				got, err := h.MusicStatistics(t.Context(), f, Day, time.UTC)
				if err != nil {
					t.Fatal(err)
				}
				sameMusic(t, "after the sweep", got, expectedMusic(kept, f, time.UTC))
			}
		})
	}
}

// Listens kept at once for one user, of songs, albums and artists they
// share, while the clean-up deletes the user's older listens of the same
// songs and month, are all kept, and the sums are those of the listens
// kept: writers and the clean-up never make each other fail.
func TestListensKeptDuringTheCleanUpAreAllKept(t *testing.T) {
	t.Parallel()
	h := newHistoryHarness(t)
	settings := h.store.Settings()
	settings.PlaybackHistoryDays = 1
	if _, err := h.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	listens := h.keepListens(t, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), h.now.Add(-25*time.Hour), 400)
	// The clean-up runs each day of the month, as if days went by.
	var clock atomic.Int64
	clock.Store(h.now.UnixNano())
	h.History.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	var mu sync.Mutex
	var wg sync.WaitGroup
	for writer := range 8 {
		wg.Go(func() {
			for i := range 25 {
				l := listenSongs[(writer+i)%len(listenSongs)]
				l.User, l.App, l.Device = h.alice.ID, "Web", "Phone"
				l.Started, l.Played = h.now.Add(-time.Duration(writer*25+i+1)*time.Second), 2*time.Minute
				l.Ended = l.Started.Add(l.Played)
				h.RecordListen(t.Context(), l)
				mu.Lock()
				listens = append(listens, l)
				mu.Unlock()
			}
		})
	}
	wg.Go(func() {
		for day := 2; day <= 10; day++ {
			clock.Store(time.Date(2026, 10, day, 12, 0, 0, 0, time.UTC).UnixNano())
			if _, err := h.Sweep(t.Context()); err != nil {
				t.Errorf("the clean-up of day %d: %v", day, err)
			}
		}
	})
	wg.Wait()
	clock.Store(h.now.UnixNano())
	oldest := h.now.AddDate(0, 0, -1)
	kept := slices.DeleteFunc(listens, func(l Listen) bool { return l.Started.Before(oldest) })
	if n, _, err := h.listenTotal(t.Context(), Filter{}); err != nil || n != len(kept) {
		t.Errorf("%d listens kept, want %d (%v)", n, len(kept), err)
	}
	for _, f := range []Filter{{}, {Until: h.now}} {
		got, err := h.MusicStatistics(t.Context(), f, Day, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		sameMusic(t, "after the clean-ups", got, expectedMusic(kept, f, time.UTC))
	}
}
