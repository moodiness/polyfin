package notifications

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/recordings"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The message of a recording that ended names its channel when apps no
// longer list it: Show in apps leaves recording on.
func TestARecordingEndedNamesAChannelHiddenFromApps(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 group-title=\"News\",Zeb One\n%s/live/1.ts\n", server.URL)
	}))
	t.Cleanup(server.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := stremio.NewClient("test")
	addonStore := addons.New(h.db, client)
	channels := iptv.New(h.db, addonStore, client, logger, h.store.Settings)
	lib := library.New(h.db, addonStore, client, logger, h.store.Settings)
	lib.UseIPTV(channels)
	channels.OnChange(lib.LineupChanged)
	lib.UseUsers(h.store.User)
	h.Service.library = lib
	source, err := channels.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Provider",
		Account: iptv.Account{Kind: addons.KindM3U, URL: server.URL + "/get.php"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	items, err := lib.Channels(t.Context(), h.member)
	if err != nil || len(items) != 1 {
		t.Fatalf("channels: %+v %v", items, err)
	}
	_, listed, err := channels.ListChannels(t.Context(), addons.Shared(), source.ID, iptv.ChannelFilter{})
	if err != nil || len(listed) != 1 {
		t.Fatalf("source's channels: %+v %v", listed, err)
	}
	if _, err := channels.UpdateChannel(t.Context(), addons.Shared(), source.ID, listed[0].ID, iptv.ChannelChanges{ShowInApps: new(false)}); err != nil {
		t.Fatal(err)
	}

	h.add(t, nil, h.webhook("/hook", RecordingFinished))
	h.RecordingEnded(t.Context(), recordings.Ended{Recording: accounts.ID{0x42}, User: &h.member.ID, Channel: items[0].ID, Name: "Late Show"})
	recording, _ := h.targets.wait(t, "/hook", 1)[0].body["recording"].(map[string]any)
	if recording["channelName"] != "Zeb One" {
		t.Errorf("the recording's channel: %v", recording)
	}
}
