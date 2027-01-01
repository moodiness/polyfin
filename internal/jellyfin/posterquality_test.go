package jellyfin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/mosaic"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Of what an analysis verifies, the badges chosen show the best of each
// part: 4K is not 1080p, Dolby Vision shows in place of the HDR of its
// base layer unless it is left out, and the sound shows only for a user
// who gets it.
func TestQualityBadgesShowWhatIsChosenOfWhatIsVerified(t *testing.T) {
	t.Parallel()
	all := []string{"4k", "1080p", "hdr", "dolbyvision", "atmos", "dtsx"}
	uhd := library.Quality{Height: 2160, DolbyVision: true, Range: library.HDR10, Atmos: true, DTSX: true}
	for _, c := range []struct {
		name    string
		quality library.Quality
		kinds   []string
		sound   bool
		want    shownQuality
	}{
		{"everything", uhd, all, true, shownQuality{'4', 'v', 'a'}},
		{"nothing chosen", uhd, nil, true, noQuality},
		{"HDR in place of Dolby Vision", uhd, []string{"hdr"}, true, shownQuality{'0', 'h', '0'}},
		{"DTS:X in place of Atmos", uhd, []string{"dtsx"}, true, shownQuality{'0', '0', 'x'}},
		{"sound converted", uhd, all, false, shownQuality{'4', 'v', '0'}},
		{"4K is not 1080p", uhd, []string{"1080p"}, true, noQuality},
		{"1080p", library.Quality{Height: 1080, Range: library.HLG}, all, true, shownQuality{'1', 'g', '0'}},
		{"1440p shows 1080p", library.Quality{Height: 1440}, all, true, shownQuality{'1', '0', '0'}},
		{"8K shows 4K", library.Quality{Height: 4320}, all, true, shownQuality{'4', '0', '0'}},
		{"below 1080p", library.Quality{Height: 720, Range: library.HDR10Plus}, all, true, shownQuality{'0', 'p', '0'}},
		{"SDR", library.Quality{Height: 2160}, []string{"hdr", "dolbyvision"}, true, noQuality},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shownOf(c.quality, c.kinds, c.sound); got != c.want {
				t.Errorf("got %q, want %q", []byte{got.resolution, got.hdr, got.sound}, []byte{c.want.resolution, c.want.hdr, c.want.sound})
			}
		})
	}
	// A version is better by its resolution first, then its HDR, then
	// its sound.
	ordered := []shownQuality{noQuality, {'0', '0', 'x'}, {'0', '0', 'a'}, {'0', 'g', '0'}, {'0', 'h', 'a'}, {'0', 'p', '0'},
		{'0', 'v', '0'}, {'1', '0', '0'}, {'1', 'v', 'a'}, {'4', '0', '0'}, {'4', 'h', '0'}, {'4', 'v', 'x'}, {'4', 'v', 'a'}}
	for i := range ordered {
		for j := range ordered {
			if got := ordered[i].better(ordered[j]); got != (i > j) {
				t.Errorf("%q better than %q: %v", []byte{ordered[i].resolution, ordered[i].hdr, ordered[i].sound},
					[]byte{ordered[j].resolution, ordered[j].hdr, ordered[j].sound}, got)
			}
		}
	}
}

// A tag carries the quality badges after the ratings, and reads back as
// it was drawn; a tag without them reads as before they came, and one
// whose quality part is not one Polyfin writes draws nothing.
func TestQualityBadgesReadBackFromTheirTag(t *testing.T) {
	t.Parallel()
	look := PosterLook{Size: "large", QualityPlace: "bottom-right", QualityStyle: "band"}
	ratings := mosaic.Badges{Star: 7.5, Critics: -1, Audience: 80}
	text := encodeBadges(look.Size, ratings, qualityField(shownQuality{'4', 'p', 'x'}, look))
	if text != "l75_x_80_0_4pxrb" {
		t.Fatalf("encoded %q", text)
	}
	b, size, ok := decodeBadges(text)
	if !ok || size != mosaic.BadgesLarge || b.Star != 7.5 || b.Audience != 80 || !slices.Equal(b.Quality, []string{"4K", "HDR10+", "DTS:X"}) ||
		b.QualityPlace != mosaic.BottomRight || b.QualityStyle != mosaic.QualityBand {
		t.Errorf("decoded %+v %v %v", b, size, ok)
	}
	// Quality alone.
	if b, _, ok := decodeBadges(encodeBadges("medium", mosaic.Badges{Critics: -1, Audience: -1},
		qualityField(shownQuality{'0', 'v', 'a'}, PosterLook{}))); !ok || !slices.Equal(b.Quality, []string{"DV", "Atmos"}) ||
		b.QualityPlace != mosaic.BottomLeft || b.QualityStyle != mosaic.QualityPills {
		t.Errorf("quality alone: %+v %v", b, ok)
	}
	// A tag of before the quality badges.
	if b, _, ok := decodeBadges("m75_x_x_0"); !ok || b.Star != 7.5 || b.Quality != nil {
		t.Errorf("a tag without quality: %+v %v", b, ok)
	}
	for _, bad := range []string{"m75_x_x_0_", "m75_x_x_0_000lp", "m75_x_x_0_4valz", "m75_x_x_0_4vaqp", "m75_x_x_0_5valp",
		"m75_x_x_0_4valpp", "m75_x_x_0_4valp_x", "mx_x_x_0_000lp"} {
		if _, _, ok := decodeBadges(bad); ok {
			t.Errorf("%q read as badges", bad)
		}
	}
}

// qualityAddon serves two movies with the same poster: "Movie", rated
// rating when it is not empty, whose streams are named 2160p and 1080p,
// and "Other", not rated, whose one stream is named 2160p.
func qualityAddon(t *testing.T, poster []byte, rating string) string {
	t.Helper()
	var server *httptest.Server
	movie := func(id, name string) stremio.Meta {
		meta := stremio.Meta{ID: id, Type: "movie", Name: name, Poster: server.URL + "/poster.jpg", ReleaseInfo: "2020"}
		if name == "Movie" {
			meta.ImdbRating = stremio.Text(rating)
		}
		return meta
	}
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "quality", Name: "Quality", Version: "1", Types: []string{"movie"},
				IDPrefixes: []string{"tt"}, Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}},
				Catalogs: []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}})
		case strings.HasPrefix(path, "/catalog/movie/top"):
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{movie("tt0000", "Movie"), movie("tt0001", "Other")}})
		case path == "/meta/movie/tt0000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie("tt0000", "Movie")})
		case path == "/meta/movie/tt0001.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": movie("tt0001", "Other")})
		case path == "/stream/movie/tt0000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{
				{Name: "Source 2160p", Description: "HDR DV Atmos", URL: server.URL + "/files/uhd.mkv",
					BehaviorHints: stremio.StreamBehavior{Filename: "Movie.2160p.mkv", VideoSize: 60_000}},
				{Name: "Source 1080p", URL: server.URL + "/files/hd.mp4",
					BehaviorHints: stremio.StreamBehavior{Filename: "Movie.1080p.mp4", VideoSize: 20_000}},
			}})
		case path == "/stream/movie/tt0001.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{
				{Name: "Source 2160p", Description: "HDR10 Atmos", URL: server.URL + "/files/other.mkv",
					BehaviorHints: stremio.StreamBehavior{Filename: "Other.2160p.mkv", VideoSize: 50_000}},
			}})
		case path == "/poster.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(poster)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

// qualityServer is a server listing qualityAddon's movies, Movie rated
// rating, to two users, a member and another, with their versions listed
// once.
type qualityServer struct {
	testServer
	poster        []byte
	member, other accounts.User
	tokens        map[string]string
	view          string
	movie, others string
	// uhd and hd are Movie's versions, named 2160p and 1080p.
	uhd, hd library.Version
}

func newQualityServer(t *testing.T, rating string) qualityServer {
	t.Helper()
	s := newTestServer(t, 10)
	q := qualityServer{testServer: s, poster: greyPoster(t), tokens: map[string]string{}}
	q.member, q.other = s.user("member", nil), s.user("other", nil)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), qualityAddon(t, q.poster, rating), false); err != nil {
		t.Fatal(err)
	}
	q.tokens["member"], q.tokens["other"] = s.signIn("member", "tv"), s.signIn("other", "phone")
	var views QueryResult
	s.get(t, "/UserViews", q.tokens["member"], &views)
	q.view = views.Items[0].Id
	ids := q.ids(t)
	q.movie, q.others = ids["Movie"], ids["Other"]
	s.listed(t, q.member, q.movie, q.others)
	movie, _ := accounts.ParseID(q.movie)
	versions, err := s.library.Versions(t.Context(), q.member, movie)
	if err != nil || len(versions) != 2 {
		t.Fatalf("Movie's versions: %+v %v", versions, err)
	}
	q.uhd, q.hd = versions[0], versions[1]
	return q
}

// ids lists the movies by name.
func (q qualityServer) ids(t *testing.T) map[string]string {
	t.Helper()
	var page QueryResult
	if status := q.get(t, "/Items?ParentId="+q.view, q.tokens["member"], &page); status != http.StatusOK {
		t.Fatalf("the library: %d", status)
	}
	ids := map[string]string{}
	for _, item := range page.Items {
		ids[item.Name] = item.Id
	}
	return ids
}

// tags lists the Primary image tags of the movies a user is shown, by name.
func (q qualityServer) tags(t *testing.T, user string) map[string]string {
	t.Helper()
	var page QueryResult
	if status := q.get(t, "/Items?ParentId="+q.view, q.tokens[user], &page); status != http.StatusOK {
		t.Fatalf("the library for %s: %d", user, status)
	}
	tags := map[string]string{}
	for _, item := range page.Items {
		tags[item.Name] = item.ImageTags["Primary"]
	}
	return tags
}

// analyses stores what ffprobe would have found: Movie's 2160p version
// is 4K Dolby Vision over HDR10 with Dolby Atmos, at 60 Mbit/s; its 1080p
// version SDR with 5.1 sound, at 20 Mbit/s.
func (q qualityServer) analyses(t *testing.T) {
	t.Helper()
	q.storeAnalysis(t, q.uhd, media.Analysis{Format: "matroska,webm", Bitrate: 60_000_000, Remote: true, Streams: []media.Stream{
		{Index: 0, Type: "video", Codec: "hevc", Width: 3840, Height: 2160, ColorTransfer: "smpte2084",
			DolbyVision: &media.DolbyVision{Profile: 8, Compatibility: 1, RPU: true, BL: true}},
		{Index: 1, Type: "audio", Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8},
	}})
	q.storeAnalysis(t, q.hd, media.Analysis{Format: "mov,mp4,m4a,3gp,3g2,mj2", Bitrate: 20_000_000, Remote: true, Streams: []media.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1920, Height: 1080, ColorTransfer: "bt709"},
		{Index: 1, Type: "audio", Codec: "eac3", Channels: 6},
	}})
}

// While chosen, the quality badges tell what the analyses of the versions
// a user may play verify, never what their names say: each user gets
// their own, within their quality group and maximum quality, without
// sound badges once their sound is converted, and a title with nothing
// verified keeps its poster as it is.
func TestQualityBadgesFollowWhatEachUserMayPlay(t *testing.T) {
	t.Parallel()
	q := newQualityServer(t, "")
	plain := q.tags(t, "member")
	q.setting(t, func(settings *accounts.Settings) {
		settings.PosterBadges = true
		settings.PosterQuality = []string{"4k", "1080p", "hdr", "dolbyvision", "atmos"}
	})
	// Named 2160p, HDR, DV and Atmos, analyzed never: no badge.
	if tags := q.tags(t, "member"); tags["Movie"] != plain["Movie"] || tags["Other"] != plain["Other"] {
		t.Errorf("badges before any analysis: %v, want %v", tags, plain)
	}

	q.analyses(t)
	want := func(user, movie, badges string) {
		t.Helper()
		tag := q.tags(t, user)[movie]
		if badges == "" {
			if tag != plain[movie] {
				t.Errorf("%s's %s: %q, want the poster's own tag", user, movie, tag)
			}
			return
		}
		if got := badgesIn(tag); got != badges || !strings.HasPrefix(tag, plain[movie]+"-") {
			t.Errorf("%s's %s: %q, want badges %s", user, movie, tag, badges)
		}
	}
	want("member", "Movie", "mx_x_x_0_4valp")
	want("member", "Other", "")

	// A 1080p group leaves the 4K version out: the 1080p one shows.
	q.group(t, q.member, 1080)
	want("member", "Movie", "mx_x_x_0_100lp")
	want("other", "Movie", "mx_x_x_0_4valp")
	// A group none of them fits: each plays converted, nothing shows.
	q.group(t, q.member, 720)
	want("member", "Movie", "")
	q.group(t, q.member, 0)
	// Above the maximum quality, it plays converted: nothing shows.
	q.limit(t, q.member, func(c *accounts.UserChanges) { c.MaxBitrate = new(10_000_000) })
	want("member", "Movie", "")
	q.limit(t, q.member, func(c *accounts.UserChanges) { c.MaxBitrate = new(0) })
	// A version a rule hides is not offered: it counts for nothing.
	q.setting(t, func(settings *accounts.Settings) { settings.HiddenVersionWords = []string{"2160p"} })
	want("member", "Movie", "mx_x_x_0_100lp")
	q.setting(t, func(settings *accounts.Settings) { settings.HiddenVersionWords = nil })
	// Converted sound has no Atmos.
	q.limit(t, q.member, func(c *accounts.UserChanges) { c.ConvertSound = new(true) })
	want("member", "Movie", "mx_x_x_0_4v0lp")

	// The place, the style and the size are the settings'.
	q.setting(t, func(settings *accounts.Settings) {
		settings.PosterQuality = []string{"hdr", "dtsx"}
		settings.PosterQualityPlace, settings.PosterQualityStyle, settings.PosterBadgeSize = "bottom-center", "band", "small"
	})
	want("other", "Movie", "sx_x_x_0_0h0cb")
	q.setting(t, func(settings *accounts.Settings) { settings.PosterQuality = []string{} })
	want("other", "Movie", "")
}

// A poster with quality badges is drawn once, at each width asked for,
// whoever asks with the same badges, and drawn again only once what they
// show changes, as when a version's analysis comes: the listings then
// give it another tag.
func TestQualityBadgesAreDrawnOnceAndAgainWhenAnalysesChange(t *testing.T) {
	t.Parallel()
	q := newQualityServer(t, "")
	q.setting(t, func(settings *accounts.Settings) {
		settings.PosterBadges = true
		settings.PosterQuality = []string{"4k", "1080p", "dolbyvision", "atmos"}
	})
	q.storeAnalysis(t, q.hd, media.Analysis{Format: "mov,mp4,m4a,3gp,3g2,mj2", Remote: true, Streams: []media.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1920, Height: 1080},
	}})
	fetch := func(tag string) image.Image {
		t.Helper()
		status, header, body := q.send(http.MethodGet, "/Items/"+q.movie+"/Images/Primary?tag="+tag+"&maxWidth=300", "", "", "")
		if status != http.StatusOK || header.Get("Cache-Control") != immutableImage {
			t.Fatalf("the poster of %s: %d %v", tag, status, header)
		}
		drawn, err := jpeg.Decode(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return drawn
	}
	decoded := func() int64 { return q.handler.images.decoded.Load() }

	hd := q.tags(t, "member")["Movie"]
	if badgesIn(hd) != "mx_x_x_0_100lp" || q.tags(t, "other")["Movie"] != hd {
		t.Fatalf("1080p tags: %q, the other's %q", hd, q.tags(t, "other")["Movie"])
	}
	before := decoded()
	drawn := fetch(hd)
	if got := decoded() - before; got != 1 {
		t.Errorf("%d pictures decoded to draw the badges, want 1", got)
	}
	// The pill's glass darkens the grey poster in the bottom left corner.
	if !dark(drawn.At(14, 454)) {
		t.Errorf("no quality badge in the bottom left corner: %v", drawn.At(14, 454))
	}
	before = decoded()
	fetch(hd)
	fetch(hd)
	if got := decoded() - before; got != 0 {
		t.Errorf("%d pictures decoded for posters drawn before, want none", got)
	}

	// The 4K version is analyzed: its badges replace the 1080p one's.
	q.storeAnalysis(t, q.uhd, media.Analysis{Format: "matroska,webm", Remote: true, Streams: []media.Stream{
		{Index: 0, Type: "video", Codec: "hevc", Width: 3840, Height: 2160, ColorTransfer: "smpte2084",
			DolbyVision: &media.DolbyVision{Profile: 8, Compatibility: 1, RPU: true, BL: true}},
		{Index: 1, Type: "audio", Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8},
	}})
	uhd := q.tags(t, "other")["Movie"]
	if badgesIn(uhd) != "mx_x_x_0_4valp" {
		t.Fatalf("4K tag: %q", uhd)
	}
	before = decoded()
	fetch(uhd)
	if got := decoded() - before; got != 1 {
		t.Errorf("%d pictures decoded once the badges changed, want 1", got)
	}
	// What an earlier listing gave still draws what it says.
	before = decoded()
	fetch(hd)
	if got := decoded() - before; got != 0 {
		t.Errorf("%d pictures decoded for the earlier tag, want none", got)
	}

	// A DLNA device gets its user's poster with the badges.
	movie, _ := accounts.ParseID(q.movie)
	recorder := httptest.NewRecorder()
	q.handler.Art(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dlna/art/"+q.movie+".jpg", nil), q.member, movie, 320)
	art, err := jpeg.Decode(recorder.Body)
	if recorder.Code != http.StatusOK || err != nil {
		t.Fatalf("DLNA art: %d %v", recorder.Code, err)
	}
	if !dark(art.At(14, 454)) {
		t.Errorf("no quality badge on the DLNA art: %v", art.At(14, 454))
	}
	q.setting(t, func(settings *accounts.Settings) { settings.PosterBadges = false })
	recorder = httptest.NewRecorder()
	q.handler.Art(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dlna/art/"+q.movie+".jpg", nil), q.member, movie, 320)
	if art, err := jpeg.Decode(recorder.Body); err != nil || dark(art.At(14, 454)) {
		t.Errorf("DLNA art with the badges off: %v", err)
	}
}

// The admin app previews the quality badges chosen, before they are
// saved and while the badges are off, on the titles of the
// administrator's libraries: those with quality badges first, then those
// with other badges, whatever their order in the libraries.
func TestPosterPreviewsShowQualityBadgesFirst(t *testing.T) {
	t.Parallel()
	q := newQualityServer(t, "7.5")
	others, _ := accounts.ParseID(q.others)
	versions, err := q.library.Versions(t.Context(), q.member, others)
	if err != nil || len(versions) != 1 {
		t.Fatalf("Other's versions: %+v %v", versions, err)
	}
	q.storeAnalysis(t, versions[0], media.Analysis{Format: "matroska,webm", Remote: true, Streams: []media.Stream{
		{Index: 0, Type: "video", Codec: "hevc", Width: 3840, Height: 2160, ColorTransfer: "smpte2084"},
		{Index: 1, Type: "audio", Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8},
	}})
	look := PosterLook{Size: "medium", Quality: []string{"4k", "atmos"}, QualityPlace: "bottom-right", QualityStyle: "pills"}
	previews, err := q.handler.PosterPreviews(t.Context(), q.member, look, 12)
	if err != nil {
		t.Fatal(err)
	}
	// Movie, listed first, shows its rating alone.
	if len(previews) != 2 || previews[0].Name != "Other" || !strings.HasPrefix(previews[0].BadgedTag, previews[0].Tag+"-mx_x_x_0_40arp-") ||
		previews[1].Name != "Movie" || previews[1].BadgedTag == previews[1].Tag || strings.Contains(previews[1].BadgedTag, "_40arp") {
		t.Fatalf("previews: %+v", previews)
	}
	status, header, _ := q.send(http.MethodGet, "/Items/"+q.others+"/Images/Primary?tag="+previews[0].BadgedTag, "", "", "")
	if status != http.StatusOK || header.Get("Cache-Control") != "no-store" {
		t.Errorf("the preview: %d %v", status, header)
	}
}

// Each poster shows the badges of one version, its best, never what two
// versions show together: a 4K version without Atmos beats a 1080p one
// with it, and its poster shows no Atmos.
func TestQualityBadgesNeverMixTwoVersions(t *testing.T) {
	t.Parallel()
	q := newQualityServer(t, "")
	q.setting(t, func(settings *accounts.Settings) {
		settings.PosterBadges = true
		settings.PosterQuality = []string{"4k", "1080p", "atmos"}
	})
	q.storeAnalysis(t, q.uhd, media.Analysis{Format: "matroska,webm", Remote: true, Streams: []media.Stream{
		{Index: 0, Type: "video", Codec: "hevc", Width: 3840, Height: 2160},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 2},
	}})
	q.storeAnalysis(t, q.hd, media.Analysis{Format: "matroska,webm", Remote: true, Streams: []media.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1920, Height: 1080},
		{Index: 1, Type: "audio", Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8},
	}})
	if got := badgesIn(q.tags(t, "member")["Movie"]); got != "mx_x_x_0_400lp" {
		t.Errorf("Movie's badges: %q, want 4K alone", got)
	}
}

// postersProvider is an Xtream account (user / secret) of count movies
// with posters.
func postersProvider(t *testing.T, count int) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/player_api.php" || query.Get("username") != "user" || query.Get("password") != "secret" {
			http.NotFound(w, r)
			return
		}
		var answer any = []any{}
		switch query.Get("action") {
		case "":
			answer = map[string]any{"user_info": map[string]any{"auth": 1, "allowed_output_formats": []string{"ts"}}}
		case "get_vod_categories":
			answer = []any{map[string]any{"category_id": "1", "category_name": "Action"}}
		case "get_vod_streams":
			movies := make([]any, count)
			for i := range movies {
				movies[i] = map[string]any{"name": fmt.Sprintf("Movie %02d", i), "stream_id": 100 + i, "category_id": "1",
					"container_extension": "mkv", "stream_icon": fmt.Sprintf("https://posters.example/m%d.jpg", i)}
			}
			answer = movies
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// A timer can save the owners of the versions seen on an earlier page
// during this request. Count everything except that deferred write, using
// one snapshot so a save racing the count cannot change the result.
func (c *statementCounter) badgePageStatements() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for sql, times := range c.sent {
		if !strings.HasPrefix(sql, "INSERT INTO version_owners ") {
			n += times
		}
	}
	return n
}

// A listing with quality badges reads its page's versions and their
// analyses at once: a page of a local folder's movies, two files each,
// or of an IPTV source's, sends as many statements for 12 movies as for
// 4 (see library.Service.ListingAhead).
func TestQualityBadgesReadAPageAtOnce(t *testing.T) {
	t.Parallel()
	const movies = 12
	var folders *localfiles.Service
	s := newProbingServer(t, 10, "ffprobe-not-installed", func(o *Options, pool *pgxpool.Pool) {
		folders = localfiles.New(pool, addons.New(pool, stremio.NewClient("test")), o.Library, slog.New(slog.DiscardHandler),
			o.Accounts.Settings, nil)
		t.Cleanup(folders.Close)
		o.Library.UseLocal(folders)
		folders.UseFiles(o.Playback.LocalFiles(folders.Open), o.Playback.LocalInputs(folders))
	})
	member := s.user("member", nil)
	token := s.signIn("member", "tv")
	dir, poster := t.TempDir(), greyPoster(t)
	for i := range movies {
		unit := filepath.Join(dir, fmt.Sprintf("Movie %02d (2020) {imdb-tt90000%02d}", i, i))
		if err := os.MkdirAll(unit, 0o755); err != nil {
			t.Fatal(err)
		}
		files := map[string][]byte{"poster.jpg": poster}
		for _, height := range []string{"2160p", "1080p"} {
			files[fmt.Sprintf("Movie %02d (2020) - %s.mkv", i, height)] = []byte(height)
		}
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(unit, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	folder, err := folders.Add(t.Context(), localfiles.NewFolder{Name: "Shelf", Path: dir, Kind: localfiles.KindMovies})
	if err != nil {
		t.Fatal(err)
	}
	if err := folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	on, off := true, false
	if _, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Box", Account: iptv.Account{Kind: addons.KindXtream,
		Server: postersProvider(t, movies), Username: "user", Password: "secret"}, Options: &iptv.OptionsPatch{Movies: &on, LiveTv: &off}},
		false); err != nil {
		t.Fatal(err)
	}
	pages := map[string]string{"local": s.viewIDs(t, token)["Shelf"], "IPTV": s.viewsByType(t, token)["movies"]}
	page := func(s testServer, library string, limit int) []BaseItemDto {
		t.Helper()
		var page QueryResult
		path := fmt.Sprintf("/Items?ParentId=%s&IncludeItemTypes=Movie&Recursive=true&Limit=%d", pages[library], limit)
		if status := s.get(t, path, token, &page); status != http.StatusOK || len(page.Items) != limit {
			t.Fatalf("%s movies: %d, %d", library, status, len(page.Items))
		}
		return page.Items
	}
	// Every version is 4K.
	for library := range pages {
		for _, item := range page(s, library, movies) {
			id, _ := accounts.ParseID(item.Id)
			versions, err := s.library.Versions(t.Context(), member, id)
			if err != nil || len(versions) == 0 {
				t.Fatalf("%s's versions: %v %v", item.Name, versions, err)
			}
			for _, version := range versions {
				s.storeAnalysis(t, version, media.Analysis{Format: "matroska,webm", Streams: []media.Stream{
					{Index: 0, Type: "video", Codec: "hevc", Width: 3840, Height: 2160}}})
			}
		}
	}
	s.setting(t, func(settings *accounts.Settings) {
		settings.PosterBadges = true
		settings.PosterQuality = []string{"4k"}
	})

	// A restart, whose library, IPTV sources and local folders count their
	// statements.
	counter := &statementCounter{}
	config := s.pool.Config()
	config.ConnConfig.Tracer = counter
	counted, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(counted.Close)
	options := s.handler.Options
	options.Library = library.New(counted, s.addons, options.Stremio, options.Logger, s.store.Settings)
	options.Library.SetFollowUps()
	options.IPTV = iptv.New(counted, s.addons, options.Stremio, options.Logger, s.store.Settings)
	options.Library.UseIPTV(options.IPTV)
	restartedFolders := localfiles.New(counted, addons.New(counted, stremio.NewClient("test")), options.Library, slog.New(slog.DiscardHandler),
		options.Accounts.Settings, nil)
	t.Cleanup(restartedFolders.Close)
	options.Library.UseLocal(restartedFolders)
	restartedFolders.UseFiles(options.Playback.LocalFiles(restartedFolders.Open), options.Playback.LocalInputs(restartedFolders))
	server := httptest.NewServer(New(options))
	t.Cleanup(server.Close)
	restarted := s
	restarted.url = server.URL
	for library := range pages {
		sent := map[int]int{}
		for _, limit := range []int{4, movies} {
			// The first listing after the restart stores what it lists; the
			// second only reads.
			var listed []BaseItemDto
			for range 2 {
				counter.reset()
				listed = page(restarted, library, limit)
			}
			sent[limit] = counter.badgePageStatements()
			for _, item := range listed {
				if got := badgesIn(item.ImageTags["Primary"]); got != "mx_x_x_0_400lp" {
					t.Errorf("%s %s: badges %q, want 4K", library, item.Name, got)
				}
			}
			t.Logf("%s, %d movies: %d statements\n%s", library, limit, sent[limit], counter.mostSent(8))
		}
		if sent[4] != sent[movies] {
			t.Errorf("%s: %d statements for 4 movies, %d for %d", library, sent[4], sent[movies], movies)
		}
	}
}

// dark reports whether a pixel is far darker than the grey poster.
func dark(c color.Color) bool {
	r, g, b, _ := color.RGBAModel.Convert(c).RGBA()
	return r>>8 < 0x50 && g>>8 < 0x50 && b>>8 < 0x50
}
