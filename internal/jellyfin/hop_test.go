package jellyfin

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/source"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A player sent to a source from an address holding its token, as ApiKey
// or api_key, and following the redirections as Go's HTTP client does,
// sending on as Referer the address it left, reaches the source without
// the token: through a ticket of Polyfin's, whose address is all the
// source sees as Referer. The ticket sends players on as long as it lasts,
// as one asking twice, and an unknown one sends nobody anywhere.
func TestATokenInTheAddressNeverReachesTheSource(t *testing.T) {
	t.Parallel()
	const file = "the movie's bytes, all of them"
	movie := stremio.Meta{ID: "tt3000", Type: "movie", Name: "Played", Runtime: "2h", Year: "2010", Released: "2010-01-01T00:00:00.000Z"}
	var mu sync.Mutex
	var seen []string
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		switch {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "direct", Name: "Direct", Version: "1", Types: []string{"movie"}, IDPrefixes: []string{"tt"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}})
		case strings.HasPrefix(path, "/catalog/movie/top"):
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{movie}})
		case path == "/meta/movie/tt3000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie})
		case path == "/stream/movie/tt3000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{
				{Name: "Redirected", URL: "http://" + publicSource + "/files/redirected.mp4", BehaviorHints: stremio.StreamBehavior{Filename: "Played.mp4"}},
			}})
		case strings.HasPrefix(path, "/files/"):
			// What the source's host sees of each request: its address and
			// every header, Referer included.
			var headers strings.Builder
			_ = r.Header.Write(&headers)
			mu.Lock()
			seen = append(seen, r.URL.String()+"\n"+headers.String())
			mu.Unlock()
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(file))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(addon.Close)
	host := strings.TrimPrefix(addon.URL, "http://")
	s := newServerReaching(t, 10, "ffprobe-not-installed", func(o source.Opener) source.Opener { return reachedAt{Opener: o, local: host} })
	user := s.user("member", nil)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), addon.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	s.setting(t, func(settings *accounts.Settings) {
		settings.SyncAddonSubtitles = false
		settings.SendToSource = accounts.SendToSourceEveryone
	})
	token := s.signIn("member", "tv")
	var views, page QueryResult
	s.get(t, "/UserViews", token, &views)
	s.get(t, "/Items?ParentId="+views.Items[0].Id, token, &page)
	item := page.Items[0].Id
	p := playbackSetup{testServer: s, token: token, user: user, movie: item}
	id, _ := accounts.ParseID(item)
	versions, err := s.library.Versions(t.Context(), user, id)
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions of %s: %+v %v", item, versions, err)
	}
	p.versions = versions
	p.listed(t, user, item)
	p.analyzed(t, p.versions[0], "h264-aac-mp4")

	// Go's own client, which sends on as Referer the address it left; the
	// source's public address is the addon's server.
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == publicSource+":80" {
			address = host
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}}
	for _, name := range []string{"ApiKey", "api_key"} {
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+"/Videos/"+item+"/stream?static=true&mediaSourceId="+
			p.versions[0].ID.String()+"&"+name+"="+token, nil)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || string(body) != file || response.Request.URL.Host != publicSource {
			t.Fatalf("%s: %d from %s, %q; want the file from the source", name, response.StatusCode, response.Request.URL, body)
		}
	}
	// Polyfin checks the source answers before it sends a player there:
	// its own requests carry no Referer; the players' carry the address
	// they left.
	mu.Lock()
	all := seen
	mu.Unlock()
	var requests []string
	for _, request := range all {
		if strings.Contains(request, token) {
			t.Errorf("the source saw the token:\n%s", request)
		}
		if strings.Contains(request, "Referer: ") {
			requests = append(requests, request)
		}
	}
	if len(requests) != 2 {
		t.Fatalf("the source saw %d requests of players, want 2:\n%s", len(requests), strings.Join(all, "\n"))
	}
	for _, request := range requests {
		if !strings.Contains(request, "Referer: "+s.url+playback.HopPath) {
			t.Errorf("the source saw another address than a ticket's as Referer:\n%s", request)
		}
	}

	// The ticket the last request was sent through sends players on again
	// while it lasts; an unknown one does not.
	ticket := requests[1][strings.Index(requests[1], "Referer: ")+len("Referer: "):]
	ticket = strings.TrimSpace(ticket[:strings.IndexByte(ticket, '\n')])
	for address, want := range map[string]int{ticket: http.StatusFound, s.url + playback.HopPath + "unknown": http.StatusNotFound} {
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
		response, err := noRedirects.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != want || want == http.StatusFound && (response.Header.Get("Location") != "http://"+publicSource+"/files/redirected.mp4" ||
			response.Header.Get("Referrer-Policy") != "no-referrer") {
			t.Errorf("%s: %d to %q, want %d", address, response.StatusCode, response.Header.Get("Location"), want)
		}
	}
}
