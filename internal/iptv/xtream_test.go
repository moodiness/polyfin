package iptv

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// xtreamServer is an Xtream Codes server with one account, user / p@ss
// word, whose formats are given; requests counts the player API calls.
type xtreamServer struct {
	url      string
	formats  []string
	requests atomic.Int32
}

func newXtreamServer(t *testing.T, formats ...string) *xtreamServer {
	t.Helper()
	x := &xtreamServer{formats: formats}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/player_api.php" {
			http.NotFound(w, r)
			return
		}
		x.requests.Add(1)
		query := r.URL.Query()
		if query.Get("username") != "user" || query.Get("password") != "p@ss word" {
			_ = json.NewEncoder(w).Encode(map[string]any{"user_info": map[string]any{"auth": 0}})
			return
		}
		switch query.Get("action") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{"user_info": map[string]any{"auth": 1, "status": "Active",
				"allowed_output_formats": x.formats}, "server_info": map[string]any{"url": "elsewhere.example"}})
		case "get_live_categories":
			_, _ = w.Write([]byte(`[{"category_id": "1", "category_name": "News"}, {"category_id": 2, "category_name": "Kids"}]`))
		case "get_live_streams":
			_, _ = w.Write([]byte(`[
				{"num": 1, "name": "ZZ| Zeb One", "stream_id": 101, "stream_icon": "https://img.example/zeb.png", "epg_channel_id": "zeb.zz", "category_id": "1"},
				{"num": "2", "name": "##### KIDS #####", "stream_id": 102, "category_id": "2"},
				{"num": 3, "name": "Orbe Junior", "stream_id": "103", "stream_icon": "", "epg_channel_id": null, "category_id": 2},
				{"num": 4, "name": "No Id", "category_id": "2"}
			]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	x.url = server.URL
	return x
}

func (x *xtreamServer) account(password string) Account {
	return Account{Kind: addons.KindXtream, Server: x.url + "/", Username: "user", Password: password}
}

// The provider ends its list with the wrong delimiter after one channel.
// Adding movies from the same account must leave the live retry in place.
func TestInterruptedXtreamRefreshKeepsTheLineupUntilRetry(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "":
			_, _ = w.Write([]byte(`{"user_info":{"auth":1}}`))
		case "get_live_streams":
			_, _ = w.Write([]byte(`[{"name":"News","stream_id":1}`))
			if downloads.Add(1) == 2 {
				_, _ = w.Write([]byte(`}`))
			} else {
				_, _ = w.Write([]byte(`,{"name":"Sports","stream_id":2}]`))
			}
		case "get_vod_streams":
			_, _ = w.Write([]byte(`[{"name":"Movie","stream_id":3}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(server.Close)
	account := Account{Kind: addons.KindXtream, Server: server.URL, Username: "user", Password: "pass"}
	id := must(e.service.Add(ctx, scope, NewSource{Name: "TV", Account: account, Guide: "https://guide.example/tv.xml"}, false)).ID
	channel := byName(e.lineup(id), "Sports").ID
	must(e.service.UpdateChannel(ctx, scope, id, channel, ChannelChanges{Name: &Nullable[string]{Value: new("Local sports")}}))
	if _, err := e.service.db.Exec(ctx, `INSERT INTO live_guide_maps (addon_id, catalog_type, catalog_id, channel_id, guide_id, xmltv_id, manual)
		SELECT addon_id, catalog_type, catalog_id, $2, id, 'sports', true FROM live_guides WHERE addon_id = $1`, id, channel); err != nil {
		t.Fatal(err)
	}
	kept := func() {
		t.Helper()
		c, err := e.service.Channel(ctx, scope, id, channel)
		if err != nil || c.Name != "Local sports" || c.Mapping == nil || !c.Mapping.Manual ||
			c.Mapping.GuideChannel == nil || *c.Mapping.GuideChannel != "sports" {
			t.Errorf("edited channel after refresh: %q, mapping %+v, %v", c.Name, c.Mapping, err)
		}
	}
	fetched := *e.now.Load()
	e.later(time.Hour)
	if err := e.service.Refresh(ctx, scope, id, false); err != nil {
		t.Fatal(err)
	}
	retry := e.now.Load().Add(5 * time.Minute)
	checkRetry := func(movies int) {
		t.Helper()
		s := must(e.service.Source(ctx, scope, id))
		if s.Error != errorMalformed || s.Failures != 1 || s.Channels != 2 || s.VOD.Movies != movies ||
			s.FetchedAt == nil || !s.FetchedAt.Equal(fetched) || s.NextAt == nil || !s.NextAt.Equal(retry) {
			t.Errorf("after interruption: %q, %d failures, %d channels, %d movies, last success %v, retry %v",
				s.Error, s.Failures, s.Channels, s.VOD.Movies, s.FetchedAt, s.NextAt)
		}
	}
	kept()
	checkRetry(0)
	e.later(4 * time.Minute)
	if err := e.service.Update(ctx, scope, id, Changes{Options: &OptionsPatch{Movies: new(true)}}, false); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshDue(ctx, false); err != nil || downloads.Load() != 2 {
		t.Fatalf("early retry: %d downloads, %v", downloads.Load(), err)
	}
	checkRetry(1)
	e.later(time.Minute)
	if err := e.service.RefreshDue(ctx, false); err != nil {
		t.Fatal(err)
	}
	s := must(e.service.Source(ctx, scope, id))
	if downloads.Load() != 3 || s.Error != "" || s.Failures != 0 || s.FetchedAt == nil || !s.FetchedAt.Equal(retry) {
		t.Errorf("after retry: %d downloads, %q, %d failures, last success %v", downloads.Load(), s.Error, s.Failures, s.FetchedAt)
	}
	kept()
}

func TestAddingLiveChannelsKeepsTheSeriesRefresh(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	server, account := syntheticVOD(t, 0, 3)
	id := must(e.service.Add(ctx, scope, NewSource{Name: "TV", Account: account, Options: &OptionsPatch{LiveTv: new(false), Series: new(true)}}, false)).ID
	interval := time.Duration(e.users.Settings().LiveTvRefreshHours) * time.Hour
	e.later(interval - time.Minute)
	if err := e.service.Update(ctx, scope, id, Changes{Options: &OptionsPatch{LiveTv: new(true)}}, false); err != nil {
		t.Fatal(err)
	}
	if server.count("get_live_streams") != 1 || server.count("get_series") != 1 {
		t.Fatal("expected only the new live list to be fetched")
	}
	e.later(time.Minute)
	if err := e.service.RefreshDue(ctx, false); err != nil || server.count("get_series") != 2 || server.count("get_live_streams") != 2 {
		t.Errorf("refresh: %d series lists, %d live lists, %v", server.count("get_series"), server.count("get_live_streams"), err)
	}
}

func TestXtreamAccountsAreRead(t *testing.T) {
	t.Parallel()
	client := requester{client: stremio.NewClient("test"), pacer: NewPacer(0)}
	for _, tc := range []struct {
		formats   []string
		extension string
	}{
		{[]string{"m3u8", "ts", "rtmp"}, ".ts"},
		{[]string{"m3u8"}, ".m3u8"},
		{nil, ".ts"},
	} {
		x := newXtreamServer(t, tc.formats...)
		account := x.account("p@ss word")
		address, err := account.address()
		if err != nil {
			t.Fatal(err)
		}
		list, err := fetch(t.Context(), client, accountOf(addons.KindXtream, address), false, livePart)
		entries := list.entries
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 2 {
			t.Fatalf("channels: %+v", entries)
		}
		zeb, orbe := entries[0], entries[1]
		if zeb.ID != "101" || zeb.Name != "ZZ| Zeb One" || zeb.Number != 1 || zeb.Group != "News" || zeb.GuideID != "zeb.zz" ||
			zeb.Logo != "https://img.example/zeb.png" || zeb.URL != x.url+"/live/user/p@ss%20word/101"+tc.extension {
			t.Errorf("formats %v: %+v", tc.formats, zeb)
		}
		if orbe.ID != "103" || orbe.Group != "Kids" || orbe.Number != 3 || orbe.GuideID != "" {
			t.Errorf("formats %v: %+v", tc.formats, orbe)
		}
	}
	x := newXtreamServer(t, "ts")
	address, _ := x.account("wrong").address()
	if _, err := fetch(t.Context(), client, accountOf(addons.KindXtream, address), false, livePart); !errors.Is(err, ErrLoginRefused) {
		t.Errorf("a refused account: %v", err)
	}
	if _, err := fetch(t.Context(), client, accountOf(addons.KindXtream, address), true, livePart); !errors.Is(err, stremio.ErrPrivateNetwork) {
		t.Errorf("a confined source on this machine: %v", err)
	}
}

func TestAccountsAndAddresses(t *testing.T) {
	t.Parallel()
	account := Account{Kind: addons.KindXtream, Server: " https://tv.example:8080/ ", Username: "user", Password: "p@ss&word"}
	address, err := account.address()
	if err != nil {
		t.Fatal(err)
	}
	back := accountOf(addons.KindXtream, address)
	if back.Server != "https://tv.example:8080" || back.Username != "user" || back.Password != "p@ss&word" {
		t.Errorf("account read back: %+v", back)
	}
	if guide := ProviderGuide(back); guide != "https://tv.example:8080/xmltv.php?password=p%40ss%26word&username=user" {
		t.Errorf("provider guide: %s", guide)
	}
	if redacted := Redact(address); redacted != "https://tv.example:8080/…" || strings.Contains(redacted, "user") {
		t.Errorf("redacted: %s", redacted)
	}
	for _, bad := range []Account{
		{Kind: addons.KindM3U, URL: "ftp://tv.example/list.m3u"},
		{Kind: addons.KindM3U, URL: "list.m3u"},
		{Kind: addons.KindXtream, Server: "https://tv.example", Username: "user"},
		{Kind: addons.KindXtream, Server: "https://tv.example?x=1", Username: "user", Password: "pw"},
		{Kind: "other", URL: "https://tv.example/list.m3u"},
	} {
		if _, err := bad.address(); !errors.Is(err, ErrInvalidAddress) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}
