package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// An app link lets an app that cannot sign in reach some of a user's
// things, at addresses holding the link's token (see linkToken): its kind
// names the routes it opens, and no other route takes it. Only the hash of
// its token's secret is kept, compared in constant time; the token is
// given once, when the link is made. A link stands while its user may have
// links of its kind (see MayLinkApps): it is refused at once otherwise, and
// deleted with the change that took that away (see endAppLinks), with the
// user's account, and when it is revoked.
//
// A link of the subsonic kind is an app password: a Subsonic app signs in
// with the user's name and the password, 16 symbols a remote's keyboard
// types (see newAppPassword), sent as it is or hashed with a salt of the
// app's (see AppLinkBySaltedPassword), which needs the password itself. Its
// hash, the SHA-256 of the password, finds it; the password is kept too,
// sealed with the server's secret key as the other stored secrets are.
//
// A link of the xtream kind is a user name and a password, which Xtream
// apps sign in with (see AppLinkByXtream): both generated, the user name
// unique among links, the password kept as the hash of a token's secret.

// The kinds of app links: AppLinkIPTV opens a user's playlist and guide for
// IPTV apps, and the streams of the playlist's channels; AppLinkStremio a
// user's addon for Stremio and Nuvio apps, and its streams;
// AppLinkSubsonic is an app password, which opens the Subsonic API to
// music apps; AppLinkXtream opens the Xtream API to IPTV apps, with the
// user's channels, movies and series, and their streams.
const (
	AppLinkIPTV     = "iptv"
	AppLinkStremio  = "stremio"
	AppLinkSubsonic = "subsonic"
	AppLinkXtream   = "xtream"
)

// AppLinkKinds are the kinds a link may be of.
var AppLinkKinds = []string{AppLinkIPTV, AppLinkStremio, AppLinkSubsonic, AppLinkXtream}

// MaxAppLinks bounds the links of each kind a user keeps at once.
const MaxAppLinks = 20

var (
	// ErrInvalidAppLink reports a kind not among AppLinkKinds, or a name
	// that is empty, longer than maxNameLength or unprintable.
	ErrInvalidAppLink = errors.New("invalid app link")
	// ErrTooManyAppLinks refuses one more link to a user who has
	// MaxAppLinks of its kind.
	ErrTooManyAppLinks = errors.New("too many app links")
	// ErrAppLinksOff refuses to make a link while its user may not have
	// links of its kind, and every such link meanwhile.
	ErrAppLinksOff = errors.New("app links are off")
	// ErrAppLinkUnknown reports a token that is no link's of the kind
	// asked: unknown, revoked, or of another kind.
	ErrAppLinkUnknown = errors.New("unknown app link")
)

// AppLink is a link of User's, of Kind, named Name after the device of the
// app it was given to.
type AppLink struct {
	ID        ID
	User      ID
	Kind      string
	Name      string
	CreatedAt time.Time
	// LastUsedAt is when it last opened a route, to the minute; nil when
	// it never did.
	LastUsedAt *time.Time
	// UserName is the user name of a link of the xtream kind, empty for
	// the other kinds.
	UserName string
}

const appLinkColumns = "id, user_id, kind, name, created_at, last_used_at, coalesce(user_name, '')"

func scanAppLink(row pgx.Row, more ...any) (AppLink, error) {
	var link AppLink
	err := row.Scan(append([]any{&link.ID, &link.User, &link.Kind, &link.Name, &link.CreatedAt, &link.LastUsedAt, &link.UserName}, more...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return link, ErrNotFound
	}
	return link, err
}

// MayLinkApps reports whether user may have app links of kind now: the
// user is neither disabled nor ended, and for AppLinkIPTV and
// AppLinkXtream alike, the server's IPTV playlists are on and the user
// may have them and Live TV; for AppLinkStremio, the server's Stremio
// addon is on and the user may have it; for AppLinkSubsonic, the
// server's Subsonic API is on and the user may make app passwords.
func (s *Store) MayLinkApps(user User, kind string) bool {
	if user.Refused(s.now()) {
		return false
	}
	switch kind {
	case AppLinkIPTV, AppLinkXtream:
		return s.Settings().IptvPlaylists && user.IptvPlaylists && user.LiveTv
	case AppLinkStremio:
		return s.Settings().StremioAddon && user.StremioAddon
	case AppLinkSubsonic:
		return s.Settings().SubsonicApps && user.SubsonicApps
	}
	return false
}

// The user names and passwords of links of the xtream kind are typed on
// TVs' remotes: lower-case letters and digits, without those read as
// another (0, 1, i, l, o). A user name holds xtreamUserNameLength of them,
// about 40 bits, enough to be unique among links; a password
// xtreamPasswordLength, about 79 bits, out of reach of guessing by
// themselves: the limit of failures, which a valid sign-in passes, does
// not slow it.
const (
	xtreamAlphabet       = "abcdefghjkmnpqrstuvwxyz23456789"
	xtreamUserNameLength = 8
	xtreamPasswordLength = 16
)

// xtreamText makes n random characters of xtreamAlphabet.
func xtreamText(n int) string {
	text := make([]byte, n)
	for i := range text {
		// A byte below the largest multiple of the alphabet's length
		// picks a character evenly.
		for {
			var b [1]byte
			_, _ = rand.Read(b[:])
			if limit := 256 - 256%len(xtreamAlphabet); int(b[0]) < limit {
				text[i] = xtreamAlphabet[int(b[0])%len(xtreamAlphabet)]
				break
			}
		}
	}
	return string(text)
}

// XtreamShaped reports whether text has the shape of an Xtream sign-in's
// user name or password, in any letter case: what a log line must not
// hold (see the jellyfin package's pathShape).
func XtreamShaped(text string) bool {
	return (len(text) == xtreamUserNameLength || len(text) == xtreamPasswordLength) &&
		strings.Trim(strings.ToLower(text), xtreamAlphabet) == ""
}

// CreateAppLink makes a link of kind for user, named name, and returns it
// with its token, given this once: for a link of the xtream kind, its
// password, its user name being the link's UserName. The user must be
// allowed links of the kind (see MayLinkApps), ErrAppLinksOff otherwise,
// and have fewer than MaxAppLinks of them, ErrTooManyAppLinks otherwise.
// An app password keeps its token sealed.
func (s *Store) CreateAppLink(ctx context.Context, user ID, kind, name string) (AppLink, string, error) {
	name = strings.TrimSpace(name)
	if !slices.Contains(AppLinkKinds, kind) || name == "" || utf8.RuneCountInString(name) > maxNameLength ||
		strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return AppLink{}, "", ErrInvalidAppLink
	}
	secret, hash := newLinkSecret()
	id := newLinkID()
	token := linkToken(id, secret)
	var password *string
	if kind == AppLinkSubsonic {
		token = newAppPassword()
		hash = sha256.Sum256([]byte(token))
		password = new(s.box.Seal(token))
	}
	if kind == AppLinkXtream {
		token = xtreamText(xtreamPasswordLength)
		hash = sha256.Sum256([]byte(token))
	}
	// A user name another link has is drawn again: about one in a billion
	// with a thousand links.
	for attempt := 0; ; attempt++ {
		var userName *string
		if kind == AppLinkXtream {
			userName = new(xtreamText(xtreamUserNameLength))
		}
		created, err := s.insertAppLink(ctx, id, user, kind, name, hash[:], password, userName)
		if kind == AppLinkXtream && uniqueViolation(err) && attempt < 3 {
			continue
		}
		if err != nil {
			return AppLink{}, "", err
		}
		return created, token, nil
	}
}

// insertAppLink saves a new link, with the hash of its secret, its sealed
// password and its user name, each nil for a kind without one.
func (s *Store) insertAppLink(ctx context.Context, id, user ID, kind, name string, hash []byte, password, userName *string) (AppLink, error) {
	var created AppLink
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// The user is read, and kept, while the link is saved: a link is
		// never made by a user who just lost the right to, and two links
		// made at once count each other.
		owner, err := scanUser(tx.QueryRow(ctx, "SELECT "+userColumns+" FROM users WHERE id = $1 FOR UPDATE", user))
		if err != nil {
			return err
		}
		if !s.MayLinkApps(owner, kind) {
			return ErrAppLinksOff
		}
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM app_links WHERE user_id = $1 AND kind = $2", user, kind).Scan(&count); err != nil {
			return err
		}
		if count >= MaxAppLinks {
			return ErrTooManyAppLinks
		}
		created, err = scanAppLink(tx.QueryRow(ctx, "INSERT INTO app_links (id, user_id, kind, name, secret_hash, password, user_name) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING "+
			appLinkColumns, id, user, kind, name, hash, password, userName))
		return err
	})
	return created, err
}

// newLinkID makes the identifier of a new link, a random UUID, before it
// is stored: an app password's token, which holds it, is sealed with it.
func newLinkID() ID {
	var id ID
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return id
}

// AppLinks lists the links of user of the kinds given, the newest first.
func (s *Store) AppLinks(ctx context.Context, user ID, kinds ...string) ([]AppLink, error) {
	rows, err := s.db.Query(ctx, "SELECT "+appLinkColumns+" FROM app_links WHERE user_id = $1 AND kind = ANY($2) ORDER BY created_at DESC, id",
		user, kinds)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (AppLink, error) { return scanAppLink(row) })
}

// RevokeAppLink deletes a link of kind, owner's only unless nil, and
// returns it as it was: the next request with its token is refused, and a
// stream it plays ends within a recheck. Another user's link, or one of
// another kind, is ErrNotFound, as an unknown one.
func (s *Store) RevokeAppLink(ctx context.Context, id ID, kind string, owner *ID) (AppLink, error) {
	return scanAppLink(s.db.QueryRow(ctx, "DELETE FROM app_links WHERE id = $1 AND kind = $2 AND ($3::uuid IS NULL OR user_id = $3) RETURNING "+
		appLinkColumns, id, kind, owner))
}

// WellFormedAppLinkToken reports whether token has the shape of an app
// link's token, whether or not a link bears it.
func WellFormedAppLinkToken(token string) bool {
	_, _, ok := parseLinkToken(token)
	return ok
}

// AppLinkByToken returns the link of kind token is, with its user as they
// are now, and records its use at most once a minute. An app password is
// taken in any letter case, with or without spaces or hyphens.
// ErrAppLinkUnknown reports a token that is no link's of kind;
// ErrAppLinksOff a link its user may no longer have (see MayLinkApps).
func (s *Store) AppLinkByToken(ctx context.Context, kind, token string) (AppLink, User, error) {
	if kind == AppLinkSubsonic {
		return s.AppLinkByPassword(ctx, kind, "", token)
	}
	id, secret, ok := parseLinkToken(token)
	if !ok {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	var stored []byte
	link, err := scanAppLink(s.db.QueryRow(ctx, "SELECT "+appLinkColumns+", secret_hash FROM app_links WHERE id = $1", id), &stored)
	// The secret is compared before the kind: a link of another kind is
	// refused as an unknown one, telling nothing more.
	if err == nil && (!secretMatches(secret, stored) || link.Kind != kind) {
		err = ErrNotFound
	}
	return s.linkOfUser(ctx, link, err)
}

// AppLinkByPassword returns the app password of kind (AppLinkSubsonic)
// password is, of the user named name in any letter case, any user's when
// name is empty, as AppLinkByToken does: found by its hash, so that it
// needs no key to open the sealed copy.
func (s *Store) AppLinkByPassword(ctx context.Context, kind, name, password string) (AppLink, User, error) {
	canonical, ok := CanonicalAppPassword(password)
	if !ok || kind != AppLinkSubsonic {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	hash := sha256.Sum256([]byte(canonical))
	link, err := scanAppLink(s.db.QueryRow(ctx, `SELECT l.id, l.user_id, l.kind, l.name, l.created_at, l.last_used_at, coalesce(l.user_name, '') FROM app_links l JOIN users u ON u.id = l.user_id
		WHERE l.kind = $1 AND l.secret_hash = $2 AND ($3 = '' OR lower(u.name) = lower($3))`, kind, hash[:], strings.TrimSpace(name)))
	return s.linkOfUser(ctx, link, err)
}

// xtreamDecoy is compared with the password given for a user name no link
// has, so that it is refused in the time a wrong password takes.
var xtreamDecoy = sha256.Sum256([]byte("xtream"))

// AppLinkByXtream returns the link of the xtream kind whose user name and
// password an app signed in with, in any letter case, as AppLinkByToken
// does. ErrAppLinkUnknown reports a user name no such link has or a wrong
// password, alike; ErrAppLinksOff a link its user may no longer have.
func (s *Store) AppLinkByXtream(ctx context.Context, userName, password string) (AppLink, User, error) {
	userName, password = strings.ToLower(userName), strings.ToLower(password)
	if len(userName) != xtreamUserNameLength || len(password) > 2*xtreamPasswordLength {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	var stored []byte
	link, err := scanAppLink(s.db.QueryRow(ctx, "SELECT "+appLinkColumns+", secret_hash FROM app_links WHERE user_name = $1 AND kind = $2",
		userName, AppLinkXtream), &stored)
	switch {
	case errors.Is(err, ErrNotFound):
		hash := sha256.Sum256([]byte(password))
		_ = subtle.ConstantTimeCompare(hash[:], xtreamDecoy[:])
	case err == nil && !secretMatches([]byte(password), stored):
		err = ErrNotFound
	}
	return s.linkOfUser(ctx, link, err)
}

// AppLinkByID returns the link of kind id names, with its user as they are
// now, as AppLinkByToken does: a stream rechecks with it the link it
// started with.
func (s *Store) AppLinkByID(ctx context.Context, kind string, id ID) (AppLink, User, error) {
	link, err := scanAppLink(s.db.QueryRow(ctx, "SELECT "+appLinkColumns+" FROM app_links WHERE id = $1 AND kind = $2", id, kind))
	return s.linkOfUser(ctx, link, err)
}

// AppLinkBySaltedPassword returns the app password of kind (AppLinkSubsonic)
// of the user named name, in any letter case, that matches tells is the
// one an app signed in with, as AppLinkByToken does. matches is given each
// of the user's app passwords, opened with the server's secret key; one
// the key cannot open matches nothing. ErrAppLinkUnknown reports no such
// user, or no app password of theirs that matches, alike: one query reads
// the app passwords whether or not the name is a user's, and matches is
// given the store's decoy, opened as theirs are and its answer ignored, in
// place of each of the MaxAppLinks the user lacks, so that the time tells
// nothing of the name.
func (s *Store) AppLinkBySaltedPassword(ctx context.Context, kind, name string, matches func(password string) bool) (AppLink, User, error) {
	rows, err := s.db.Query(ctx, "SELECT "+appLinkColumns+", password FROM app_links WHERE user_id = (SELECT u.id FROM users u WHERE lower(u.name) = lower($1)) AND kind = $2 AND password IS NOT NULL",
		strings.TrimSpace(name), kind)
	if err != nil {
		return AppLink{}, User{}, err
	}
	type sealed struct {
		link     AppLink
		password string
	}
	links, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (sealed, error) {
		var l sealed
		var err error
		l.link, err = scanAppLink(row, &l.password)
		return l, err
	})
	if err != nil {
		return AppLink{}, User{}, err
	}
	for _, l := range links {
		password, err := s.box.Open(l.password)
		if err == nil && matches(password) {
			return s.linkOfUser(ctx, l.link, nil)
		}
	}
	for range MaxAppLinks - len(links) {
		decoy, _ := s.box.Open(s.appPasswordDecoy)
		_ = matches(decoy)
	}
	return AppLink{}, User{}, ErrAppLinkUnknown
}

// linkOfUser returns link, read with err, with its user as they are now,
// once it opened a route (see openedAppLink): ErrAppLinkUnknown when
// either is gone.
func (s *Store) linkOfUser(ctx context.Context, link AppLink, err error) (AppLink, User, error) {
	if errors.Is(err, ErrNotFound) {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	if err != nil {
		return AppLink{}, User{}, err
	}
	user, err := s.User(ctx, link.User)
	if errors.Is(err, ErrNotFound) {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	if err != nil {
		return AppLink{}, User{}, err
	}
	return s.openedAppLink(ctx, link, user)
}

// appPasswordSymbols are the symbols of an app password: the digits and
// the lower-case letters but i, l, o and u, which look like others.
const appPasswordSymbols = "0123456789abcdefghjkmnpqrstvwxyz"

// appPasswordLength is the length of an app password: 16 of 32 symbols
// are 80 random bits.
const appPasswordLength = 16

// newAppPassword makes an app password, as Polyfin keeps it.
func newAppPassword() string {
	password := make([]byte, appPasswordLength)
	_, _ = rand.Read(password)
	for i, b := range password {
		password[i] = appPasswordSymbols[b&31]
	}
	return string(password)
}

// CanonicalAppPassword is an app password as Polyfin keeps it, given in
// any letter case, with or without spaces or hyphens; false when given
// cannot be one.
func CanonicalAppPassword(given string) (string, bool) {
	if len(given) > 4*appPasswordLength {
		return "", false
	}
	password := make([]byte, 0, appPasswordLength)
	for _, r := range strings.ToLower(given) {
		switch {
		case r == ' ' || r == '-':
		case r < utf8.RuneSelf && strings.IndexByte(appPasswordSymbols, byte(r)) >= 0:
			password = append(password, byte(r))
		default:
			return "", false
		}
	}
	return string(password), len(password) == appPasswordLength
}

// GroupedAppPassword is an app password as Polyfin shows it, in four
// groups of four symbols.
func GroupedAppPassword(password string) string {
	if len(password) != appPasswordLength {
		return password
	}
	return password[:4] + " " + password[4:8] + " " + password[8:12] + " " + password[12:]
}

// AppPasswordForms are the forms an app may hash an app password in, as
// it is kept and as it is shown, each in lower and upper case.
func AppPasswordForms(password string) [4]string {
	grouped := GroupedAppPassword(password)
	return [4]string{password, grouped, strings.ToUpper(password), strings.ToUpper(grouped)}
}

// openedAppLink returns link of user once it opened a route: ErrAppLinksOff
// when its user may no longer have it (see MayLinkApps), else the link,
// its use recorded at most once a minute.
func (s *Store) openedAppLink(ctx context.Context, link AppLink, user User) (AppLink, User, error) {
	if !s.MayLinkApps(user, link.Kind) {
		return link, user, ErrAppLinksOff
	}
	now := s.now()
	if link.LastUsedAt == nil || now.Sub(*link.LastUsedAt) >= activityResolution {
		if _, err := s.db.Exec(ctx, "UPDATE app_links SET last_used_at = $2 WHERE id = $1", link.ID, now); err != nil {
			return AppLink{}, User{}, err
		}
		link.LastUsedAt = &now
	}
	return link, user, nil
}

// endAppLinks deletes the links of users that they may no longer have
// for good: a disabled user's, and those of the kinds whose permissions
// they lost. The server's setting and an account's end refuse links
// without deleting them.
func endAppLinks(ctx context.Context, tx pgx.Tx, users ...ID) error {
	if len(users) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM app_links l USING users u WHERE u.id = l.user_id AND l.user_id = ANY($1)
		AND (u.is_disabled OR l.kind IN ('iptv', 'xtream') AND NOT (u.live_tv AND u.iptv_playlists) OR l.kind = 'stremio' AND NOT u.stremio_addon
			OR l.kind = 'subsonic' AND NOT u.subsonic_apps)`, users)
	return err
}
