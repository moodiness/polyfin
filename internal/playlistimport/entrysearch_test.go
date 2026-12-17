package playlistimport

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlists"
)

// The fake songs of env find no song by hand: the tests of searches use
// Polyfin's library (realEnv).
func (f *fakeSongs) SearchMusic(context.Context, accounts.User, string, []library.Kind, int) ([]library.Item, error) {
	return nil, nil
}

func (f *fakeSongs) ItemsOf(context.Context, accounts.User, []accounts.ID, []library.Kind) ([]library.Item, error) {
	return nil, nil
}

// While a playlist is checked, its user searches their music folder and
// music addon for the song of an entry matching did not find, and picks
// one: it joins the entry's candidates, the next song found replaces it,
// taking the match back undoes it, and the playlist keeps it as it
// follows its source. Another user's search reaches nothing, and a song
// the user does not reach is refused.
func TestASongFoundBySearchIsTheEntrysSong(t *testing.T) {
	t.Parallel()
	e := newRealEnv(t, t.TempDir(), "")
	ctx := t.Context()
	source := &fakeSource{}
	server := httptest.NewServer(source)
	t.Cleanup(server.Close)
	e.s.listenBrainzURL = server.URL
	other, err := e.s.accounts.CreateUser(ctx, accounts.NewUser{Name: "sam", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	e.track("Velmor/Night Ferry/01.flac", "Paper Lanterns", "Velmor", "Night Ferry", 215, "")
	e.addon.songs["Velmor Paper Lanterns"] = []map[string]any{{"id": "a1", "title": "Paper Lanterns", "artist": "Velmor", "duration": 214}}
	e.addon.songs["Tide Choir Night Bus"] = []map[string]any{{"id": "a2", "title": "Night Bus", "artist": "Tide Choir", "duration": 181}}
	misspelt := Entry{Key: "0f0c2d6e-0000-4000-8000-0000000000a1", Title: "Papr Lantrns", Artist: "Velmor", Duration: 215 * time.Second}
	later := Entry{Key: "0f0c2d6e-0000-4000-8000-0000000000a2", Title: "Night Bus", Artist: "Tide Choir", Duration: 181 * time.Second}
	source.set(false, misspelt)
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceListenBrainz, Ref: playlistMBID})
	if err != nil {
		t.Fatal(err)
	}
	if imp = e.await(imp.ID); imp.State != StateReady || imp.Counts.NotFound != 1 {
		t.Fatalf("import %+v", imp)
	}

	found, err := e.s.Search(ctx, e.member, imp.ID, 0, "Velmor Paper Lanterns")
	if err != nil {
		t.Fatal(err)
	}
	local := slices.IndexFunc(found, func(c Candidate) bool { return c.Local })
	addon := slices.IndexFunc(found, func(c Candidate) bool { return !c.Local })
	if len(found) != 2 || local < 0 || addon < 0 || found[local].Title != "Paper Lanterns" || found[addon].Artist != "Velmor" ||
		found[local].Match != MatchSearched || found[addon].DurationMS != 214_000 {
		t.Fatalf("found %+v", found)
	}
	if _, err := e.s.Search(ctx, other, imp.ID, 0, "Velmor Paper Lanterns"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's search: %v", err)
	}
	if _, err := e.s.Search(ctx, e.member, imp.ID, 5, "Velmor Paper Lanterns"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a search for no entry: %v", err)
	}

	pick := func(item *accounts.ID) Row {
		t.Helper()
		row, err := e.s.Choose(ctx, e.member, imp.ID, 0, Choice{Item: item})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	if row := pick(&found[addon].Item); row.Choice != ChoicePicked || *row.Item != found[addon].Item || len(row.Candidates) != 1 {
		t.Errorf("the addon's song picked: %+v", row)
	}
	if row := pick(&found[local].Item); *row.Item != found[local].Item || len(row.Candidates) != 1 || row.Candidates[0].Item != found[local].Item {
		t.Errorf("the next song found does not replace the first: %+v", row)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 0, Choice{Item: &accounts.ID{9}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a song no one reaches: %v", err)
	}
	if row := pick(nil); row.Item != nil || row.Choice != "" || len(row.Candidates) != 1 {
		t.Errorf("the match taken back: %+v", row)
	}
	pick(&found[local].Item)
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowDaily)
	if err != nil {
		t.Fatal(err)
	}
	if saved.SyncAdded != 1 || saved.SyncUnmatched != 0 {
		t.Errorf("saved %+v", saved)
	}
	if _, err := e.s.Search(ctx, e.member, imp.ID, 0, "Velmor"); !errors.Is(err, ErrState) {
		t.Errorf("a search once saved: %v", err)
	}

	source.set(false, misspelt, later)
	if err := e.s.sync(ctx, imp.ID, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	p, err := playlists.New(e.pool).Get(ctx, *saved.Playlist)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 2 || p.Entries[0].Item != found[local].Item {
		t.Errorf("synced playlist %+v", p.Entries)
	}
	rows, err := e.s.rows(ctx, imp.ID, 0, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Choice != ChoicePicked || *rows[0].Item != found[local].Item || rows[1].Status != StatusMatched {
		t.Errorf("rows once synced %+v", rows)
	}
}
