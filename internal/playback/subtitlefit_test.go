package playback

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
	"github.com/moodiness/polyfin/internal/testspeech"
)

// A subtitle synced before fits were measured has none, and is measured
// the next time it is read, at the timing it was given, which it keeps:
// a service started again reads both from the database. A subtitle
// synced now is measured at once.
func TestASubtitleSyncedBeforeIsMeasuredWhenRead(t *testing.T) {
	t.Parallel()
	const length = 20 * time.Minute
	spoken := testspeech.Bursts(1, length)
	pool := migrated.New(t)
	s := newServiceOn(t, pool, &fileSource{}, "", nil)
	version, before, now := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}
	if err := s.saveSpeech(t.Context(), version, speechAudio, testspeech.Heard(spoken, length)); err != nil {
		t.Fatal(err)
	}
	// Half a second late, it was synced so before the column existed.
	late := testspeech.Cues(spoken, func(d time.Duration) time.Duration { return d + 500*time.Millisecond })
	if _, err := pool.Exec(t.Context(), "INSERT INTO subtitle_syncs (version_id, subtitle_id, ratio, offset_ms) VALUES ($1, $2, 1, -500)",
		version, before); err != nil {
		t.Fatal(err)
	}
	if kept := s.SubtitleSyncs(t.Context(), version)[before]; kept.Measured {
		t.Fatalf("a sync kept before fits were measured reads as measured: %+v", kept)
	}
	if timing, ok := s.SyncSubtitle(t.Context(), version, before, late); !ok || timing.Offset != -500*time.Millisecond {
		t.Fatalf("timed %+v (%v), want as kept", timing, ok)
	}
	if _, ok := s.SyncSubtitle(t.Context(), version, now, testspeech.Cues(spoken, func(d time.Duration) time.Duration { return d })); !ok {
		t.Fatal("a subtitle was not synced")
	}
	again := newServiceOn(t, pool, &fileSource{}, "", nil)
	syncs := again.SubtitleSyncs(t.Context(), version)
	for _, id := range []accounts.ID{before, now} {
		if kept := syncs[id]; !kept.Measured || !kept.Judged || !kept.Fit.Clear() {
			t.Errorf("subtitle %v kept %+v, want measured as fitting clearly", id, kept)
		}
	}
	if kept := syncs[before]; kept.Timing.Offset != -500*time.Millisecond {
		t.Errorf("the sync kept before was timed again: %+v", kept.Timing)
	}
}

// An addon subtitle's name ends with how it is marked, in the server
// language, the two marks joined when both apply.
func TestAddonSubtitleNamesTellSyncAndBestTiming(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		language     string
		synced, best bool
		want         string
	}{
		{"en", false, false, "English"},
		{"en", true, false, "English (synced)"},
		{"en", false, true, "English (best timed)"},
		{"en", true, true, "English (synced, best timed)"},
		{"fr", false, true, "English (meilleur calage)"},
		{"fr", true, true, "English (recalé, meilleur calage)"},
		{"de", false, true, "English (bestes Timing)"},
	} {
		if got := MarkedTitle("English", tc.language, tc.synced, tc.best); got != tc.want {
			t.Errorf("%s synced %v best %v: %q, want %q", tc.language, tc.synced, tc.best, got, tc.want)
		}
	}
}

// A read of a version's syncs that a sync overtakes, kept between its
// query and its put, does not keep what it read over the newer fit: the
// next read finds the subtitle measured.
func TestAReadOvertakenByASyncDoesNotHideItsFit(t *testing.T) {
	t.Parallel()
	const length = 20 * time.Minute
	spoken := testspeech.Bursts(1, length)
	s := newServiceOn(t, migrated.New(t), &fileSource{}, "", nil)
	version, subtitle := accounts.ID{1}, accounts.ID{2}
	if err := s.saveSpeech(t.Context(), version, speechAudio, testspeech.Heard(spoken, length)); err != nil {
		t.Fatal(err)
	}
	overtaken := false
	s.speech.syncsLoaded = func() {
		if overtaken {
			return
		}
		overtaken = true
		if _, ok := s.SyncSubtitle(t.Context(), version, subtitle, testspeech.Cues(spoken, func(d time.Duration) time.Duration { return d })); !ok {
			t.Error("the subtitle was not synced")
		}
	}
	if stale := s.SubtitleSyncs(t.Context(), version); len(stale) != 0 {
		t.Errorf("the read overtaken found %v", stale)
	}
	if !overtaken {
		t.Fatal("the read was not overtaken")
	}
	if kept := s.SubtitleSyncs(t.Context(), version)[subtitle]; !kept.Measured || !kept.Judged {
		t.Errorf("after the read overtaken, the subtitle reads %+v, want measured", kept)
	}
}

// A sync of one version does not keep a read of several, overtaken by it,
// from keeping what it read of the others: only the version synced is
// read again.
func TestASyncOfOneVersionKeepsTheReadOfAnother(t *testing.T) {
	t.Parallel()
	const length = 20 * time.Minute
	spoken := testspeech.Bursts(1, length)
	s := newServiceOn(t, migrated.New(t), &fileSource{}, "", nil)
	this, other, subtitle := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}
	if err := s.saveSpeech(t.Context(), other, speechAudio, testspeech.Heard(spoken, length)); err != nil {
		t.Fatal(err)
	}
	overtaken := false
	s.speech.syncsLoaded = func() {
		if overtaken {
			return
		}
		overtaken = true
		if _, ok := s.SyncSubtitle(t.Context(), other, subtitle, testspeech.Cues(spoken, func(d time.Duration) time.Duration { return d })); !ok {
			t.Error("the subtitle was not synced")
		}
	}
	s.PrefetchSubtitleSyncs(t.Context(), []accounts.ID{this, other})
	if !overtaken {
		t.Fatal("the read was not overtaken")
	}
	before := s.SubtitleSyncReads()
	if syncs := s.SubtitleSyncs(t.Context(), this); len(syncs) != 0 {
		t.Errorf("the version read has syncs %v", syncs)
	}
	if reads := s.SubtitleSyncReads() - before; reads != 0 {
		t.Errorf("the version read was read %d times again, want kept", reads)
	}
	if kept := s.SubtitleSyncs(t.Context(), other)[subtitle]; !kept.Measured {
		t.Errorf("the version synced reads %+v, want measured", kept)
	}
}
