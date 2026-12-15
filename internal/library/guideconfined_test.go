package library

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The icons and programme images a guide names are reached as the addon
// of the guide's catalog may, whichever catalog lists the channel: a
// member's own catalog that lists a channel of the server's catalog, and
// maps it to a guide of the member's, has its channel icon and programme
// images reached on public addresses only, while the server's catalog's
// guide, on the local network, reaches them anywhere.
func TestAGuidesImagesAreReachedAsItsCatalogMay(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	meta := stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"}
	member := addons.Personal(e.member.ID)
	catalogs := map[string]addons.LibraryKey{"server": e.tvCatalog(addons.Shared(), meta), "member": e.tvCatalog(member, meta)}
	scopes := map[string]addons.Scope{"server": addons.Shared(), "member": member}
	serverAddon := catalogs["server"].AddonID
	channel := record{ID: itemID(channelKey("tv:one")), Key: channelKey("tv:one"), Kind: KindChannel, Addon: &serverAddon,
		CatalogType: "tv", CatalogID: "channels", Meta: &meta}
	if err := e.service.save(t.Context(), []record{channel}); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	for _, whose := range []string{"server", "member"} {
		t.Run(whose, func(t *testing.T) {
			scope, key := scopes[whose], catalogs[whose]
			if _, err := e.addons.SetGuide(t.Context(), scope, key, "https://guide.example/"+whose+".xml"); err != nil {
				t.Fatal(err)
			}
			guide := e.guideOf(scope, key).ID
			icon, image := "http://10.0.0.1/"+whose+"-icon.png", "http://10.0.0.1/"+whose+"-programme.png"
			if _, err := e.service.db.Exec(t.Context(), `INSERT INTO live_guide_channels (guide_id, generation, xmltv_id, names, icon)
				VALUES ($1, 0, 'one', '{One}', $2)`, guide, icon); err != nil {
				t.Fatal(err)
			}
			if _, err := e.service.db.Exec(t.Context(), `INSERT INTO live_guide_programmes (guide_id, generation, xmltv_id, starts_at, ends_at, title, icon)
				VALUES ($1, 0, 'one', $2, $3, 'Show', $4)`, guide, start, start.Add(time.Hour), image); err != nil {
				t.Fatal(err)
			}
			// The member's catalog, on the tests' local server, is not read
			// for a member: the mapping is written as SetMapping would.
			if _, err := e.service.db.Exec(t.Context(), `INSERT INTO live_guide_maps (addon_id, catalog_type, catalog_id, channel_id, guide_id, xmltv_id,
				manual) VALUES ($1, 'tv', 'channels', $2, $3, 'one', true)`, key.AddonID, channel.ID, guide); err != nil {
				t.Fatal(err)
			}
			want := whose == "member"
			if got, confined, err := e.service.guideIcon(t.Context(), channel.ID); err != nil || got != icon || confined != want {
				t.Errorf("the channel's icon: %q, confined %v (%v), want %q confined %v", got, confined, err, icon, want)
			}
			program := accounts.ID{9, byte(len(whose))}
			e.service.rememberProgram(program, programRef{channel: "tv:one", guide: guide, xmltvID: "one", start: start})
			if got, confined, err := e.service.ProgramArtwork(t.Context(), program, "Primary"); err != nil || got != image || confined != want {
				t.Errorf("the programme's image: %q, confined %v (%v), want %q confined %v", got, confined, err, image, want)
			}
			if _, err := e.service.db.Exec(t.Context(), `DELETE FROM live_guide_maps WHERE addon_id = $1`, key.AddonID); err != nil {
				t.Fatal(err)
			}
		})
	}
	// A programme of Replay keeps its guide's confinement, whatever its
	// channel's.
	video := stremio.Video{Thumbnail: "http://10.0.0.1/thumb.jpg", StartTime: "2026-01-01T10:00:00Z", EndTime: "2026-01-01T11:00:00Z"}
	key := replayKey("tv:one", start)
	replay := record{ID: itemID(key), Key: key, Kind: KindReplay, Addon: channel.Addon, Channel: "tv:one", Video: &video, GuideConfined: true}
	if err := e.service.save(t.Context(), []record{replay}); err != nil {
		t.Fatal(err)
	}
	if found, err := e.service.Artwork(t.Context(), replay.ID, "Primary"); err != nil || !found.Confined {
		t.Errorf("a programme of Replay from a member's guide: confined %v (%v)", found.Confined, err)
	}
}
