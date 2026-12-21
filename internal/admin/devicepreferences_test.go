package admin

import (
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestDevicePlaybackIsScopedAndRefreshesTheSignedInPlayer(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 100)
	user := api.createUser("Alex", false)
	token, device := api.signInOn(user, "tv")
	member := api.browser()
	if status, _ := member.exchange(token); status != 200 {
		t.Fatal(status)
	}
	root := api.signedIn("root", true)
	other := api.signedIn("other", false)
	suffix := "/devices/" + device.ID.String() + "/playback"
	path := "/account" + suffix
	admin := "/users/" + user.ID.String() + suffix
	check := func(want accounts.DevicePlayback) {
		t.Helper()
		d, _, err := api.store.DeviceByToken(t.Context(), token, "127.0.0.1")
		if err != nil || d.Playback != want {
			t.Fatalf("playback %+v, want %+v (%v)", d.Playback, want, err)
		}
	}
	check(accounts.DevicePlayback{})
	p := accounts.DevicePlayback{Home: accounts.NetworkPlayback{MaxMbps: 1000}, Remote: accounts.NetworkPlayback{MaxMbps: 6, Adaptive: true}}
	expectRequest(t, other, "PUT", path, p, 404)
	expectRequest(t, other, "PUT", admin, p, 403)
	expectRequest(t, member, "PUT", path, map[string]any{"home": p.Home}, 400)
	for _, n := range []int{-1, 1001} {
		expectRequest(t, member, "PUT", path, accounts.DevicePlayback{Remote: accounts.NetworkPlayback{MaxMbps: n}}, 400)
	}
	check(accounts.DevicePlayback{})
	expectRequest(t, member, "PUT", path, p, 204)
	check(p)
	expectRequest(t, root, "PUT", admin, accounts.DevicePlayback{}, 204)
	check(accounts.DevicePlayback{})
}

func TestDevicePlaybackSimulationValidatesUserAndNetwork(t *testing.T) {
	t.Parallel()
	v := &thumbnailVersions{title: accounts.ID{1}, local: accounts.ID{2}, link: accounts.ID{3}}
	api := newTestAPI(t, 30, func(o *Options, _ testDeps) { o.Versions, o.Titles = v, noTitles{} })
	admin := api.signedIn("root", true)
	user := api.createUser("Alex", false)
	_, d := api.signInOn(user, "tv")
	path := "/titles/" + v.title.String() + "/versions?"
	params := "device=" + d.ID.String() + "&network=home"
	expectRequest(t, admin, "GET", path+params, nil, 404)
	path += "user=" + user.ID.String() + "&"
	for _, invalid := range []string{"network=home", "device=" + d.ID.String(), params + "&network=remote", params + "work", "device=no&network=remote"} {
		expectRequest(t, admin, "GET", path+invalid, nil, 400)
	}
	expectRequest(t, admin, "GET", path+params, nil, 200)
	expectRequest(t, api.signedIn("member", false), "GET", path+params, nil, 403)
}
