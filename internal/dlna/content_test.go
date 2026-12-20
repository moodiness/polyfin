package dlna

import (
	"context"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

type watchlistLibrary struct {
	Library
	items []library.Item
}

func (l watchlistLibrary) WatchlistName(_ context.Context, user accounts.User) (string, error) {
	return user.Name + "'s list", nil
}

func (l watchlistLibrary) WatchlistTitles(context.Context, accounts.User) ([]library.Item, error) {
	return l.items, nil
}

func TestWatchlistMetadata(t *testing.T) {
	t.Parallel()
	s := Service{options: Options{Library: watchlistLibrary{}, Settings: func() accounts.Settings { return accounts.Settings{} }}}
	o, err := s.metadata(t.Context(), accounts.User{Name: "Alix"}, watchlistID)
	if err != nil || o.id != watchlistID || o.parent != rootID || !o.container || o.title != "Alix's list" {
		t.Fatalf("watchlist %q under %q: %v", o.title, o.parent, err)
	}
}

func TestBrowseEmptyObjectID(t *testing.T) {
	t.Parallel()
	if _, _, err := (&Service{}).children(t.Context(), accounts.User{}, "", 0, 10); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("empty ID: %v", err)
	}
}

type metadataLibrary struct {
	Library
	item     library.Item
	listings int
}

func (l *metadataLibrary) Libraries(context.Context, accounts.User) ([]library.Item, error) {
	l.listings++
	return nil, nil
}

func (l *metadataLibrary) Item(_ context.Context, _ accounts.User, id accounts.ID) (library.Item, error) {
	if id != l.item.ID {
		return library.Item{}, library.ErrNotFound
	}
	return l.item, nil
}

// A renderer can go back to an album or a replay channel using the
// parentID in metadata. It must match the ID used to list that folder.
func TestMetadataKeepsTheBrowsableParent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		folder, child library.Kind
		prefix        string
	}{
		{"album", library.KindAlbum, library.KindTrack, musicPrefix},
		{"playlist", library.KindMusicPlaylist, library.KindAudiobook, musicPrefix},
		{"artist", library.KindArtist, library.KindAlbum, musicPrefix},
		{"replay", library.KindReplayFolder, library.KindReplay, folderPrefix},
		{"video", library.KindFolder, library.KindVideo, folderPrefix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			parent := accounts.ID{1}
			listed, total := objectPage([]library.Item{{Kind: tc.folder, ID: parent}}, rootID, 0, 1)
			if total != 1 || len(listed) != 1 || !listed[0].container || listed[0].id != tc.prefix+parent.String() {
				t.Fatalf("folder missing or wrong ID: %v", listed)
			}
			l := &metadataLibrary{item: library.Item{ID: accounts.ID{2}, Kind: tc.child, ParentID: parent}}
			s := Service{options: Options{Library: l}}
			prefix := leafPrefix
			if tc.child == library.KindAlbum {
				prefix = musicPrefix
			}
			o, err := s.metadata(t.Context(), accounts.User{}, prefix+l.item.ID.String())
			if err != nil || o.parent != listed[0].id {
				t.Errorf("parent %q, want %q: %v", o.parent, listed[0].id, err)
			}
			if l.listings != 0 {
				t.Errorf("item metadata enumerated all libraries %d times", l.listings)
			}
		})
	}
}

type noResource struct{ Player }

func (noResource) Resource(context.Context, accounts.User, library.Item, Profile) (Resource, bool) {
	return Resource{}, false
}

func TestBrowseCountsOnlyReturnedObjects(t *testing.T) {
	t.Parallel()
	s := Service{options: Options{Player: noResource{}, Library: watchlistLibrary{items: []library.Item{
		{Kind: library.KindMovie, Name: "Unavailable"}, {Kind: library.KindSeries, Name: "Series"},
	}}}}
	r := httptest.NewRequest("POST", "/", nil)
	r = r.WithContext(withClient(t.Context(), client{hasUser: true}))
	answer, failure := s.browse(r, soapAction{args: map[string]string{
		"ObjectID": watchlistID, "BrowseFlag": "BrowseDirectChildren", "StartingIndex": "0", "RequestedCount": "10",
	}})
	if failure != nil {
		t.Fatal(failure)
	}
	fields := map[string]string{}
	for _, field := range answer {
		fields[field[0]] = field[1]
	}
	if fields["NumberReturned"] != "1" || fields["TotalMatches"] != "2" ||
		!strings.Contains(fields["Result"], ">Series<") || strings.Contains(fields["Result"], "Unavailable") {
		t.Fatalf("unexpected page: %v", fields)
	}
}

func TestWatchlistPagesCountOnlyBrowsableItems(t *testing.T) {
	t.Parallel()
	items := []library.Item{
		{}, {Kind: library.KindMovie, Name: "First"}, {}, {Kind: library.KindSeason, Name: "Second", SeriesID: accounts.ID{1}},
		{Kind: library.KindLibrary, Name: "Third", CollectionType: "music"}, {},
	}
	s := Service{options: Options{Library: watchlistLibrary{items: items}}}
	for _, tc := range []struct{ start, count, size int }{{0, 1, 1}, {1, 2, 2}, {2, 3, 1}, {3, 2, 0}, {100, 1, 0}} {
		page, total, err := s.children(t.Context(), accounts.User{}, watchlistID, tc.start, tc.count)
		if err != nil || total != 3 || len(page) != tc.size {
			t.Fatalf("from %d: %d of %d, %v", tc.start, len(page), total, err)
		}
		if tc.start == 1 && (page[0].id != seasonPrefix+items[3].SeriesID.String()+"."+items[3].ID.String() ||
			page[1].id != musicPrefix+items[4].ID.String() || page[1].title != "Third") {
			t.Errorf("page IDs: %q, %q", page[0].id, page[1].id)
		}
	}
}

func BenchmarkDLNAPage(b *testing.B) {
	for _, n := range []int{20, 10_000} {
		items := make([]library.Item, n)
		for i := range items {
			items[i] = library.Item{ID: accounts.ID{byte(i), byte(i >> 8)}, Kind: library.KindMovie}
		}
		s := Service{options: Options{Library: watchlistLibrary{items: items}}}
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			for b.Loop() {
				page, total, err := s.children(b.Context(), accounts.User{}, watchlistID, n-20, 20)
				if err != nil || total != n || len(page) != 20 || page[0].id != leafPrefix+items[n-20].ID.String() {
					b.Fatalf("page: %d of %d, %v", len(page), total, err)
				}
			}
		})
	}
}
