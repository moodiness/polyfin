package iptv

import (
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/rtsp/rtsptest"
	"github.com/moodiness/polyfin/internal/stremio/reachtest"
)

// boxList is a box's list of channels over RTSP at box, as such boxes
// write it, ending with the box's list of all its channels at list.
func boxList(box, list string) string {
	return "#EXTM3U\n" +
		"#EXTINF:0,Zeb HD\n#EXTVLCOPT:network-caching=1000\nrtsp://" + box + "/?freq=330&bw=8&msys=dvbc&mtype=256qam&sr=6900&specinv=0&pids=0,16,17,18,20,5100,5101\n" +
		"#EXTINF:0,Orbe HD\n#EXTVLCOPT:network-caching=1000\nrtsp://" + box + "/?freq=450&bw=8&msys=dvbc&mtype=256qam&sr=6900&specinv=0&pids=0,16,17,18,20,6100,6110\n" +
		"#EXTINF:0,All Channels\n" + list + "/dvb/m3u/channellist.m3u\n"
}

// A list's rtsp addresses are live channels, kept byte for byte without
// headers, whatever their path; other schemes stay left out, and a
// licence key in rtsp is no address.
func TestRTSPAddressesAreChannels(t *testing.T) {
	t.Parallel()
	list := boxList("192.168.0.1:554", "http://192.168.0.1") +
		"#EXTINF:0,Movie Channel\nRTSP://192.168.0.1/movie/film.mp4\n" +
		"#EXTINF:0,Other\nrtmp://192.168.0.1/live\n#EXTINF:0,Multicast\nudp://@239.0.0.1:1234\n#EXTINF:0,RTP\nrtp://239.0.0.1:5000\n" +
		"#KODIPROP:inputstream.adaptive.license_key=rtsp://192.168.0.1/key\n#EXTINF:0,Keyed\nhttps://live.example/k.mpd\n"
	var entries []Entry
	if err := ParseM3U(strings.NewReader(list), func(e Entry) error { entries = append(entries, e); return nil }); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"Zeb HD", "Orbe HD", "All Channels", "Movie Channel", "Keyed"}) {
		t.Fatalf("entries %q", names)
	}
	zeb := entries[0]
	if zeb.URL != "rtsp://192.168.0.1:554/?freq=330&bw=8&msys=dvbc&mtype=256qam&sr=6900&specinv=0&pids=0,16,17,18,20,5100,5101" ||
		zeb.Headers != nil || zeb.Kind != "" {
		t.Errorf("a box's channel: %+v", zeb)
	}
	if entries[3].Kind != "" {
		t.Errorf("an rtsp address with a video's path is a %q", entries[3].Kind)
	}
	if p := entries[4].Protection; p == nil || p.LicenseURL != "" {
		t.Errorf("an rtsp licence: %+v", p)
	}
}

// names lists the channels of a source.
func (e env) names(scope addons.Scope, source accounts.ID) []string {
	e.t.Helper()
	_, channels, err := e.service.ListChannels(e.t.Context(), scope, source, ChannelFilter{Limit: 50})
	if err != nil {
		e.t.Fatal(err)
	}
	var names []string
	for _, c := range channels {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	return names
}

// A box's list read from the local network keeps its channels over
// RTSP and leaves out the list of all its channels; the same list read
// from the internet keeps its http channels only.
func TestAListReadFromTheInternetListsNoRTSPChannels(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	network := reachtest.New(e.service.client)
	ctx := t.Context()
	local := newPlaylistServer(t, "")
	local.set(boxList("192.168.0.1:554", strings.Split(local.url, "/get.php")[0])+"#EXTINF:0,Web\nhttp://live.example/web.ts\n", 0)
	addon, err := e.service.Add(ctx, addons.Shared(), NewSource{Name: "Box", Account: Account{Kind: addons.KindM3U, URL: local.url}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.names(addons.Shared(), addon.ID); !slices.Equal(got, []string{"Orbe HD", "Web", "Zeb HD"}) {
		t.Errorf("read from the local network: %q", got)
	}
	remote := newPlaylistServer(t, "")
	public := network.Public(t, strings.Split(remote.url, "/get.php")[0])
	remote.set(boxList("192.168.0.1:554", public)+"#EXTINF:0,Web\nhttp://live.example/web.ts\n", 0)
	addon, err = e.service.Add(ctx, addons.Shared(), NewSource{Name: "Far", Account: Account{Kind: addons.KindM3U, URL: public + "/list.m3u"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.names(addons.Shared(), addon.ID); !slices.Equal(got, []string{"Web"}) {
		t.Errorf("read from the internet: %q", got)
	}
}

// A source whose channels are all one box's over RTSP takes the tuners
// the box tells as its limit, as a tuner does; a box that does not tell,
// or a list that is not one box's, leaves no limit.
func TestABoxsTunersAreItsSourcesLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	telling := rtsptest.Start(t, rtsptest.Options{Tuners: 4, TellTuners: true})
	silent := rtsptest.Start(t, rtsptest.Options{})
	// The lists are served on the loopback, as is the list of all the
	// box's channels they end with.
	const host = "http://127.0.0.1"
	for name, c := range map[string]struct {
		list string
		want Limit
	}{
		"a box that tells":         {boxList(telling.Host, host), Limit{Connections: 4, Tuners: true}},
		"a box that does not tell": {boxList(silent.Host, host), Limit{}},
		"a list of another channel too": {boxList(telling.Host, host) + "#EXTINF:0,Web\nhttp://live.example/web.ts\n",
			Limit{}},
		"two boxes": {boxList(telling.Host, host) + "#EXTINF:0,Other\n" + silent.URL("freq=1") + "\n", Limit{}},
	} {
		list := newPlaylistServer(t, c.list)
		addon, err := e.service.Add(ctx, addons.Shared(), NewSource{Name: name, Account: Account{Kind: addons.KindM3U, URL: list.url}}, false)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if limit, err := e.service.Connections(ctx, addon.ID); err != nil || limit != c.want {
			t.Errorf("%s: %+v, %v", name, limit, err)
		}
	}
}

// Only an .m3u list on the list's own host is left out: an .m3u8 there,
// and an .m3u of another host, stay channels.
func TestOnlyAListOfTheListsOwnHostIsLeftOut(t *testing.T) {
	t.Parallel()
	for entry, left := range map[string]bool{
		"http://192.168.0.1/dvb/m3u/channellist.m3u": true,
		"http://192.168.0.1/LIVE/ONE.M3U":            true,
		"http://192.168.0.1/live/one.m3u8":           false,
		"http://192.168.0.2/dvb/m3u/channellist.m3u": false,
		"rtsp://192.168.0.1/channellist.m3u":         false,
	} {
		if got := ownList(entry, "http://192.168.0.1:80/dvb/m3u/tvhd.m3u"); got != left {
			t.Errorf("%s: left out %v", entry, got)
		}
	}
	if ownList("http://192.168.0.1/all.m3u", "/iptv/box.m3u") {
		t.Error("a list that is a file has no host whose lists are left out")
	}
}

// A refresh that finds the box no longer telling its tuners clears the
// source's limit.
func TestARefreshClearsATunerCountNoLongerTold(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	telling := rtsptest.Start(t, rtsptest.Options{Tuners: 2, TellTuners: true})
	silent := rtsptest.Start(t, rtsptest.Options{})
	list := newPlaylistServer(t, boxList(telling.Host, "http://127.0.0.1"))
	addon, err := e.service.Add(ctx, addons.Shared(), NewSource{Name: "Box", Account: Account{Kind: addons.KindM3U, URL: list.url}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if limit, err := e.service.Connections(ctx, addon.ID); err != nil || limit != (Limit{Connections: 2, Tuners: true}) {
		t.Fatalf("added: %+v, %v", limit, err)
	}
	list.set(boxList(silent.Host, "http://127.0.0.1"), 0)
	if err := e.service.Refresh(ctx, addons.Shared(), addon.ID, false); err != nil {
		t.Fatal(err)
	}
	if limit, err := e.service.Connections(ctx, addon.ID); err != nil || limit != (Limit{}) {
		t.Errorf("refreshed: %+v, %v", limit, err)
	}
}
