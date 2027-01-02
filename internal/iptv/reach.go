package iptv

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// located downloads the parts of an account that want names, as fetch
// does, where the account is, and tells with the list where that is (see
// addons.Locate): a member's account, confined, is read from public
// addresses only; any other from the local network or from the internet,
// the network known for it first. A list that is a file of the server is
// on the server itself. What the list then names, its streams and logos,
// is reached as a source on that network may (see addons.Addon.Confined).
// An M3U list on the local network whose channels are all a tuner box's
// over RTSP asks the box its tuners (see boxTuners).
func (s *Service) located(ctx context.Context, account Account, confined bool, known addons.Network, want parts) (downloaded, error) {
	address := account.URL
	if account.Kind == addons.KindXtream {
		address = account.Server
	}
	list, network, err := addons.Locate(ctx, address, confined, known, func(confined bool) (downloaded, error) {
		return fetch(ctx, s.requester(), account, confined, want)
	})
	list.network = network
	if err != nil {
		return list, err
	}
	if account.Kind == addons.KindM3U && list.got.live && network != addons.NetworkPublic {
		list.box, list.boxTuners = boxTuners(ctx, s.client, list.entries)
	}
	return list, nil
}

// boxTuners tells whether the live channels of entries are all those of
// one tuner box over RTSP, and asks the box its tuners then: 0 when it
// does not tell or does not answer.
func boxTuners(ctx context.Context, client *stremio.Client, entries []Entry) (bool, int) {
	var box *url.URL
	for _, e := range entries {
		if e.Kind != "" {
			continue
		}
		parsed, err := url.Parse(e.URL)
		if err != nil || !rtspAddress(e.URL) || box != nil && !strings.EqualFold(parsed.Host, box.Host) {
			return false, 0
		}
		box = parsed
	}
	if box == nil {
		return false, 0
	}
	ctx, cancel := context.WithTimeout(ctx, boxWait)
	defer cancel()
	n, err := client.RTSPTuners(ctx, box.String())
	if err != nil {
		return true, 0
	}
	return true, n
}

// boxWait bounds the question of a box's tuners.
const boxWait = 10 * time.Second

// stored stores, in tx, what a download of source brought (see
// storeDownload), with where the list was read, which the source keeps
// (see addons.Store.SetNetwork), and logs what the list left out. An
// M3U list keeps the tuners of the box that serves all its channels as
// its connection limit, none when the box does not tell or the list is
// not one box's.
func (s *Service) stored(ctx context.Context, tx pgx.Tx, source addons.Addon, list downloaded, at time.Time) error {
	if list.lists > 0 {
		s.logger.Info("An IPTV list's entries that are channel lists of its own host were left out", "source", source.LogName(),
			"entries", list.lists)
	}
	if list.rtsp > 0 {
		s.logger.Info("An IPTV list read from the internet names channels over RTSP, which only a list on the local network may: they were left out",
			"source", source.LogName(), "channels", list.rtsp)
	}
	if err := s.addons.SetNetwork(ctx, tx, source.ID, list.network); err != nil {
		return err
	}
	if !list.xtream && list.tuner == nil && list.got.live {
		var tuners *int
		if list.box && list.boxTuners > 0 {
			tuners = &list.boxTuners
		}
		if _, err := tx.Exec(ctx, "UPDATE iptv_sources SET max_connections = $2, rtsp_tuners = $2::integer IS NOT NULL WHERE addon_id = $1",
			source.ID, tuners); err != nil {
			return err
		}
	}
	if err := storeDownload(ctx, tx, source.ID, list, at); err != nil {
		// PostgreSQL rejects invalid text in the list, including NUL in
		// plain text (22021) and in JSON fields (22P05).
		if pg, ok := errors.AsType[*pgconn.PgError](err); ok && (pg.Code == "22021" || pg.Code == "22P05") {
			return ErrInvalidList
		}
		return err
	}
	// Whether the source's movies and episodes count against its
	// connections, as the limit stored tells, known from now without a
	// statement (see holdConnections). A login that gives none keeps the
	// limit stored before.
	if list.xtream {
		limited := list.connections != nil && *list.connections > 0
		if list.connections == nil {
			if err := tx.QueryRow(ctx, "SELECT coalesce(max_connections, 0) > 0 FROM iptv_sources WHERE addon_id = $1", source.ID).
				Scan(&limited); err != nil {
				return err
			}
		}
		s.limited.Store(source.ID, limited)
	}
	return nil
}

// reach tells how the stored source id is reached: member, whether it is
// a member's own (see addons.Member), whose list is read from public
// addresses only, and confined, whether its requests and those for what
// its list names stay on public addresses (see addons.Addon.Confined).
func (s *Service) reach(ctx context.Context, id accounts.ID) (member, confined bool, err error) {
	err = s.db.QueryRow(ctx, "SELECT "+addons.MemberSQL("a")+", "+addons.ConfinedSQL("a")+" FROM addons a WHERE a.id = $1", id).Scan(&member, &confined)
	return member, confined, err
}
