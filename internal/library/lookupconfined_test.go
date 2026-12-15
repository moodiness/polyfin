package library

import (
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A title looked up by its identifier keeps the poster of the addon that
// described it, reached as that addon may: a member's own addon's, or a
// server's addon's on a public address, is confined to public addresses; a
// server's addon on the local network leaves it as listed.
func TestALookedUpTitleIsConfinedAsItsDescriber(t *testing.T) {
	t.Parallel()
	meta := stremio.Meta{ID: "tt1700000", Type: "movie", Name: "A short movie", Poster: "http://10.0.0.1/poster.jpg"}
	for _, tc := range []struct {
		name string
		by   installed
		want bool
	}{
		{"a member's own addon", installed{addon: addons.Addon{ID: accounts.ID{1}}, confined: true}, true},
		{"a server's addon on a public address", installed{addon: addons.Addon{ID: accounts.ID{2}}, confined: true, shared: true}, true},
		{"a server's addon on the local network", installed{addon: addons.Addon{ID: accounts.ID{3}}, shared: true}, false},
	} {
		key := titleKey(KindMovie, meta.ID)
		r := describedRecord(record{ID: itemID(key), Key: key, Kind: KindMovie, Meta: &stremio.Meta{ID: meta.ID, Type: "movie"}}, meta, tc.by)
		if r.Confined != tc.want || r.Meta.Poster != meta.Poster {
			t.Errorf("%s: confined %v, poster %q", tc.name, r.Confined, r.Meta.Poster)
		}
	}
}
