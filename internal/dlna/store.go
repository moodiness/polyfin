package dlna

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/cache"
)

// Device is a DLNA device seen on the local network, by its address.
type Device struct {
	ID      accounts.ID
	Address string
	// Name, Manufacturer and Model are what its description or its
	// requests announce.
	Name, Manufacturer, Model string
	// UserAgent and ClientInfo are the User-Agent and X-AV-Client-Info
	// headers of its latest request.
	UserAgent, ClientInfo string
	// User is the user whose libraries it shows; nil, no one's.
	User    *accounts.ID
	Blocked bool
	// Profile forces a profile: BuiltinPrefix and a built-in profile's name,
	// or an added profile's ID; empty, it is chosen from what the device
	// sends.
	Profile   string
	FirstSeen time.Time
	LastSeen  time.Time
	// revision identifies the device settings read for a request.
	revision uint64
}

// BuiltinPrefix starts Device.Profile for a built-in profile.
const BuiltinPrefix = "builtin:"

// Sighting is what a device announced, at an address.
type Sighting struct {
	Address                   string
	Name, Manufacturer, Model string
	UserAgent, ClientInfo     string
}

// StoredProfile is a profile an administrator added.
type StoredProfile struct {
	ID        accounts.ID
	Name      string
	XML       string
	CreatedAt time.Time
	Profile   Profile
}

var (
	// ErrNotFound reports a device or a profile that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrUnknownProfile reports a device forced to a profile that does not
	// exist.
	ErrUnknownProfile = errors.New("unknown DLNA profile")
	// ErrUnknownUser reports a device given a user that does not exist.
	ErrUnknownUser = errors.New("unknown user")
)

// lastSeenEvery is how often a device's last sighting is written while it
// keeps sending requests.
const lastSeenEvery = time.Minute

// Devices seen for the first time are recorded newDevicesAtOnce at once,
// then one every newDeviceEvery, maxDevices in all: past them, a new
// device is served as if recorded, with the choices of new devices, and
// is recorded at one of its next requests once there is room. A host that
// takes address after address so neither fills the table nor turns any
// device away.
const (
	newDevicesAtOnce = 32
	newDeviceEvery   = 2 * time.Minute
	maxDevices       = 4096
)

// maxKept bounds the devices kept in memory, by address: the least
// recently seen give way.
const maxKept = 512

// UnseenFor is how long a device keeping the choices of new devices stays
// recorded unseen (see Service.ForgetUnseenDevices).
const UnseenFor = 30 * 24 * time.Hour

// store keeps the devices and the added profiles.
type store struct {
	db *pgxpool.Pool
	// kept are the devices read or written lately, by address.
	kept *cache.Cache[string, keptDevice]
	// A sighting begun before an update may reach the cache after it.
	// Its revision then no longer matches, even on a cache hit.
	revision atomic.Uint64
	// mu guards room, the devices seen for the first time that may be
	// recorded now, as counted at refilled.
	mu       sync.Mutex
	room     int
	refilled time.Time
}

// keptDevice is a device kept in memory, with when its sighting was last
// written.
type keptDevice struct {
	device  Device
	written time.Time
}

func newStore(db *pgxpool.Pool) *store {
	return &store{db: db, kept: cache.New[string, keptDevice](maxKept, lastSeenEvery), room: newDevicesAtOnce}
}

const deviceColumns = "id, address, name, manufacturer, model, user_agent, client_info, user_id, blocked, profile, first_seen, last_seen"

func scanDevice(row pgx.Row, extra ...any) (Device, error) {
	var d Device
	fields := []any{&d.ID, &d.Address, &d.Name, &d.Manufacturer, &d.Model, &d.UserAgent, &d.ClientInfo, &d.User, &d.Blocked, &d.Profile,
		&d.FirstSeen, &d.LastSeen}
	err := row.Scan(append(fields, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// clip cuts text to max bytes, on a character boundary, without control
// characters.
func clip(text string, max int) string {
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(text))
	for len(text) > max {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return text
}

// seen records a sighting: a device seen for the first time shows the
// libraries of newUser, recorded at the pace newDevicesAtOnce sets; a
// known one keeps its user, and takes the names it announces now when it
// announces any. The sighting is written at most every lastSeenEvery when
// nothing changed.
func (s *store) seen(ctx context.Context, sighting Sighting, newUser *accounts.ID, now time.Time) (Device, error) {
	sighting.Name, sighting.Manufacturer, sighting.Model = clip(sighting.Name, 256), clip(sighting.Manufacturer, 256), clip(sighting.Model, 256)
	sighting.UserAgent, sighting.ClientInfo = clip(sighting.UserAgent, 512), clip(sighting.ClientInfo, 512)
	revision := s.revision.Load()
	known, ok := s.kept.Get(sighting.Address)
	if ok && known.device.revision == revision && now.Sub(known.written) < lastSeenEvery &&
		(sighting.Name == "" || sighting.Name == known.device.Name) && (sighting.Model == "" || sighting.Model == known.device.Model) &&
		(sighting.Manufacturer == "" || sighting.Manufacturer == known.device.Manufacturer) &&
		(sighting.UserAgent == "" || sighting.UserAgent == known.device.UserAgent) &&
		(sighting.ClientInfo == "" || sighting.ClientInfo == known.device.ClientInfo) {
		return known.device, nil
	}
	device, err := scanDevice(s.db.QueryRow(ctx, `
		UPDATE dlna_devices SET
			name = COALESCE(NULLIF($2, ''), name),
			manufacturer = COALESCE(NULLIF($3, ''), manufacturer),
			model = COALESCE(NULLIF($4, ''), model),
			user_agent = COALESCE(NULLIF($5, ''), user_agent),
			client_info = COALESCE(NULLIF($6, ''), client_info),
			last_seen = $7
		WHERE address = $1
		RETURNING `+deviceColumns, sighting.Address, sighting.Name, sighting.Manufacturer, sighting.Model, sighting.UserAgent,
		sighting.ClientInfo, now))
	if errors.Is(err, ErrNotFound) {
		device, err = s.record(ctx, sighting, newUser, now)
	}
	if err != nil {
		return Device{}, err
	}
	device.revision = revision
	s.kept.Put(device.Address, keptDevice{device: device, written: now})
	return device, nil
}

// record records the device of a sighting seen for the first time, when
// there is room for it. Otherwise, it returns the device as it would be
// recorded, under an ID made of its address, so that two such devices'
// plays stay apart.
func (s *store) record(ctx context.Context, sighting Sighting, newUser *accounts.ID, now time.Time) (Device, error) {
	if s.takeRoom(now) {
		device, err := scanDevice(s.db.QueryRow(ctx, `
			INSERT INTO dlna_devices (address, name, manufacturer, model, user_agent, client_info, user_id, first_seen, last_seen)
			SELECT $1, $2, $3, $4, $5, $6, (SELECT id FROM users WHERE id = $7), $8::timestamptz, $8::timestamptz
			WHERE (SELECT count(*) FROM dlna_devices) < $9
			ON CONFLICT (address) DO UPDATE SET
				name = COALESCE(NULLIF(EXCLUDED.name, ''), dlna_devices.name),
				manufacturer = COALESCE(NULLIF(EXCLUDED.manufacturer, ''), dlna_devices.manufacturer),
				model = COALESCE(NULLIF(EXCLUDED.model, ''), dlna_devices.model),
				user_agent = COALESCE(NULLIF(EXCLUDED.user_agent, ''), dlna_devices.user_agent),
				client_info = COALESCE(NULLIF(EXCLUDED.client_info, ''), dlna_devices.client_info),
				last_seen = EXCLUDED.last_seen
			RETURNING `+deviceColumns, sighting.Address, sighting.Name, sighting.Manufacturer, sighting.Model, sighting.UserAgent,
			sighting.ClientInfo, newUser, now, maxDevices))
		if !errors.Is(err, ErrNotFound) {
			return device, err
		}
	}
	id := sha256.Sum256([]byte("dlna device " + sighting.Address))
	device := Device{ID: accounts.ID(id[:16]), Address: sighting.Address, Name: sighting.Name, Manufacturer: sighting.Manufacturer,
		Model: sighting.Model, UserAgent: sighting.UserAgent, ClientInfo: sighting.ClientInfo, FirstSeen: now, LastSeen: now}
	if newUser != nil {
		user := *newUser
		device.User = &user
	}
	return device, nil
}

// takeRoom takes the room of a device seen for the first time at now, and
// reports whether there was any: newDevicesAtOnce, one more coming back
// every newDeviceEvery.
func (s *store) takeRoom(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refilled.IsZero() || now.Before(s.refilled) {
		s.refilled = now
	}
	if back := now.Sub(s.refilled) / newDeviceEvery; back > 0 {
		s.room = int(min(newDevicesAtOnce, int64(s.room)+int64(back)))
		s.refilled = s.refilled.Add(back * newDeviceEvery)
	}
	if s.room == 0 {
		return false
	}
	s.room--
	return true
}

// forget drops what is kept of the devices, which an update changed.
func (s *store) forget() {
	s.revision.Add(1)
	s.kept.DeleteFunc(func(string, keptDevice) bool { return true })
}

// forgetUnseen deletes the devices unseen since before that keep the
// choices of new devices: newUser's libraries, no block and no forced
// profile. Seen again, they are recorded alike. It returns how many it
// deleted.
func (s *store) forgetUnseen(ctx context.Context, before time.Time, newUser *accounts.ID) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		DELETE FROM dlna_devices
		WHERE last_seen < $1 AND NOT blocked AND profile = '' AND user_id IS NOT DISTINCT FROM (SELECT id FROM users WHERE id = $2)`,
		before, newUser)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() > 0 {
		s.forget()
	}
	return tag.RowsAffected(), nil
}

// list returns the devices, the latest seen first.
func (s *store) list(ctx context.Context) ([]Device, error) {
	rows, err := s.db.Query(ctx, "SELECT "+deviceColumns+" FROM dlna_devices ORDER BY last_seen DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

// device returns the device of id.
func (s *store) device(ctx context.Context, id accounts.ID) (Device, error) {
	return scanDevice(s.db.QueryRow(ctx, "SELECT "+deviceColumns+" FROM dlna_devices WHERE id = $1", id))
}

// DeviceChanges are what an administrator changes of a device; nil fields
// are left as they are.
type DeviceChanges struct {
	// User is the user whose libraries it shows; a pointer to nil shows no
	// one's.
	User    **accounts.ID
	Blocked *bool
	Profile *string
}

// update changes a device and returns the previous viewer when the
// device can no longer play for them.
func (s *store) update(ctx context.Context, id accounts.ID, changes DeviceChanges) (Device, *accounts.ID, error) {
	if changes.Profile != nil && *changes.Profile != "" {
		if _, err := s.profileOf(ctx, *changes.Profile); err != nil {
			return Device{}, nil, err
		}
	}
	// Leave omitted fields to PostgreSQL. If another change holds the
	// row, both those fields and the viewer to stop must come from the
	// row as it stands after that change.
	var user, previous *accounts.ID
	if changes.User != nil {
		user = *changes.User
	}
	device, err := scanDevice(s.db.QueryRow(ctx, `
		UPDATE dlna_devices SET
			user_id = CASE WHEN $2 THEN $3 ELSE user_id END,
			blocked = COALESCE($4, blocked), profile = COALESCE($5, profile)
		WHERE id = $1 RETURNING `+deviceColumns+`,
			CASE WHEN NOT old.blocked AND (blocked OR old.user_id IS DISTINCT FROM user_id) THEN old.user_id END`,
		id, changes.User != nil, user, changes.Blocked, changes.Profile), &previous)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23503" {
		return Device{}, nil, ErrUnknownUser
	}
	if err != nil {
		return Device{}, nil, err
	}
	s.forget()
	return device, previous, nil
}

// remove forgets a device: seen again, it is new.
func (s *store) remove(ctx context.Context, id accounts.ID) error {
	tag, err := s.db.Exec(ctx, "DELETE FROM dlna_devices WHERE id = $1", id)
	s.forget()
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// profiles returns the added profiles, by name.
func (s *store) profiles(ctx context.Context) ([]StoredProfile, error) {
	rows, err := s.db.Query(ctx, "SELECT id, name, xml, created_at FROM dlna_profiles ORDER BY lower(name), id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	profiles := []StoredProfile{}
	for rows.Next() {
		var p StoredProfile
		if err := rows.Scan(&p.ID, &p.Name, &p.XML, &p.CreatedAt); err != nil {
			return nil, err
		}
		// Saved profiles were read when they were saved.
		p.Profile, _ = ParseProfile([]byte(p.XML))
		profiles = append(profiles, p)
	}
	return profiles, rows.Err()
}

// profileOf returns the profile a device's Profile names.
func (s *store) profileOf(ctx context.Context, name string) (Profile, error) {
	if builtin, ok := strings.CutPrefix(name, BuiltinPrefix); ok {
		for _, p := range builtins {
			if p.Name == builtin {
				return p, nil
			}
		}
		return Profile{}, ErrUnknownProfile
	}
	id, err := accounts.ParseID(name)
	if err != nil {
		return Profile{}, ErrUnknownProfile
	}
	p, err := s.profile(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Profile{}, ErrUnknownProfile
	}
	return p.Profile, err
}

// profile returns an added profile.
func (s *store) profile(ctx context.Context, id accounts.ID) (StoredProfile, error) {
	var p StoredProfile
	err := s.db.QueryRow(ctx, "SELECT id, name, xml, created_at FROM dlna_profiles WHERE id = $1", id).Scan(&p.ID, &p.Name, &p.XML, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	p.Profile, _ = ParseProfile([]byte(p.XML))
	return p, nil
}

// saveProfile adds a profile, or replaces the one of id when set.
func (s *store) saveProfile(ctx context.Context, id *accounts.ID, data []byte) (StoredProfile, error) {
	parsed, err := ParseProfile(data)
	if err != nil {
		return StoredProfile{}, err
	}
	p := StoredProfile{Name: parsed.Name, XML: string(data), Profile: parsed}
	if id == nil {
		err = s.db.QueryRow(ctx, "INSERT INTO dlna_profiles (name, xml) VALUES ($1, $2) RETURNING id, created_at", p.Name, p.XML).
			Scan(&p.ID, &p.CreatedAt)
	} else {
		err = s.db.QueryRow(ctx, "UPDATE dlna_profiles SET name = $2, xml = $3 WHERE id = $1 RETURNING id, created_at", *id, p.Name, p.XML).
			Scan(&p.ID, &p.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return StoredProfile{}, ErrNotFound
		}
	}
	return p, err
}

// removeProfile deletes an added profile; the devices forced to it choose
// theirs again.
func (s *store) removeProfile(ctx context.Context, id accounts.ID) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, "DELETE FROM dlna_profiles WHERE id = $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, "UPDATE dlna_devices SET profile = '' WHERE profile = $1", id.String()); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.forget()
	return nil
}
