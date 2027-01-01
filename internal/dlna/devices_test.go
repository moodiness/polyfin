package dlna

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/testdb"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// recorded is how many devices are recorded.
func recorded(t *testing.T, s *store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(t.Context(), "SELECT count(*) FROM dlna_devices").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// addUser adds a user named name.
func addUser(t *testing.T, s *store, name string) accounts.ID {
	t.Helper()
	var id accounts.ID
	if err := s.db.QueryRow(t.Context(), "INSERT INTO users (name, password_hash) VALUES ($1, 'x') RETURNING id", name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Two administrators change different fields before either write can
// finish. Blocking must stop the viewer assigned by the first change.
func TestDLNAConcurrentDeviceChangesKeepBothFields(t *testing.T) {
	t.Parallel()
	s := newStore(migrated.New(t))
	ctx := t.Context()
	alex, sam := addUser(t, s, "alex"), addUser(t, s, "sam")
	device, err := s.seen(ctx, Sighting{Address: "192.168.1.23"}, &alex, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	hold := testdb.HoldRows(t, s.db, "SELECT id FROM dlna_devices WHERE id = $1 FOR UPDATE", device.ID)
	type result struct {
		stopped *accounts.ID
		err     error
	}
	change := func(changes DeviceChanges, waiting int) <-chan result {
		t.Helper()
		done := make(chan result, 1)
		go func() {
			_, stopped, err := s.update(ctx, device.ID, changes)
			done <- result{stopped, err}
		}()
		hold.AwaitWaiting(func(n int) bool { return n == waiting })
		return done
	}
	assign := change(DeviceChanges{User: new(&sam)}, 1)
	block := change(DeviceChanges{Blocked: new(true)}, 2)
	hold.Release()
	if r := <-assign; r.err != nil || r.stopped == nil || *r.stopped != alex {
		t.Errorf("reassignment stopped %v, want %v: %v", r.stopped, alex, r.err)
	}
	if r := <-block; r.err != nil || r.stopped == nil || *r.stopped != sam {
		t.Errorf("blocking stopped %v, want %v: %v", r.stopped, sam, r.err)
	}
	d, err := s.device(ctx, device.ID)
	if err != nil || !d.Blocked || d.User == nil || *d.User != sam {
		t.Errorf("stored device after both changes: %+v, %v", d, err)
	}
	if _, stopped, err := s.update(ctx, device.ID, DeviceChanges{Blocked: new(true)}); err != nil || stopped != nil {
		t.Errorf("repeating the block stopped another playback: %v, %v", stopped, err)
	}
}

// A host that takes address after address is served at each, with the
// choices of new devices, and fills neither the table nor the memory:
// Polyfin records newDevicesAtOnce at once, then one every newDeviceEvery.
// A device served before it was recorded is told from the others, keeps
// its ID until then, and is recorded at a later request once there is
// room.
func TestNewDevicesAreRecordedAtAPace(t *testing.T) {
	t.Parallel()
	s := newStore(migrated.New(t))
	ctx := t.Context()
	alex := addUser(t, s, "alex")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var served []Device
	for n := range newDevicesAtOnce + maxKept {
		device, err := s.seen(ctx, Sighting{Address: fmt.Sprintf("192.168.%d.%d", n/250, n%250+1)}, &alex, now)
		if err != nil {
			t.Fatalf("device %d: %v", n+1, err)
		}
		if device.Blocked || device.User == nil || *device.User != alex {
			t.Fatalf("device %d: %+v", n+1, device)
		}
		served = append(served, device)
	}
	if n := recorded(t, s); n != newDevicesAtOnce {
		t.Errorf("devices recorded at once: %d", n)
	}
	if n := s.kept.Len(); n > maxKept {
		t.Errorf("devices kept in memory: %d", n)
	}
	waiting := served[len(served)-1]
	if waiting.ID == served[len(served)-2].ID || waiting.ID == (accounts.ID{}) {
		t.Errorf("two devices not recorded yet share an ID: %v", waiting.ID)
	}
	again, err := s.seen(ctx, Sighting{Address: waiting.Address}, &alex, now.Add(lastSeenEvery))
	if err != nil || again.ID != waiting.ID {
		t.Errorf("a device not recorded yet, seen again while there is no room: %v %v", again.ID, err)
	}
	device, err := s.seen(ctx, Sighting{Address: waiting.Address, Name: "Living room"}, &alex, now.Add(newDeviceEvery))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.device(ctx, device.ID)
	if err != nil || stored.Address != waiting.Address || stored.Name != "Living room" || stored.User == nil || *stored.User != alex {
		t.Errorf("the device once there is room: %+v %v", stored, err)
	}
}

// Past maxDevices recorded, a new device is served as if recorded, and is
// recorded once the cleanup made room.
func TestNewDevicesWaitForRoom(t *testing.T) {
	t.Parallel()
	s := newStore(migrated.New(t))
	ctx := t.Context()
	if _, err := s.db.Exec(ctx, `INSERT INTO dlna_devices (address, last_seen)
		SELECT '10.0.' || (n / 250) || '.' || (n % 250), '2025-01-01' FROM generate_series(0, $1 - 1) AS n`, maxDevices); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	device, err := s.seen(ctx, Sighting{Address: "192.168.1.20"}, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.device(ctx, device.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a new device recorded past the most: %v", err)
	}
	if forgotten, err := s.forgetUnseen(ctx, now.Add(-UnseenFor), nil); err != nil || forgotten != maxDevices {
		t.Fatalf("forgotten: %d %v", forgotten, err)
	}
	device, err = s.seen(ctx, Sighting{Address: "192.168.1.20"}, nil, now.Add(lastSeenEvery))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.device(ctx, device.ID); err != nil {
		t.Errorf("the device once the cleanup made room: %v", err)
	}
}

// The cleanup forgets the devices long unseen that keep the choices of new
// devices, and none an administrator chose otherwise for, nor any seen
// lately.
func TestTheCleanupForgetsUnseenDevicesKeepingTheChoicesOfNewOnes(t *testing.T) {
	t.Parallel()
	s := newStore(migrated.New(t))
	ctx := t.Context()
	alex, sam := addUser(t, s, "alex"), addUser(t, s, "sam")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	old, recent := now.Add(-UnseenFor-time.Hour), now.Add(-UnseenFor+time.Hour)
	for _, d := range []struct {
		address string
		user    *accounts.ID
		blocked bool
		profile string
		seen    time.Time
	}{
		{"192.168.1.1", &alex, false, "", old},
		{"192.168.1.2", &alex, false, "", recent},
		{"192.168.1.3", &alex, true, "", old},
		{"192.168.1.4", &alex, false, BuiltinPrefix + "Generic", old},
		{"192.168.1.5", &sam, false, "", old},
		{"192.168.1.6", nil, false, "", old},
	} {
		if _, err := s.db.Exec(ctx, "INSERT INTO dlna_devices (address, user_id, blocked, profile, last_seen) VALUES ($1, $2, $3, $4, $5)",
			d.address, d.user, d.blocked, d.profile, d.seen); err != nil {
			t.Fatal(err)
		}
	}
	if forgotten, err := s.forgetUnseen(ctx, now.Add(-UnseenFor), &alex); err != nil || forgotten != 1 {
		t.Errorf("forgotten: %d %v", forgotten, err)
	}
	devices, err := s.list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, d := range devices {
		kept = append(kept, d.Address)
	}
	slices.Sort(kept)
	if want := []string{"192.168.1.2", "192.168.1.3", "192.168.1.4", "192.168.1.5", "192.168.1.6"}; !slices.Equal(kept, want) {
		t.Errorf("devices kept: %v", kept)
	}
}
