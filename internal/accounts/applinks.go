package accounts

import (
	"context"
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

// The kinds of app links: AppLinkIPTV opens a user's playlist and guide for
// IPTV apps, and the streams of the playlist's channels; AppLinkStremio a
// user's addon for Stremio and Nuvio apps, and its streams.
const (
	AppLinkIPTV    = "iptv"
	AppLinkStremio = "stremio"
)

// AppLinkKinds are the kinds a link may be of.
var AppLinkKinds = []string{AppLinkIPTV, AppLinkStremio}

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
}

const appLinkColumns = "id, user_id, kind, name, created_at, last_used_at"

func scanAppLink(row pgx.Row, more ...any) (AppLink, error) {
	var link AppLink
	err := row.Scan(append([]any{&link.ID, &link.User, &link.Kind, &link.Name, &link.CreatedAt, &link.LastUsedAt}, more...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return link, ErrNotFound
	}
	return link, err
}

// MayLinkApps reports whether user may have app links of kind now: the
// user is neither disabled nor ended, and for AppLinkIPTV, the server's
// IPTV playlists are on and the user may have them and Live TV; for
// AppLinkStremio, the server's Stremio addon is on and the user may have
// it.
func (s *Store) MayLinkApps(user User, kind string) bool {
	if user.Refused(s.now()) {
		return false
	}
	switch kind {
	case AppLinkIPTV:
		return s.Settings().IptvPlaylists && user.IptvPlaylists && user.LiveTv
	case AppLinkStremio:
		return s.Settings().StremioAddon && user.StremioAddon
	}
	return false
}

// CreateAppLink makes a link of kind for user, named name, and returns it
// with its token, given this once. The user must be allowed links of the
// kind (see MayLinkApps), ErrAppLinksOff otherwise, and have fewer than
// MaxAppLinks of them, ErrTooManyAppLinks otherwise.
func (s *Store) CreateAppLink(ctx context.Context, user ID, kind, name string) (AppLink, string, error) {
	name = strings.TrimSpace(name)
	if !slices.Contains(AppLinkKinds, kind) || name == "" || utf8.RuneCountInString(name) > maxNameLength ||
		strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return AppLink{}, "", ErrInvalidAppLink
	}
	secret, hash := newLinkSecret()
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
		created, err = scanAppLink(tx.QueryRow(ctx, "INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, $2, $3, $4) RETURNING "+
			appLinkColumns, user, kind, name, hash[:]))
		return err
	})
	if err != nil {
		return AppLink{}, "", err
	}
	return created, linkToken(created.ID, secret), nil
}

// AppLinks lists the links of kind of user, the newest first.
func (s *Store) AppLinks(ctx context.Context, user ID, kind string) ([]AppLink, error) {
	rows, err := s.db.Query(ctx, "SELECT "+appLinkColumns+" FROM app_links WHERE user_id = $1 AND kind = $2 ORDER BY created_at DESC, id",
		user, kind)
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
// are now, and records its use at most once a minute. ErrAppLinkUnknown
// reports a token that is no link's of kind; ErrAppLinksOff a link its
// user may no longer have (see MayLinkApps).
func (s *Store) AppLinkByToken(ctx context.Context, kind, token string) (AppLink, User, error) {
	id, secret, ok := parseLinkToken(token)
	if !ok {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	var stored []byte
	link, err := scanAppLink(s.db.QueryRow(ctx, "SELECT "+appLinkColumns+", secret_hash FROM app_links WHERE id = $1", id), &stored)
	if errors.Is(err, ErrNotFound) {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	if err != nil {
		return AppLink{}, User{}, err
	}
	// The secret is compared before the kind: a link of another kind is
	// refused as an unknown one, telling nothing more.
	if !secretMatches(secret, stored) || link.Kind != kind {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	user, err := s.User(ctx, link.User)
	if errors.Is(err, ErrNotFound) {
		return AppLink{}, User{}, ErrAppLinkUnknown
	}
	if err != nil {
		return AppLink{}, User{}, err
	}
	if !s.MayLinkApps(user, kind) {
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
		AND (u.is_disabled OR l.kind = 'iptv' AND NOT (u.live_tv AND u.iptv_playlists) OR l.kind = 'stremio' AND NOT u.stremio_addon)`, users)
	return err
}
