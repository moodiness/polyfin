package jellyfin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A user's apps read subsonicListsAtOnce lists at a time: the next waits
// for one of them to end, as long as its request lasts, while another
// user's reads at once.
func TestAUsersSubsonicListsTakeTurns(t *testing.T) {
	t.Parallel()
	slots := userSlots{atOnce: subsonicListsAtOnce}
	alex, sam := accounts.ID{1}, accounts.ID{2}
	var releases []func()
	for range subsonicListsAtOnce {
		release, err := slots.take(t.Context(), alex)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := slots.take(short, alex); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a list past the user's: %v", err)
	}
	if release, err := slots.take(t.Context(), sam); err != nil {
		t.Errorf("another user's list: %v", err)
	} else {
		release()
	}
	releases[0]()
	if release, err := slots.take(t.Context(), alex); err != nil {
		t.Errorf("the user's list once one ended: %v", err)
	} else {
		release()
	}
}
