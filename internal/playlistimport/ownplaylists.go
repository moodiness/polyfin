package playlistimport

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playlists"
)

// My account › Playlists lists the playlists of the user's own, those
// they made in their apps and those they imported, and deletes them as
// deleting them from an app does: the playlist's import goes with it
// (playlist_imports.playlist_id cascades), and so does its sync. An
// administrator also deletes the playlists of the imports they reach (see
// reach): those they imported for another user.

// Playlists lists by's own playlists, their Watchlist aside, by name,
// without their entries (see playlists.Store.Visible).
func (s *Service) Playlists(ctx context.Context, by accounts.User) ([]playlists.Playlist, error) {
	visible, err := s.playlists.Visible(ctx, by.ID)
	if err != nil {
		return nil, err
	}
	own := visible[:0]
	for _, p := range visible {
		if p.Owner == by.ID && !p.Watchlist {
			own = append(own, p)
		}
	}
	return own, nil
}

// DeletePlaylist deletes a playlist by owns, their Watchlist aside, or,
// for an administrator, a playlist an import saved, and stops the sync of
// its import under way. ErrNotFound for any other.
func (s *Service) DeletePlaylist(ctx context.Context, by accounts.User, id accounts.ID) error {
	p, err := s.playlists.Get(ctx, id)
	if errors.Is(err, playlists.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, "SELECT id FROM playlist_imports WHERE playlist_id = $1", id)
	if err != nil {
		return err
	}
	imports, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
	if err != nil {
		return err
	}
	if p.Watchlist || p.Owner != by.ID && (!by.IsAdministrator || len(imports) == 0) {
		return ErrNotFound
	}
	if err := s.playlists.Delete(ctx, id); err != nil {
		return err
	}
	s.stop(imports...)
	return nil
}
