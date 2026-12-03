package iptv

import (
	"errors"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio/reachtest"
)

// An administrator may add a tuner's channel over RTSP as a custom stream
// of a source on the local network, at a local address; not to a source
// read from the internet, at a public address, nor on a member's behalf.
func TestRTSPCustomStreamsAreForSourcesOnTheLocalNetwork(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	network := reachtest.New(e.service.client)
	ctx := t.Context()
	shared := addons.Shared()
	local := newPlaylistServer(t, reachPlaylist)
	near, err := e.service.Add(ctx, shared, NewSource{Name: "Near", Account: Account{Kind: addons.KindM3U, URL: local.url}}, false)
	if err != nil {
		t.Fatal(err)
	}
	remote := newPlaylistServer(t, reachPlaylist)
	public := network.Public(t, strings.Split(remote.url, "/get.php")[0]) + "/list.m3u"
	far, err := e.service.Add(ctx, shared, NewSource{Name: "Far", Account: Account{Kind: addons.KindM3U, URL: public}}, false)
	if err != nil {
		t.Fatal(err)
	}
	box := "rtsp://192.168.1.9:554/?freq=330&msys=dvbc&pids=0,16,17,18,20,256,257"
	channel, err := e.service.AddStream(ctx, shared, near.ID, e.zeb(shared, near.ID).ID, box, "Box", false)
	if err != nil || len(channel.Streams) != 2 || channel.Streams[1].Label != "Box" {
		t.Fatalf("a box's channel for a source on the local network: %+v, %v", channel.Streams, err)
	}
	for name, c := range map[string]struct {
		source  *addons.Addon
		address string
		member  bool
	}{
		"a source read from the internet": {&far, box, false},
		"a public address":                {&near, "rtsp://203.0.113.9:554/?freq=330", false},
		"a member's request":              {&near, box, true},
		"a login in the address":          {&near, "rtsp://user:pw@192.168.1.9/?freq=330", false},
	} {
		if _, err := e.service.AddStream(ctx, shared, c.source.ID, e.zeb(shared, c.source.ID).ID, c.address, "Box", c.member); !errors.Is(err, ErrInvalidStreamURL) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
