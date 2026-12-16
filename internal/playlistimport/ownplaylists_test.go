package playlistimport

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlists"
)

// My account › Playlists lists the user's own playlists, imported or
// made by hand, their Watchlist aside, and deletes them: an imported one
// takes its import with it. An administrator deletes the playlist of an
// import they made for the user, and no other of theirs; another user
// deletes none, and the Watchlist is not deleted so.
func TestOwnPlaylistsAreListedAndDeleted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.songs.local = []library.Item{song(1, "Paper Lanterns", []string{"Velmor"}, 215*time.Second, "", true)}
	imp, err := e.s.Begin(ctx, e.admin, Request{Source: SourceFile, FileName: "Road Trip.csv", File: []byte("Paper Lanterns,Velmor,215\n"),
		User: e.member.ID})
	if err != nil {
		t.Fatal(err)
	}
	e.await(imp.ID)
	saved, err := e.s.Save(ctx, e.admin, imp.ID, "", FollowNone)
	if err != nil {
		t.Fatal(err)
	}
	byHand, err := e.lists.Create(ctx, playlists.Draft{Owner: e.member.ID, Name: "Made by hand"})
	if err != nil {
		t.Fatal(err)
	}
	others, err := e.lists.Create(ctx, playlists.Draft{Owner: e.other.ID, Name: "Shared mix", OpenAccess: true})
	if err != nil {
		t.Fatal(err)
	}
	list, err := e.lists.Watchlist(ctx, e.member.ID)
	if err != nil {
		t.Fatal(err)
	}
	watchlist := list.ID

	names := func(user accounts.User) []string {
		t.Helper()
		own, err := e.s.Playlists(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, p := range own {
			names = append(names, p.Name)
		}
		return names
	}
	if got := names(e.member); !slices.Equal(got, []string{"Made by hand", "Road Trip"}) {
		t.Errorf("the member's playlists %q", got)
	}
	for _, refused := range []struct {
		by   accounts.User
		id   accounts.ID
		what string
	}{
		{e.other, byHand, "another user's playlist"},
		{e.admin, byHand, "a playlist no import made, by an administrator"},
		{e.member, others, "a playlist open to all"},
		{e.member, watchlist, "the Watchlist"},
		{e.member, accounts.ID{9}, "no playlist"},
	} {
		if err := e.s.DeletePlaylist(ctx, refused.by, refused.id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s deleted: %v", refused.what, err)
		}
	}

	if err := e.s.DeletePlaylist(ctx, e.member, byHand); err != nil {
		t.Fatal(err)
	}
	if _, err := e.lists.Get(ctx, byHand); !errors.Is(err, playlists.ErrNotFound) {
		t.Errorf("the playlist made by hand stays: %v", err)
	}
	if err := e.s.DeletePlaylist(ctx, e.admin, *saved.Playlist); err != nil {
		t.Fatal(err)
	}
	if _, err := e.lists.Get(ctx, *saved.Playlist); !errors.Is(err, playlists.ErrNotFound) {
		t.Errorf("the imported playlist stays: %v", err)
	}
	if _, err := e.s.Get(ctx, e.admin, imp.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the import of the playlist deleted stays: %v", err)
	}
	if got := names(e.member); len(got) != 0 {
		t.Errorf("playlists left %q", got)
	}
	if _, err := e.lists.Get(ctx, watchlist); err != nil {
		t.Errorf("the Watchlist: %v", err)
	}
}
