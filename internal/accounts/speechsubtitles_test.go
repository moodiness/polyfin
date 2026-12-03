package accounts

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/secrets"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// The speech recognition endpoint is off until an address is set; its
// settings are checked as they are saved, and its key is stored sealed.
func TestSpeechSettingsAreCheckedAndTheKeySealed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pool := migrated.New(t)
	box, _ := secrets.New(bytes.Repeat([]byte{1}, secrets.KeySize))
	store, err := Open(ctx, pool, Sealing(box))
	if err != nil {
		t.Fatal(err)
	}
	if s := store.Settings(); s.SpeechURL != "" || s.SpeechKey != "" || s.SpeechModel != "" || s.SpeechJobs != DefaultSpeechJobs {
		t.Errorf("defaults: %q %q %q %d", s.SpeechURL, s.SpeechKey, s.SpeechModel, s.SpeechJobs)
	}
	for _, c := range []struct {
		name   string
		change func(*Settings)
		want   error
	}{
		{"no scheme", func(s *Settings) { s.SpeechURL = "speech.example.org" }, ErrInvalidSpeechURL},
		{"another scheme", func(s *Settings) { s.SpeechURL = "ftp://speech.example.org" }, ErrInvalidSpeechURL},
		{"no host", func(s *Settings) { s.SpeechURL = "http://" }, ErrInvalidSpeechURL},
		{"user info", func(s *Settings) { s.SpeechURL = "https://me:pass@speech.example.org" }, ErrInvalidSpeechURL},
		{"query", func(s *Settings) { s.SpeechURL = "https://speech.example.org/?key=1" }, ErrInvalidSpeechURL},
		{"space", func(s *Settings) { s.SpeechURL = "https://speech.example.org/a b" }, ErrInvalidSpeechURL},
		{"too long", func(s *Settings) {
			s.SpeechURL = "https://speech.example.org/" + strings.Repeat("a", MaxSpeechURLBytes)
		},
			ErrInvalidSpeechURL},
		{"key with a space", func(s *Settings) { s.SpeechKey = "two words" }, ErrInvalidSpeechKey},
		{"key too long", func(s *Settings) { s.SpeechKey = strings.Repeat("k", MaxSpeechKeyBytes+1) }, ErrInvalidSpeechKey},
		{"model on two lines", func(s *Settings) { s.SpeechModel = "small\nlarge" }, ErrInvalidSpeechModel},
		{"model too long", func(s *Settings) { s.SpeechModel = strings.Repeat("m", MaxSpeechModelBytes+1) }, ErrInvalidSpeechModel},
		{"no jobs", func(s *Settings) { s.SpeechJobs = MinSpeechJobs - 1 }, ErrInvalidSpeechJobs},
		{"too many jobs", func(s *Settings) { s.SpeechJobs = MaxSpeechJobs + 1 }, ErrInvalidSpeechJobs},
	} {
		settings := store.Settings()
		c.change(&settings)
		if _, err := store.UpdateSettings(ctx, settings); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	settings := store.Settings()
	settings.SpeechURL, settings.SpeechKey, settings.SpeechModel, settings.SpeechJobs = " http://192.0.2.7:8000/v1 ", "sk-test", " small ",
		MaxSpeechJobs
	saved, err := store.UpdateSettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if saved.SpeechURL != "http://192.0.2.7:8000/v1" || saved.SpeechKey != "sk-test" || saved.SpeechModel != "small" ||
		saved.SpeechJobs != MaxSpeechJobs {
		t.Errorf("saved: %q %q %q %d", saved.SpeechURL, saved.SpeechKey, saved.SpeechModel, saved.SpeechJobs)
	}
	var stored string
	if err := pool.QueryRow(ctx, "SELECT speech_key FROM settings").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !secrets.Sealed(stored) || strings.Contains(stored, "sk-test") {
		t.Errorf("the key is stored as %q", stored)
	}
	reopened, err := Open(ctx, pool, Sealing(box))
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Settings().SpeechKey != "sk-test" {
		t.Error("the key does not read back")
	}
}

// Administrators may have subtitles made by speech recognition unless it
// is taken from them; other users only once given it, by themselves or
// by their group.
func TestSpeechSubtitlesPermission(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := newStore(t)
	administrator := mustCreate(t, store, NewUser{Name: "admin", Password: "correct horse", IsAdministrator: true})
	user := mustCreate(t, store, NewUser{Name: "alex", Password: "correct horse"})
	if !administrator.SpeechSubtitles || user.SpeechSubtitles {
		t.Fatalf("created: administrator %v, user %v", administrator.SpeechSubtitles, user.SpeechSubtitles)
	}
	administrator, err := store.UpdateUser(ctx, administrator.ID, UserChanges{SpeechSubtitles: new(false)}, nil)
	if err != nil || administrator.SpeechSubtitles {
		t.Errorf("taken from the administrator: %v %v", administrator.SpeechSubtitles, err)
	}
	user, err = store.UpdateUser(ctx, user.ID, UserChanges{SpeechSubtitles: new(true)}, nil)
	if err != nil || !user.SpeechSubtitles {
		t.Fatalf("given: %v %v", user.SpeechSubtitles, err)
	}
	if reread, err := store.User(ctx, user.ID); err != nil || !reread.SpeechSubtitles {
		t.Errorf("read again: %v %v", reread.SpeechSubtitles, err)
	}

	group, err := store.CreateGroup(ctx, "family", &user.ID)
	if err != nil || !group.Limits.SpeechSubtitles {
		t.Fatalf("a group made of the user: %+v %v", group.Limits.SpeechSubtitles, err)
	}
	member := mustCreate(t, store, NewUser{Name: "sam", Password: "correct horse"})
	if member, err = store.UpdateUser(ctx, member.ID, UserChanges{Group: &group.ID}, nil); err != nil || !member.SpeechSubtitles {
		t.Fatalf("joined the group: %v %v", member.SpeechSubtitles, err)
	}
	if _, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{SpeechSubtitles: new(false)}}); err != nil {
		t.Fatal(err)
	}
	if member, err = store.User(ctx, member.ID); err != nil || member.SpeechSubtitles {
		t.Errorf("taken from the group: %v %v", member.SpeechSubtitles, err)
	}
	if changes := (GroupChanges{Limits: UserChanges{SpeechSubtitles: new(true)}}); len(changes.Sections()) != 1 ||
		changes.Sections()[0] != SectionAccess {
		t.Errorf("sections: %v", changes.Sections())
	}
}
