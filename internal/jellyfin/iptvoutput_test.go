package jellyfin

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/plays"
)

// playlistProvider serves an M3U list of two channels, a guide for the
// first, and their streams: the bytes of stream, an MPEG-TS file, when
// set. Its "own" account lists one channel of its own.
type playlistProvider struct {
	url     string
	streams atomic.Int32
}

func newPlaylistProvider(t *testing.T, stream []byte) *playlistProvider {
	t.Helper()
	p := &playlistProvider{}
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format("20060102150405 -0700") }
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/get.php" && r.URL.Query().Get("username") == "own":
			_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 group-title=\"Mine\",Private Corner\n%s/live/own.ts\n", server.URL)
		case r.URL.Path == "/get.php":
			_, _ = fmt.Fprintf(w, "#EXTM3U\n"+
				"#EXTINF:-1 tvg-id=\"zeb.zz\" tvg-chno=\"5\" tvg-logo=\"%[1]s/zeb.png\" group-title=\"News\",Zeb \"One\"\n%[1]s/live/one.ts\n"+
				"#EXTINF:-1 group-title=\"Kids\",Orbe Junior\n%[1]s/live/two.ts\n", server.URL)
		case r.URL.Path == "/epg.xml":
			_, _ = fmt.Fprintf(w, `<tv><channel id="zeb.zz"><display-name>Zeb</display-name></channel>
				<programme channel="zeb.zz" start="%s" stop="%s"><title>Zeb Tonight</title><sub-title>Part &amp; Parcel</sub-title>
				<desc>A &lt;bold&gt; story</desc><category>News</category><episode-num system="xmltv_ns">1.4.</episode-num>
				<icon src="%s/tonight.jpg"/><new/></programme>
				<programme channel="zeb.zz" start="%s" stop="%s"><title>Zeb Tomorrow</title><previously-shown/></programme></tv>`,
				at(-time.Hour), at(time.Hour), server.URL, at(24*time.Hour), at(25*time.Hour))
		case r.URL.Path == "/zeb.png" || r.URL.Path == "/tonight.jpg":
			picture := image.NewRGBA(image.Rect(0, 0, 8, 8))
			w.Header().Set("Content-Type", "image/png")
			_ = png.Encode(w, picture)
		case strings.HasPrefix(r.URL.Path, "/live/") && stream != nil:
			p.streams.Add(1)
			w.Header().Set("Content-Type", "video/mp2t")
			// As a live source: a piece at a time, again and again, until
			// the reader leaves.
			for r.Context().Err() == nil {
				for at := 0; at < len(stream) && r.Context().Err() == nil; at += 32 << 10 {
					if _, err := w.Write(stream[at:min(at+32<<10, len(stream))]); err != nil {
						return
					}
					w.(http.Flusher).Flush()
					time.Sleep(20 * time.Millisecond)
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	p.url = server.URL
	return p
}

// playlistServer is a test server with the server's source of provider
// and the playlists for IPTV apps on, serving the Jellyfin API and the
// routes of IPTV apps at url, as package server does.
type playlistServer struct {
	testServer
	url    string
	source accounts.ID
}

func newPlaylistServer(t *testing.T, provider *playlistProvider, configure ...func(*Options, *pgxpool.Pool)) playlistServer {
	t.Helper()
	s := newProbingServer(t, 3, "ffprobe-not-installed", configure...)
	// A stream's link is checked again, and the stream reported, at once.
	s.handler.iptvRecheck, s.handler.iptvReport = 100*time.Millisecond, 100*time.Millisecond
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists, settings.PersonalAddons = true, true })
	addon, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Provider", Guide: provider.url + "/epg.xml",
		Account: iptv.Account{Kind: addons.KindM3U, URL: provider.url + "/get.php?username=user&password=secret"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.library.RefreshGuide(t.Context(), addons.Shared(), addons.LibraryKey{AddonID: addon.ID, CatalogType: "tv", CatalogID: "channels"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/iptv/", s.handler.AppPlaylists())
	mux.Handle("/", s.handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return playlistServer{testServer: s, url: server.URL, source: addon.ID}
}

// viewer is a member allowed IPTV playlists, with a link of theirs.
func (s playlistServer) viewer(t *testing.T, name string, change func(*accounts.UserChanges)) (accounts.User, string) {
	t.Helper()
	user := s.user(name, func(c *accounts.UserChanges) {
		c.IptvPlaylists, c.UseSharedAddons = new(true), new(true)
		if change != nil {
			change(c)
		}
	})
	_, token, err := s.store.CreateAppLink(t.Context(), user.ID, accounts.AppLinkIPTV, name+"'s TV")
	if err != nil {
		t.Fatal(err)
	}
	return user, token
}

// getIPTV gets the address, with header's lines, and returns the answer and
// its body.
func getIPTV(t *testing.T, address string, header http.Header) (*http.Response, []byte) {
	t.Helper()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	maps := request.Header
	for name, values := range header {
		maps[name] = values
	}
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response, body
}

// m3uEntry is a channel of an M3U playlist: its attributes, its name and
// its address.
type m3uEntry struct {
	attributes      map[string]string
	name, address   string
	attributeString string
}

func parseM3U(t *testing.T, body string) (string, []m3uEntry) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "#EXTM3U") {
		t.Fatalf("no M3U: %q", body)
	}
	var entries []m3uEntry
	for i := 1; i+1 < len(lines); i += 2 {
		info, ok := strings.CutPrefix(lines[i], "#EXTINF:-1 ")
		if !ok {
			t.Fatalf("line %d: %q", i, lines[i])
		}
		attributes, name, _ := strings.Cut(info, ",")
		entry := m3uEntry{attributes: map[string]string{}, name: name, address: lines[i+1], attributeString: attributes}
		for rest := attributes; rest != ""; {
			key, value, _ := strings.Cut(strings.TrimSpace(rest), `="`)
			value, rest, _ = strings.Cut(value, `"`)
			entry.attributes[key] = value
		}
		entries = append(entries, entry)
	}
	return lines[0], entries
}

// An IPTV app's playlist lists the channels the user's apps list, with
// their numbers, names, groups and Polyfin's logos, and the guide's
// identifiers; each plays from Polyfin, the provider's address nowhere.
// Another user's own channels are not among them.
func TestIPTVPlaylistListsTheUsersChannels(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newPlaylistServer(t, provider)
	alice, aliceLink := s.viewer(t, "alice", nil)
	bob, bobLink := s.viewer(t, "bob", func(c *accounts.UserChanges) { c.PersonalAddons = new(true) })
	if _, err := s.iptv.Add(t.Context(), addons.Personal(bob.ID), iptv.NewSource{Name: "Mine",
		Account: iptv.Account{Kind: addons.KindM3U, URL: provider.url + "/get.php?username=own&password=secret"}}, false); err != nil {
		t.Fatal(err)
	}
	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) != 2 {
		t.Fatalf("alice's channels: %+v %v", channels, err)
	}

	response, body := getIPTV(t, s.url+"/iptv/"+aliceLink+"/playlist.m3u", nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "audio/x-mpegurl") {
		t.Fatalf("playlist: %d %v %s", response.StatusCode, response.Header, body)
	}
	head, entries := parseM3U(t, string(body))
	guide := s.url + "/iptv/" + aliceLink + "/guide.xml"
	if head != `#EXTM3U url-tvg="`+guide+`" x-tvg-url="`+guide+`"` {
		t.Errorf("head: %q", head)
	}
	if len(entries) != 2 {
		t.Fatalf("entries: %+v", entries)
	}
	zeb, orbe := entries[0], entries[1]
	if zeb.attributes["tvg-id"] != channels[0].ID.String() || zeb.attributes["tvg-chno"] != "5" || zeb.name != "Zeb 'One'" ||
		zeb.attributes["tvg-name"] != "Zeb 'One'" || zeb.attributes["group-title"] != "News" ||
		zeb.attributes["tvg-logo"] != s.url+"/Items/"+channels[0].ID.String()+"/Images/Primary?tag="+library.ImageTag(provider.url+"/zeb.png") {
		t.Errorf("first channel: %+v", zeb)
	}
	if zeb.address != s.url+"/iptv/"+aliceLink+"/channels/"+channels[0].ID.String()+".ts" {
		t.Errorf("first channel's stream: %q", zeb.address)
	}
	if orbe.attributes["tvg-id"] != channels[1].ID.String() || orbe.attributes["group-title"] != "Kids" || orbe.name != "Orbe Junior" {
		t.Errorf("second channel: %+v", orbe)
	}
	if _, ok := orbe.attributes["tvg-logo"]; ok {
		t.Errorf("a logo for a channel without one: %+v", orbe)
	}
	if strings.Contains(string(body), provider.url) || strings.Contains(string(body), "Private Corner") {
		t.Errorf("the provider's addresses or another user's channel: %s", body)
	}
	// The logo is Polyfin's, found without credentials.
	if response, _ := getIPTV(t, zeb.attributes["tvg-logo"], nil); response.StatusCode == http.StatusNotFound {
		t.Errorf("the logo: %d", response.StatusCode)
	}

	_, body = getIPTV(t, s.url+"/iptv/"+bobLink+"/playlist.m3u", nil)
	if _, entries := parseM3U(t, string(body)); len(entries) != 3 || entries[2].name != "Private Corner" {
		t.Errorf("bob's playlist: %s", body)
	}
}

// xmltvGuide is what a test reads of an XMLTV guide.
type xmltvGuide struct {
	XMLName  xml.Name `xml:"tv"`
	Channels []struct {
		ID    string   `xml:"id,attr"`
		Names []string `xml:"display-name"`
		Icon  struct {
			Src string `xml:"src,attr"`
		} `xml:"icon"`
	} `xml:"channel"`
	Programmes []struct {
		Start      string   `xml:"start,attr"`
		Stop       string   `xml:"stop,attr"`
		Channel    string   `xml:"channel,attr"`
		Title      string   `xml:"title"`
		SubTitle   string   `xml:"sub-title"`
		Desc       string   `xml:"desc"`
		Categories []string `xml:"category"`
		Icon       struct {
			Src string `xml:"src,attr"`
		} `xml:"icon"`
		Episodes []struct {
			System string `xml:"system,attr"`
			Value  string `xml:",chardata"`
		} `xml:"episode-num"`
		New      *struct{} `xml:"new"`
		Repeated *struct{} `xml:"previously-shown"`
	} `xml:"programme"`
}

// An IPTV app's guide is XMLTV of the playlist's channels, by the same
// identifiers, with the programmes over the guide's days: titles,
// episode titles, descriptions, categories, episode numbers, icons served
// by Polyfin, and the guide's marks. The .gz address gives it gzipped.
func TestIPTVGuideIsXMLTVOfThePlaylistsChannels(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newPlaylistServer(t, provider)
	alice, link := s.viewer(t, "alice", nil)
	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) != 2 {
		t.Fatalf("channels: %+v %v", channels, err)
	}
	response, body := getIPTV(t, s.url+"/iptv/"+link+"/guide.xml", nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "application/xml") ||
		!bytes.HasPrefix(body, []byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE tv SYSTEM \"xmltv.dtd\">\n")) {
		t.Fatalf("guide: %d %v %s", response.StatusCode, response.Header, body)
	}
	var guide xmltvGuide
	if err := xml.Unmarshal(body, &guide); err != nil {
		t.Fatalf("not XML: %v\n%s", err, body)
	}
	if len(guide.Channels) != 2 || guide.Channels[0].ID != channels[0].ID.String() || !slices.Equal(guide.Channels[0].Names, []string{`Zeb "One"`, "5"}) ||
		!strings.HasPrefix(guide.Channels[0].Icon.Src, s.url+"/Items/"+channels[0].ID.String()+"/Images/Primary?tag=") ||
		guide.Channels[1].ID != channels[1].ID.String() {
		t.Errorf("channels: %+v", guide.Channels)
	}
	if len(guide.Programmes) != 2 {
		t.Fatalf("programmes: %+v", guide.Programmes)
	}
	tonight, tomorrow := guide.Programmes[0], guide.Programmes[1]
	if tonight.Channel != channels[0].ID.String() || tonight.Title != "Zeb Tonight" || tonight.SubTitle != "Part & Parcel" ||
		tonight.Desc != "A <bold> story" || !slices.Equal(tonight.Categories, []string{"News"}) || tonight.New == nil || tonight.Repeated != nil ||
		len(tonight.Episodes) != 2 || tonight.Episodes[0].Value != "1.4." || tonight.Episodes[1].Value != "S02E05" ||
		!strings.HasPrefix(tonight.Icon.Src, s.url+"/Items/") || strings.Contains(string(body), provider.url) {
		t.Errorf("tonight: %+v", tonight)
	}
	if _, err := time.Parse("20060102150405 -0700", tonight.Start); err != nil || !strings.HasSuffix(tonight.Stop, " +0000") {
		t.Errorf("times: %q %q", tonight.Start, tonight.Stop)
	}
	if tomorrow.Title != "Zeb Tomorrow" || tomorrow.Repeated == nil || tomorrow.New != nil || len(tomorrow.Episodes) != 0 {
		t.Errorf("tomorrow: %+v", tomorrow)
	}
	// Its icon is served by Polyfin, which read it in the guide.
	if response, _ := getIPTV(t, tonight.Icon.Src, nil); response.StatusCode == http.StatusNotFound {
		t.Errorf("the programme's icon: %d", response.StatusCode)
	}

	response, compressed := getIPTV(t, s.url+"/iptv/"+link+"/guide.xml.gz", nil)
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/gzip" || err != nil {
		t.Fatalf("gzipped guide: %d %v %v", response.StatusCode, response.Header, err)
	}
	if plain, _ := io.ReadAll(reader); !bytes.Equal(plain, body) {
		t.Errorf("the gzipped guide differs:\n%s", plain)
	}
	if response.Header.Get("ETag") == "" || response.Header.Get("ETag") == iptvTagOf(t, s.url+"/iptv/"+link+"/guide.xml") {
		t.Errorf("the gzipped guide's ETag: %q", response.Header.Get("ETag"))
	}
}

func iptvTagOf(t *testing.T, address string) string {
	t.Helper()
	response, _ := getIPTV(t, address, nil)
	return response.Header.Get("ETag")
}

// The playlist and the guide answer 304 to an app that holds them, by
// their ETag or their date, until what they list changes.
func TestIPTVAnswersAreNotSentAgainUnchanged(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newPlaylistServer(t, provider)
	_, link := s.viewer(t, "alice", nil)
	for _, name := range []string{"playlist.m3u", "guide.xml"} {
		address := s.url + "/iptv/" + link + "/" + name
		first, body := getIPTV(t, address, nil)
		etag, modified := first.Header.Get("ETag"), first.Header.Get("Last-Modified")
		if first.StatusCode != http.StatusOK || !strings.HasPrefix(etag, `"`) || modified == "" || len(body) == 0 {
			t.Fatalf("%s: %d %v", name, first.StatusCode, first.Header)
		}
		if again, body := getIPTV(t, address, http.Header{"If-None-Match": {etag}}); again.StatusCode != http.StatusNotModified || len(body) != 0 ||
			again.Header.Get("ETag") != etag {
			t.Errorf("%s by its ETag: %d %v", name, again.StatusCode, again.Header)
		}
		// The ETag package server's compress gives the gzipped answer is
		// answered 304 before the answer is written.
		gzipped := strings.TrimSuffix(etag, `"`) + `-gzip"`
		if again, body := getIPTV(t, address, http.Header{"If-None-Match": {gzipped}}); again.StatusCode != http.StatusNotModified || len(body) != 0 ||
			again.Header.Get("ETag") != gzipped || !strings.Contains(again.Header.Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s by its gzipped ETag: %d %v", name, again.StatusCode, again.Header)
		}
		if again, _ := getIPTV(t, address, http.Header{"If-Modified-Since": {modified}}); again.StatusCode != http.StatusNotModified {
			t.Errorf("%s by its date: %d", name, again.StatusCode)
		}
		if again, _ := getIPTV(t, address, http.Header{"If-None-Match": {`"other"`}, "If-Modified-Since": {modified}}); again.StatusCode != http.StatusOK {
			t.Errorf("%s with another ETag: %d", name, again.StatusCode)
		}
	}
	tags := map[string]string{}
	for _, name := range []string{"playlist.m3u", "guide.xml"} {
		tags[name] = iptvTagOf(t, s.url+"/iptv/"+link+"/"+name)
	}
	excluded := []string{"g:Kids"}
	if err := s.iptv.Update(t.Context(), addons.Shared(), s.source, iptv.Changes{Options: &iptv.OptionsPatch{Excluded: &excluded}}, false); err != nil {
		t.Fatal(err)
	}
	for name, tag := range tags {
		address := s.url + "/iptv/" + link + "/" + name
		if again, body := getIPTV(t, address, http.Header{"If-None-Match": {tag}}); again.StatusCode != http.StatusOK || strings.Contains(string(body), "Orbe") {
			t.Errorf("%s once a channel left: %d %s", name, again.StatusCode, body)
		}
	}
}

// A user's guides are written one at a time: while one of alice's is
// written, to an app however slow, her other apps wait for it without a
// place among the guides written at once, and bob's guide is written.
func TestIPTVGuidesTakeOnePlaceAUser(t *testing.T) {
	t.Parallel()
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, aliceLink := s.viewer(t, "alice", nil)
	_, bobLink := s.viewer(t, "bob", nil)
	// The guide of alice's being written holds her place and one of the
	// server's.
	release, err := s.handler.iptvGuideUsers.take(t.Context(), alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.handler.iptvGuides <- struct{}{}
	var waited sync.WaitGroup
	for range iptvGuidesAtOnce {
		waited.Go(func() {
			short, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			request, _ := http.NewRequestWithContext(short, http.MethodGet, s.url+"/iptv/"+aliceLink+"/guide.xml", nil)
			if response, err := testClient.Do(request); err == nil {
				response.Body.Close()
				t.Errorf("another guide of alice's while hers is written: %d", response.StatusCode)
			}
		})
	}
	if response, _ := getIPTV(t, s.url+"/iptv/"+bobLink+"/guide.xml", nil); response.StatusCode != http.StatusOK {
		t.Errorf("bob's guide while alice's apps wait: %d", response.StatusCode)
	}
	waited.Wait()
	if taken := len(s.handler.iptvGuides); taken != 1 {
		t.Errorf("places taken once alice's apps gave up: %d", taken)
	}
	<-s.handler.iptvGuides
	release()
	if response, _ := getIPTV(t, s.url+"/iptv/"+aliceLink+"/guide.xml", nil); response.StatusCode != http.StatusOK {
		t.Errorf("alice's guide once hers was written: %d", response.StatusCode)
	}
}

// A link opens the routes of IPTV apps only, of its own user, and is
// refused at once once revoked, once the setting is off, once its user
// loses Live TV, outside their hours or outside the local network they
// keep to; tokens that are no link's are counted, and a client that sends
// too many is refused them, while its valid links still open.
func TestIPTVLinksAreRefusedAtOnce(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newPlaylistServer(t, provider)
	alice, link := s.viewer(t, "alice", nil)
	playlist := func(token string) int {
		t.Helper()
		response, _ := getIPTV(t, s.url+"/iptv/"+token+"/playlist.m3u", nil)
		return response.StatusCode
	}
	if status := playlist(link); status != http.StatusOK {
		t.Fatalf("the playlist: %d", status)
	}
	// The token is no Jellyfin token.
	if status, _ := s.call(http.MethodGet, "/Users/Me?api_key="+link, "", nil); status != http.StatusUnauthorized {
		t.Errorf("the link as an API key: %d", status)
	}
	if status, _ := s.call(http.MethodGet, "/Users/Me", app("tv", link), nil); status != http.StatusUnauthorized {
		t.Errorf("the link as a token: %d", status)
	}
	links, err := s.store.AppLinks(t.Context(), alice.ID, accounts.AppLinkIPTV)
	if err != nil || len(links) != 1 {
		t.Fatalf("links: %+v %v", links, err)
	}
	if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkIPTV, &alice.ID); err != nil {
		t.Fatal(err)
	}
	if status := playlist(link); status != http.StatusUnauthorized {
		t.Errorf("a revoked link: %d", status)
	}

	_, link = s.viewer(t, "bob", nil)
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = false })
	if status := playlist(link); status != http.StatusForbidden {
		t.Errorf("a link while the setting is off: %d", status)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = true })
	carol, link := s.viewer(t, "carol", nil)
	s.limit(t, carol, func(c *accounts.UserChanges) { c.LiveTv = new(false) })
	if status := playlist(link); status != http.StatusUnauthorized {
		t.Errorf("a link of a user without Live TV: %d", status)
	}
	// Hours that exclude now refuse the link, as the local network does
	// outside it; neither counts a failure.
	day := time.Now().Add(72 * time.Hour).Weekday().String()
	_, late := s.viewer(t, "erin", func(c *accounts.UserChanges) {
		c.AccessSchedules = &[]accounts.AccessSchedule{{Day: day, StartHour: 0, EndHour: 23}}
	})
	if status := playlist(late); status != http.StatusForbidden {
		t.Errorf("a link outside its user's hours: %d", status)
	}
	_, home := s.viewer(t, "fay", func(c *accounts.UserChanges) { c.RemoteAccess = new(false) })
	from := func(address string) int {
		t.Helper()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/iptv/"+home+"/playlist.m3u", nil)
		request.RemoteAddr = address
		recorder := httptest.NewRecorder()
		forwarded.New(s.store.KnownProxies, nil).Handler(s.handler.AppPlaylists()).ServeHTTP(recorder, request)
		return recorder.Code
	}
	if status := from("203.0.113.9:41000"); status != http.StatusForbidden {
		t.Errorf("a link from outside the local network its user keeps to: %d", status)
	}
	if status := from("192.168.1.20:41000"); status != http.StatusOK {
		t.Errorf("the same link from the local network: %d", status)
	}

	// The test server counts 3 failures: the revoked link and the link of
	// the user without Live TV are two; malformed tokens count none.
	if status := playlist("not-a-token"); status != http.StatusUnauthorized {
		t.Errorf("a malformed token: %d", status)
	}
	unknown := "A" + link[1:]
	if unknown == link {
		unknown = "B" + link[1:]
	}
	if status := playlist(unknown); status != http.StatusUnauthorized {
		t.Errorf("an unknown token: %d", status)
	}
	if status := playlist(unknown); status != http.StatusTooManyRequests {
		t.Errorf("an unknown token past the client's failures: %d", status)
	}
	_, fresh := s.viewer(t, "dana", nil)
	if status := playlist(fresh); status != http.StatusOK {
		t.Errorf("a valid link of a client past its failures: %d", status)
	}
}

// tsStream makes ten seconds of MPEG-TS with the FFmpeg of the tests, or
// skips the test without one.
func tsStream(t *testing.T) []byte {
	t.Helper()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set POLYFIN_TEST_FFMPEG to stream a channel")
	}
	file := filepath.Join(t.TempDir(), "live.ts")
	if out, err := exec.CommandContext(t.Context(), ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", "10", "-c:v", "libx264", "-preset", "veryfast", "-g", "25", "-pix_fmt", "yuv420p",
		"-c:a", "aac", file).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// seedTSAnalysis seeds the analysis of a channel's MPEG-TS stream, of
// height lines.
func seedTSAnalysis(t *testing.T, s testServer, user accounts.User, channel accounts.ID, height int) {
	t.Helper()
	versions, err := s.library.Versions(t.Context(), user, channel)
	if err != nil || len(versions) != 1 {
		t.Fatalf("channel streams: %v %v", versions, err)
	}
	probe, err := os.ReadFile(filepath.Join(playbackFixtures, "probes", "h264-aac-mp4.json"))
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := media.Parse(probe)
	if err != nil {
		t.Fatal(err)
	}
	analysis.Format, analysis.Duration, analysis.Remote = "mpegts", 0, true
	for i := range analysis.Streams {
		if analysis.Streams[i].Type == "video" {
			analysis.Streams[i].Height = height
		}
	}
	data, _ := json.Marshal(analysis)
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO media_analyses (version_id, analysis) VALUES ($1, $2)", versions[0].ID, data); err != nil {
		t.Fatal(err)
	}
}

// A channel of the playlist plays from Polyfin as MPEG-TS, relayed from
// its feed, as one of its user's playbacks at once, reported as it starts:
// past their limit, a stream from another app is refused until the first
// app leaves. A stream taller than the user's quality group is refused.
func TestIPTVStreamsPlayThroughPolyfin(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, tsStream(t))
	var mu sync.Mutex
	var started, progressed []plays.Playback
	tracker := plays.NewTracker(func(c plays.Change) {
		mu.Lock()
		defer mu.Unlock()
		switch c.Kind {
		case plays.Started:
			started = append(started, c.Playback)
		case plays.Progressed:
			progressed = append(progressed, c.Playback)
		}
	})
	s := newPlaylistServer(t, provider, func(o *Options, _ *pgxpool.Pool) { o.Plays = tracker })
	alice, link := s.viewer(t, "alice", func(c *accounts.UserChanges) { c.MaxPlaybacks = new(1) })
	_, other, err := s.store.CreateAppLink(t.Context(), alice.ID, accounts.AppLinkIPTV, "Bedroom")
	if err != nil {
		t.Fatal(err)
	}
	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) != 2 {
		t.Fatalf("channels: %+v %v", channels, err)
	}
	seedTSAnalysis(t, s.testServer, alice, channels[0].ID, 360)
	seedTSAnalysis(t, s.testServer, alice, channels[1].ID, 1080)
	stream := func(token string, channel accounts.ID) *http.Response {
		t.Helper()
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+"/iptv/"+token+"/channels/"+channel.String()+".ts", nil)
		response, err := testClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	first := stream(link, channels[0].ID)
	head := make([]byte, 188*4)
	if _, err := io.ReadFull(first.Body, head); first.StatusCode != http.StatusOK || first.Header.Get("Content-Type") != "video/mp2t" || err != nil ||
		head[0] != 0x47 || head[188] != 0x47 {
		t.Fatalf("the stream: %d %v %v % x", first.StatusCode, first.Header, err, head[:4])
	}
	// Its start is reported as its first bytes go out, before its first
	// progress report.
	mu.Lock()
	if !slices.ContainsFunc(started, func(p plays.Playback) bool { return p.App == iptvApp && p.Title.Item == channels[0].ID }) {
		t.Errorf("the stream's start told: %+v", started)
	}
	mu.Unlock()
	if provider.streams.Load() != 1 {
		t.Errorf("the provider was asked %d times", provider.streams.Load())
	}
	// Each stream is a playback: the same link in a second app is refused
	// as another link is.
	if again := stream(link, channels[0].ID); again.StatusCode != http.StatusTooManyRequests {
		t.Errorf("the same link in a second app past the limit: %d", again.StatusCode)
		again.Body.Close()
	}
	if second := stream(other, channels[0].ID); second.StatusCode != http.StatusTooManyRequests {
		t.Errorf("a second app past the limit: %d", second.StatusCode)
		second.Body.Close()
	}
	// The stream is listed among the sessions, and reported as it plays.
	sessions, err := s.handler.LiveSessions(t.Context())
	if err != nil || len(sessions) != 1 || sessions[0].Device.Client != iptvApp || sessions[0].Device.DeviceName != "alice's TV" ||
		sessions[0].Item.ID != channels[0].ID || sessions[0].User.ID != alice.ID {
		t.Errorf("sessions while the stream plays: %+v %v", sessions, err)
	}
	eventually(t, "the stream reported as it plays", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.ContainsFunc(progressed, func(p plays.Playback) bool { return p.App == iptvApp && p.Title.Item == channels[0].ID })
	})
	first.Body.Close()
	eventually(t, "the first app's place given back", func() bool {
		second := stream(other, channels[0].ID)
		defer second.Body.Close()
		return second.StatusCode == http.StatusOK
	})
	s.limit(t, alice, func(c *accounts.UserChanges) { c.QualityGroup = new(720) })
	// A stream taller than the quality group is converted down, once the
	// last stream gave its place back.
	eventually(t, "a stream taller than the quality group, converted", func() bool {
		tall := stream(other, channels[1].ID)
		defer tall.Body.Close()
		if tall.StatusCode == http.StatusTooManyRequests {
			return false
		}
		if _, err := io.ReadFull(tall.Body, head); tall.StatusCode != http.StatusOK || err != nil || head[0] != 0x47 {
			t.Errorf("a stream taller than the quality group, converted: %d %v % x", tall.StatusCode, err, head[:4])
		}
		return true
	})
	eventually(t, "the converted stream's place given back", func() bool {
		s.limit(t, alice, func(c *accounts.UserChanges) { c.VideoTranscoding = new(false) })
		refused := stream(other, channels[1].ID)
		defer refused.Body.Close()
		return refused.StatusCode == http.StatusForbidden
	})
}

// A stream playing ends within a recheck once its link no longer opens
// it: revoked, its user disabled, the permission taken away, or the
// setting turned off.
func TestIPTVStreamsEndOnceTheirLinkNoLongerOpens(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, tsStream(t))
	s := newPlaylistServer(t, provider)
	first, _ := s.viewer(t, "first", nil)
	channels, err := s.library.Channels(t.Context(), first)
	if err != nil || len(channels) != 2 {
		t.Fatalf("channels: %+v %v", channels, err)
	}
	seedTSAnalysis(t, s.testServer, first, channels[0].ID, 360)
	ends := func(name, token string, change func()) {
		t.Helper()
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+"/iptv/"+token+"/channels/"+channels[0].ID.String()+".ts", nil)
		response, err := testClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		head := make([]byte, 188)
		if _, err := io.ReadFull(response.Body, head); response.StatusCode != http.StatusOK || err != nil {
			t.Fatalf("%s: the stream %d %v", name, response.StatusCode, err)
		}
		change()
		ended := make(chan struct{})
		go func() {
			_, _ = io.Copy(io.Discard, response.Body)
			close(ended)
		}()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Errorf("%s: the stream played on", name)
		}
	}
	revoked, link := s.viewer(t, "revoked", nil)
	ends("revoked", link, func() {
		links, err := s.store.AppLinks(t.Context(), revoked.ID, accounts.AppLinkIPTV)
		if err != nil || len(links) != 1 {
			t.Fatalf("links: %+v %v", links, err)
		}
		if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkIPTV, &revoked.ID); err != nil {
			t.Fatal(err)
		}
	})
	disabled, link := s.viewer(t, "disabled", nil)
	ends("user disabled", link, func() { s.limit(t, disabled, func(c *accounts.UserChanges) { c.IsDisabled = new(true) }) })
	withdrawn, link := s.viewer(t, "withdrawn", nil)
	ends("permission taken", link, func() { s.limit(t, withdrawn, func(c *accounts.UserChanges) { c.IptvPlaylists = new(false) }) })
	_, link = s.viewer(t, "off", nil)
	ends("setting off", link, func() { s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = false }) })
}
