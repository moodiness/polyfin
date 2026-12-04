package jellyfin

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/userdata"
)

// A listing sorted from the order by name puts its titles as sortItems
// puts them, on every key asked, for every sort and sort order the web
// app sends: titles of one name, as remakes, come by the keys after the
// name, in the direction each asks.
func TestSortPlacesSortsAsSortItems(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(4, 9))
	names := make([]string, 60)
	for i := range names {
		names[i] = fmt.Sprintf("title %02d", i)
	}
	base := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	date := func(chance int, span int) *time.Time {
		if random.IntN(100) < chance {
			return nil
		}
		at := base.Add(-time.Duration(random.IntN(span)) * 24 * time.Hour)
		return &at
	}
	titles := make([]library.Item, 400)
	state := userState{data: map[accounts.ID]userdata.Data{}}
	for i := range titles {
		id := accounts.ID{byte(i >> 8), byte(i), 1}
		titles[i] = library.Item{ID: id, Kind: library.KindMovie, Name: names[random.IntN(len(names))], PremiereDate: date(10, 30*365),
			Added: date(30, 3*365), CommunityRating: float64(random.IntN(5))}
		if i%7 == 0 {
			// A sort name of its own, which orders it apart from its name.
			titles[i].SortName = names[random.IntN(len(names))]
		}
		if random.IntN(3) > 0 {
			state.data[id] = userdata.Data{Played: true, PlayCount: random.IntN(4), Favorite: random.IntN(4) == 0,
				LastPlayed: date(20, 40)}
		}
	}
	slices.SortFunc(titles, func(a, b library.Item) int {
		return cmp.Or(cmp.Compare(library.NameKey(a), library.NameKey(b)), slices.Compare(a.ID[:], b.ID[:]))
	})
	nameKeys := make([]string, len(titles))
	for i := range titles {
		nameKeys[i] = library.NameKey(titles[i])
	}
	sorts := []string{"SortName", "Name", "SortName,ProductionYear", "ProductionYear,SortName", "ProductionYear,PremiereDate,SortName",
		"PremiereDate,SortName,ProductionYear", "DateCreated,SortName", "DateCreated,SortName,ProductionYear", "DatePlayed,SortName",
		"DatePlayed,SortName,ProductionYear", "SeriesDatePlayed,SortName", "PlayCount,SortName", "IsFavoriteOrLiked,SortName",
		"IsPlayed,SortName", "IsUnplayed,SortName,ProductionYear", "CommunityRating,SortName,ProductionYear"}
	orders := []string{"", "Ascending", "Descending", "Descending,Ascending", "Ascending,Descending", "Descending,Ascending,Descending"}
	for _, sortBy := range sorts {
		for _, sortOrder := range orders {
			query := url.Values{"SortBy": {sortBy}}
			if sortOrder != "" {
				query.Set("SortOrder", sortOrder)
			}
			r := httptest.NewRequest("GET", "/Items?"+query.Encode(), nil)
			var places []int32
			for i := range titles {
				if i%5 != 0 {
					places = append(places, int32(i))
				}
			}
			want := make([]library.Item, len(places))
			for i, place := range places {
				want[i] = titles[place]
			}
			sortItems(r, want, state)
			sortPlaces(r, titles, nameKeys, places, state, nil)
			keys, sortOrders := listQuery(r, "sortBy"), listQuery(r, "sortOrder")
			for i, place := range places {
				if compareKeys(keys, sortOrders, titles[place], want[i], state) != 0 {
					t.Errorf("%s %s: at %d %s (%v), want %s (%v)", sortBy, sortOrder, i, titles[place].Name, titles[place].PremiereDate,
						want[i].Name, want[i].PremiereDate)
					break
				}
			}
		}
	}
}
