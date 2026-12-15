package jellyfin

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/dlna"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The addon for Stremio and Nuvio apps: a user gives an app an app link of
// kind accounts.AppLinkStremio, whose token the addresses below hold, as
// Stremio apps install an addon by its address and send no sign-in. The
// token opens these routes only, and every other route refuses it as any
// unknown token.
//
//	GET /stremio/{token}/manifest.json             the addon's manifest;
//	GET /stremio/{token}/catalog/{type}/{id}.json  a catalog's first page,
//	GET /stremio/{token}/catalog/{type}/{id}/{extra}.json
//	                                               and its others, a
//	                                               search (see Stremio's
//	                                               skip and search), or a
//	                                               mirrored catalog's
//	                                               genre;
//	GET /stremio/{token}/meta/{type}/{id}.json     a title's or a
//	                                               collection's
//	                                               description;
//	GET /stremio/{token}/play/{item}/{version}     a version's file, as it
//	                                               is, or converted when
//	                                               not analyzed before;
//	GET /stremio/{token}/hls/{item}/{version}/master.m3u8
//	                                               a version converted,
//	                                               over HLS, its media
//	                                               playlists and segments
//	                                               beside it;
//	GET /stremio/{token}/subtitles/{item}/{version}/{id}.srt
//	                                               a subtitle file beside
//	                                               a version;
//	GET /stremio/{token}/channels/{id}.ts          a channel's stream;
//	GET /stremio/{token}/nuvio-collections.json    the collections, as
//	                                               Nuvio apps import them;
//	GET /stremio/{token}/nuvio/...                 the same routes, for
//	                                               Nuvio apps (see
//	                                               stremioNuvioPath).
//
// The addon lists, describes and streams what the user's Jellyfin apps
// get (see library's stremiooutput.go): the movies and series of their
// libraries, those of Polyfin's own sources and of addons' catalogs, in
// the order and under the names their apps show, the videos of their home
// videos folders, as movies, their recordings and the channels of their
// IPTV sources. A library of Polyfin's own sources is read a window at a
// time from what Polyfin stores; one of an addon's catalog as its
// Jellyfin listing reads it, through the catalog pages Polyfin keeps. A
// movie's or an episode's streams are the versions the user's Jellyfin
// apps offer, those of stream addons included, listed as PlaybackInfo
// lists them. The libraries of addons' collection catalogs and search
// across the user's libraries are described in stremiocollections.go.
//
// A title Polyfin knows by its IMDb identifier is named by it, as Stremio
// apps name titles, so that its streams show beside other addons' when
// the user opens it from another catalog; others are named by Polyfin's
// identifiers, after stremioPrefix. Images are Polyfin's, at addresses
// apps load without credentials, as Jellyfin apps do.
//
// A stream reaches the app through Polyfin only, whichever source or
// addon lists it: never at an addon's address, nor by a torrent's hash. A
// file plays as it is, with byte ranges, when Stremio apps play it, else
// converted over HLS, in which the app seeks, as Jellyfin apps get it (see
// stremioHLS); a channel's stream as the IPTV apps' (see
// appChannelStream). The text subtitle files beside a file go with its
// stream. Each stream counts as one of the user's playbacks at once, under
// their limits, refused past them with 429 as a channel's for IPTV apps,
// is listed among the sessions and in the statistics, and has its title
// marked played past Marked played after (%). Its link is checked again
// every iptvRecheck while a file or a channel plays, and at each request
// over HLS: a link revoked, deleted, turned off or refused by the user's
// hours or network ends it.

const (
	// stremioApp names the app of the streams of Stremio apps in sessions
	// and statistics.
	stremioApp = "Stremio app"
	// stremioPage is the length of Stremio's catalog pages: a page of
	// fewer titles ends the catalog for the app.
	stremioPage = 100
	// stremioLogo is the manifest's logo: Polyfin's, 512 pixels square, as
	// the admin app serves it to anyone (web/public/polyfin.png), at the
	// address the app installed the addon from.
	stremioLogo = "/admin/polyfin.png"
	// stremioPrefix starts the identifiers of the titles, episodes,
	// recordings, channels and collections the addon does not name by
	// IMDb's.
	stremioPrefix = "polyfin:"
	// stremioCatalogPrefix starts the identifiers of the catalogs of the
	// user's libraries; stremioLive, stremioRecordings and stremioSearch
	// are those of their channels, of their recordings and of the search
	// across their libraries.
	stremioCatalogPrefix = "polyfin-"
	stremioLive          = "polyfin-live"
	stremioRecordings    = "polyfin-recordings"
	stremioSearch        = "polyfin-search"
	// stremioWalk bounds the pages a catalog's window reads to find where
	// a page starts that it read none of before (see stremioStart).
	stremioWalk = 50
)

var (
	stremioPlayer = playerApp{name: stremioApp, prefix: accounts.AppLinkStremio, marks: true, limited: http.StatusTooManyRequests}
	stremioOutput = appOutput{kind: accounts.AppLinkStremio, app: stremioApp}
	// stremioVersion is the shape of the version Stremio apps read in a
	// manifest.
	stremioVersion = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	// stremioEpisode is an episode's identifier as Stremio apps name it:
	// its series', its season and its number.
	stremioEpisode = regexp.MustCompile(`^(tt\d+):(\d+):(\d+)$`)
)

// The texts of the manifest, in the user's language: the name of the
// catalog of their channels and its description, given the user's name
// and the server's.
var (
	stremioLiveName    = i18n.Text{"Live TV", "TV en direct", "Live-TV", "Televisión en vivo", "Diretta TV", "TV ao Vivo"}
	stremioDescription = i18n.Text{
		"The movies, series, recordings and Live TV channels %s has on %s, played from Polyfin.",
		"Les films, séries, enregistrements et chaînes de TV en direct de %s sur %s, lus depuis Polyfin.",
		"Die Filme, Serien, Aufnahmen und Live-TV-Sender von %s auf %s, abgespielt über Polyfin.",
		"Las películas, series, grabaciones y canales de televisión en vivo de %s en %s, reproducidos desde Polyfin.",
		"I film, le serie TV, le registrazioni e i canali in diretta di %s su %s, riprodotti da Polyfin.",
		"Os filmes, séries, gravações e canais de TV ao vivo de %s em %s, reproduzidos pelo Polyfin.",
	}
	// stremioDescriptionElided is stremioDescription for a user whose name
	// starts with a vowel sound, where French and Italian write d’ rather
	// than de and di.
	stremioDescriptionElided = i18n.Text{
		"The movies, series, recordings and Live TV channels %s has on %s, played from Polyfin.",
		"Les films, séries, enregistrements et chaînes de TV en direct d’%s sur %s, lus depuis Polyfin.",
		"Die Filme, Serien, Aufnahmen und Live-TV-Sender von %s auf %s, abgespielt über Polyfin.",
		"Las películas, series, grabaciones y canales de televisión en vivo de %s en %s, reproducidos desde Polyfin.",
		"I film, le serie TV, le registrazioni e i canali in diretta d’%s su %s, riprodotti da Polyfin.",
		"Os filmes, séries, gravações e canais de TV ao vivo de %s em %s, reproduzidos pelo Polyfin.",
	}
)

// stremioDescribe is the description of the addon of user on server, in
// language. French writes d’ rather than de before a name that starts
// with a vowel, whatever its accent, with an h, taken as mute (d’Hélène),
// or with a y a consonant follows (d’Yves, but de Yann); Italian writes
// d’ rather than di before an i a consonant follows (d’Ilaria, but di
// Anna), where it usually elides.
func stremioDescribe(language, user, server string) string {
	name := []rune(foldName(user))
	letter := func(i int) rune {
		if i < len(name) {
			return name[i]
		}
		return 0
	}
	vowel := func(r rune) bool { return r != 0 && strings.ContainsRune("aeiouæøœ", r) }
	consonant := func(r rune) bool { return r >= 'a' && r <= 'z' && !vowel(r) && r != 'y' }
	elided := false
	switch language {
	case "fr":
		elided = vowel(letter(0)) || letter(0) == 'h' || letter(0) == 'y' && consonant(letter(1))
	case "it":
		elided = letter(0) == 'i' && consonant(letter(1))
	}
	text := stremioDescription
	if elided {
		text = stremioDescriptionElided
	}
	return fmt.Sprintf(text.In(language), user, server)
}

// StremioAddon serves the routes of the links for Stremio apps, under
// /stremio/. Every answer allows any origin, as Stremio's web app loads
// addons from its own. An address no route serves answers 404, logged
// nowhere: its path holds a token.
func (h *Handler) StremioAddon() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stremio/{token}/manifest.json", h.stremioManifest)
	mux.HandleFunc("GET /stremio/{token}/catalog/{type}/{id}", h.stremioCatalog)
	mux.HandleFunc("GET /stremio/{token}/catalog/{type}/{id}/{extra}", h.stremioCatalog)
	mux.HandleFunc("GET /stremio/{token}/meta/{type}/{id}", h.stremioMeta)
	mux.HandleFunc("GET /stremio/{token}/stream/{type}/{id}", h.stremioStreams)
	mux.HandleFunc("GET /stremio/{token}/play/{item}/{version}", h.stremioPlay)
	mux.HandleFunc("GET /stremio/{token}/hls/{item}/{version}/{file}", h.stremioHLS)
	mux.HandleFunc("GET /stremio/{token}/hls/{item}/{version}/hls1/{playlistId}/{file}", h.stremioHLS)
	mux.HandleFunc("GET /stremio/{token}/subtitles/{item}/{version}/{file}", h.stremioSubtitle)
	mux.HandleFunc("GET /stremio/{token}/nuvio-collections.json", h.stremioNuvioCollections)
	mux.HandleFunc("GET /stremio/{token}/channels/{file}", func(w http.ResponseWriter, r *http.Request) {
		h.appChannelStream(w, r, stremioOutputOf(r))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Access-Control-Allow-Origin", "*")
		header.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		header.Set("Access-Control-Allow-Headers", "*")
		header.Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
		header.Set("X-Robots-Tag", "noindex, nofollow")
		header.Set("Referrer-Policy", "no-referrer")
		if r.Method == http.MethodOptions {
			header.Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// A request builds the user's view of the library once.
		ctx := library.PerRequest(r.Context())
		if r, nuvio := stremioNuvioRequest(r); nuvio {
			mux.ServeHTTP(w, r.WithContext(context.WithValue(ctx, stremioNuvioKey{}, true)))
			return
		}
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

// The addon at a second address for Nuvio apps, /stremio/{token}/nuvio/,
// whose routes are those above: the same addon, by the same manifest
// identifier, without the collection catalogs Nuvio apps show but cannot
// open (see stremioMirrorCatalogs), and whose plays are Nuvio's in
// sessions and statistics. No trait of their requests tells Nuvio apps
// from Stremio apps whatever the app: Nuvio's desktop app sends its HTTP
// library's own User-Agent, its iOS app the system's, and its apps for
// smart TVs are web apps, as Stremio's web and desktop apps are; Stremio's
// Android apps send none. Nuvio's Android and Android TV apps name
// themselves, Nuvio/ and their version: their requests at the first
// address are Nuvio's too.
const stremioNuvioPath = "nuvio"

// nuvioApp names Nuvio apps in sessions and statistics.
const nuvioApp = "Nuvio"

// stremioNuvioKey marks the context of a request of a Nuvio app.
type stremioNuvioKey struct{}

// stremioNuvioRequest reports whether r comes from a Nuvio app (see
// stremioNuvioPath), and returns it at the address of the addon's own
// routes, without the Nuvio address's segment.
func stremioNuvioRequest(r *http.Request) (*http.Request, bool) {
	token, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/stremio/"), "/")
	under, ok := strings.CutPrefix(rest, stremioNuvioPath+"/")
	if !ok {
		return r, strings.HasPrefix(r.UserAgent(), "Nuvio/")
	}
	at := *r.URL
	at.Path = "/stremio/" + token + "/" + under
	if at.RawPath != "" {
		escapedToken, escapedRest, _ := strings.Cut(strings.TrimPrefix(at.RawPath, "/stremio/"), "/")
		at.RawPath = "/stremio/" + escapedToken + "/" + strings.TrimPrefix(escapedRest, stremioNuvioPath+"/")
	}
	moved := r.Clone(r.Context())
	moved.URL = &at
	return moved, true
}

// stremioFromNuvio reports whether the request of ctx comes from a Nuvio
// app (see stremioNuvioRequest).
func stremioFromNuvio(ctx context.Context) bool {
	nuvio, _ := ctx.Value(stremioNuvioKey{}).(bool)
	return nuvio
}

// stremioRoot is the address of the addon of r's link, as the app asked
// for it: the Nuvio address for a Nuvio app's request, so that its plays
// are Nuvio's.
func stremioRoot(r *http.Request) string {
	root := baseURL(r) + "/stremio/" + r.PathValue("token")
	if stremioFromNuvio(r.Context()) {
		root += "/" + stremioNuvioPath
	}
	return root
}

// stremioPlayerOf is the app of r's plays: Nuvio for a Nuvio app's request.
func stremioPlayerOf(r *http.Request) playerApp {
	player := stremioPlayer
	if stremioFromNuvio(r.Context()) {
		player.name = nuvioApp
	}
	return player
}

// stremioOutputOf is the app of r's channels: Nuvio for a Nuvio app's
// request.
func stremioOutputOf(r *http.Request) appOutput {
	output := stremioOutput
	if stremioFromNuvio(r.Context()) {
		output.app = nuvioApp
	}
	return output
}

// openStremioLink reads the link of the request's token, as openIPTVLink
// does for the links of Stremio apps.
func (h *Handler) openStremioLink(w http.ResponseWriter, r *http.Request) (accounts.AppLink, accounts.User, bool) {
	return h.openIPTVLink(w, r, accounts.AppLinkStremio)
}

// writeStremio answers body as JSON, which Stremio apps read again on
// every request: a revoked link lists nothing kept.
func writeStremio(w http.ResponseWriter, body any) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, body)
}

// stremioType is the Stremio type of the titles of kind: a home video is a
// movie, and a collection is of Stremio's collection type, which Stremio
// apps show on their board and describe, and play nothing of.
func stremioType(kind library.Kind) string {
	switch kind {
	case library.KindSeries:
		return "series"
	case library.KindCollection:
		return "collection"
	}
	return "movie"
}

// stremioManifest answers the addon's manifest: the home catalogs of the
// metadata addons behind the user's collection libraries, mirrored (see
// stremiocollections.go), then a catalog of each of the user's other
// libraries the addon lists (see stremioCatalogs), paged, and searched
// where their listings search, then the search across their libraries,
// then their recordings and their channels when they have Live TV, those
// two named and the addon described in the user's language (see
// library.Service.Language), then the other mirrored catalogs, which apps
// show in Discover only. The addon describes and streams titles named by
// IMDb's identifiers and by its own, and describes collections.
func (h *Handler) stremioManifest(w http.ResponseWriter, r *http.Request) {
	link, user, ok := h.openStremioLink(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	catalogs, err := h.stremioCatalogs(ctx, user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	mirrors, err := h.Library.AppMirrors(ctx, user, stremioCollectionLibraries(catalogs))
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	language, err := h.Library.Language(ctx, user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	searched := []stremio.Extra{{Name: "search"}, {Name: "skip"}}
	paged := []stremio.Extra{{Name: "skip"}}
	// Nuvio apps get no collection catalog, nor collections to describe.
	nuvio := stremioFromNuvio(ctx)
	home, others, mirrored := stremioMirrorCatalogs(mirrors, nuvio)
	list := slices.Grow(home, len(catalogs)+4+len(others))
	described := []string{"movie", "series"}
	if slices.Contains(mirrored, "collection") {
		described = append(described, "collection")
	}
	for _, c := range catalogs {
		if c.Kind == library.KindCollection {
			continue
		}
		extra := paged
		if c.Searched {
			extra = searched
		}
		list = append(list, stremio.Catalog{Type: stremioType(c.Kind), ID: stremioCatalogPrefix + c.ID.String(), Name: c.Name, Extra: extra})
	}
	name := h.Accounts.Settings().ServerName
	if name == "" {
		name = "Polyfin"
	}
	if len(catalogs) > 0 {
		list = append(list, stremioSearchCatalogs(name)...)
	}
	types := []string{"movie", "series"}
	if user.LiveTv {
		if h.recordable() {
			list = append(list, stremio.Catalog{Type: "movie", ID: stremioRecordings, Name: recordingsName.In(language), Extra: searched})
		}
		if has, err := h.Library.HasAppChannels(ctx, user); err == nil && has {
			list = append(list, stremio.Catalog{Type: "tv", ID: stremioLive, Name: stremioLiveName.In(language), Extra: searched})
			types = append(types, "tv")
			described = append(described, "tv")
		}
	}
	list = append(list, others...)
	declared := slices.Clone(described)
	for _, t := range mirrored {
		if !slices.Contains(declared, t) {
			declared = append(declared, t)
		}
	}
	version := h.PolyfinVersion
	if !stremioVersion.MatchString(version) {
		version = "0.0.0"
	}
	prefixes := []string{"tt", stremioPrefix}
	writeStremio(w, stremio.Manifest{
		ID:          h.stremioManifestID(link),
		Version:     version,
		Name:        name,
		Description: stremioDescribe(language, user.Name, name),
		Logo:        baseURL(r) + stremioLogo,
		Types:       declared,
		Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta", Types: described, IDPrefixes: prefixes},
			{Name: "stream", Types: types, IDPrefixes: prefixes}},
		Catalogs:   list,
		IDPrefixes: prefixes,
	})
}

// stremioManifestID is the identifier of the addon of link, which Nuvio
// apps name it by in the collections they import.
func (h *Handler) stremioManifestID(link accounts.AppLink) string {
	return "org.polyfin." + h.ServerID + "." + link.ID.String()
}

// stremioCatalogs lists the user's libraries the addon lists (see
// library.Service.AppCatalogs) as their Jellyfin apps list their views
// (see arrangeViews): in the order the user gave them, without those
// they hide from their media.
func (h *Handler) stremioCatalogs(ctx context.Context, user accounts.User) ([]library.AppCatalog, error) {
	catalogs, err := h.Library.AppCatalogs(ctx, user)
	if err != nil {
		return nil, err
	}
	configuration, err := h.userConfiguration(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	return arrangeViews(catalogs, func(c library.AppCatalog) string { return c.ID.String() }, configuration, false), nil
}

// stremioExtra reads a catalog request's extra properties, from the path
// segment as the app escaped it: a search term or a collection's name may
// hold & or =.
func stremioExtra(r *http.Request) (search, genre string, skip int) {
	if r.PathValue("extra") == "" {
		return "", "", 0
	}
	segments := strings.Split(r.URL.EscapedPath(), "/")
	raw := strings.TrimSuffix(segments[len(segments)-1], ".json")
	values, _ := url.ParseQuery(raw)
	skip, _ = strconv.Atoi(values.Get("skip"))
	return strings.TrimSpace(values.Get("search")), values.Get("genre"), max(skip, 0)
}

// stremioCatalog answers a page of one of the manifest's catalogs: the
// titles of a library, those of a mirrored catalog or its collections
// (see stremioMirrorPage), the recordings or the channels, those a search
// names when it asks, or what the search across the user's libraries
// finds. A catalog of another type than the one asked lists nothing, and
// so do the catalogs of collections of a manifest from before the mirror.
func (h *Handler) stremioCatalog(w http.ResponseWriter, r *http.Request) {
	_, user, ok := h.openStremioLink(w, r)
	if !ok {
		return
	}
	id, found := strings.CutSuffix(r.PathValue("id"), ".json")
	if r.PathValue("extra") != "" {
		id, found = r.PathValue("id"), strings.HasSuffix(r.PathValue("extra"), ".json")
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	search, genre, skip := stremioExtra(r)
	ctx, base, kind := r.Context(), baseURL(r), r.PathValue("type")
	titles := kind == "movie" || kind == "series"
	var metas []stremio.Meta
	var err error
	switch {
	case id == stremioLive && kind == "tv":
		metas, err = h.stremioChannels(ctx, user, base, search, skip)
	case id == stremioRecordings && kind == "movie":
		metas, err = h.stremioRecordingList(ctx, user, base, search, skip)
	case id == stremioSearch && titles:
		metas, err = h.stremioSearchPage(ctx, user, base, kind, search, skip)
	case strings.HasPrefix(id, stremioMirrorPrefix):
		metas, err = h.stremioMirrorPage(ctx, user, base, kind, id, genre, search, skip)
	case kind == "collection" || genre != "":
		// A manifest from before the mirror declared a library of
		// collections as a row of collections and catalogs by collection.
	default:
		raw, ok := strings.CutPrefix(id, stremioCatalogPrefix)
		catalog, parseErr := accounts.ParseID(raw)
		if !ok || parseErr != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		metas, err = h.stremioTitles(ctx, user, base, catalog, search, skip)
		metas = slices.DeleteFunc(metas, func(meta stremio.Meta) bool { return meta.Type != kind })
	}
	if errors.Is(err, library.ErrNotFound) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if metas == nil {
		metas = []stremio.Meta{}
	}
	writeStremio(w, struct {
		Metas []stremio.Meta `json:"metas"`
	}{metas})
}

// stremioTitles is a page of the titles of catalog, from skip.
func (h *Handler) stremioTitles(ctx context.Context, user accounts.User, base string, catalog accounts.ID, search string, skip int) ([]stremio.Meta, error) {
	place := stremioPlace{user: user.ID, catalog: catalog, search: search, skip: skip}
	start, end, err := h.stremioStart(ctx, user, place)
	if err != nil || end {
		return nil, err
	}
	window, err := h.Library.AppTitles(ctx, user, catalog, search, start, stremioPage)
	if err != nil {
		return nil, err
	}
	h.stremioPositions.put(stremioPlace{user: user.ID, catalog: catalog, search: search, skip: skip + stremioPage},
		stremioPosition{next: window.Next, end: window.End}, h.now())
	metas := make([]stremio.Meta, 0, len(window.Items))
	for _, item := range window.Items {
		metas = append(metas, stremioPreview(base, item))
	}
	return metas, nil
}

// stremioStart returns where in its catalog the page of place starts, and
// whether the catalog ended before it. A catalog that pages exactly (see
// library.Service.AppPagedExactly), an addon's or one no title of which
// the user's listings leave out, starts each page where the app asks; one
// whose titles parental control, blocked genres or hidden titles leave
// out starts it where the page before ended, which the read of that page
// remembered; else, as after a restart, the pages before it are read
// again, stremioWalk at most.
func (h *Handler) stremioStart(ctx context.Context, user accounts.User, place stremioPlace) (int, bool, error) {
	if place.skip == 0 {
		return 0, false, nil
	}
	if at, ok := h.stremioPositions.get(place, h.now()); ok {
		return at.next, at.end, nil
	}
	if exact, err := h.Library.AppPagedExactly(ctx, user, place.catalog); err != nil || exact {
		return place.skip, false, err
	}
	window, err := h.Library.AppTitles(ctx, user, place.catalog, place.search, 0, stremioPage)
	if err != nil {
		return 0, false, err
	}
	for page := stremioPage; ; page += stremioPage {
		h.stremioPositions.put(stremioPlace{user: place.user, catalog: place.catalog, search: place.search, skip: page},
			stremioPosition{next: window.Next, end: window.End}, h.now())
		if window.End || page >= place.skip {
			return window.Next, window.End, nil
		}
		if page/stremioPage >= stremioWalk {
			return 0, true, nil
		}
		if window, err = h.Library.AppTitles(ctx, user, place.catalog, place.search, window.Next, stremioPage); err != nil {
			return 0, false, err
		}
	}
}

// stremioPlace is a page of a catalog's listing for a user: its titles
// the search names, from skip.
type stremioPlace struct {
	user, catalog accounts.ID
	search        string
	skip          int
}

// stremioPosition is where a page starts in its catalog, or that the
// catalog ended before it, as the read of the page before found.
type stremioPosition struct {
	next  int
	end   bool
	saved time.Time
}

// stremioPositions remembers where the pages of catalogs start for each
// user, for stremioKept: the next page a listing asks starts where its
// last ended, whatever its titles left out.
type stremioPositions struct {
	mu sync.Mutex
	at map[stremioPlace]stremioPosition
}

// stremioKept is how long a page's start is remembered: a listing scrolled
// later reads its pages again, as the titles left out may have changed.
const stremioKept = 30 * time.Minute

// maxStremioPositions bounds the starts remembered: past it, they are all
// forgotten.
const maxStremioPositions = 20_000

func newStremioPositions() *stremioPositions {
	return &stremioPositions{at: map[stremioPlace]stremioPosition{}}
}

func (p *stremioPositions) get(place stremioPlace, now time.Time) (stremioPosition, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	at, ok := p.at[place]
	return at, ok && now.Sub(at.saved) < stremioKept
}

func (p *stremioPositions) put(place stremioPlace, at stremioPosition, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.at) >= maxStremioPositions {
		clear(p.at)
	}
	at.saved = now
	p.at[place] = at
}

// stremioPage cuts a page of stremioPage of list from skip.
func stremioWindow[T any](list []T, skip int) []T {
	if skip >= len(list) {
		return nil
	}
	return list[skip:min(len(list), skip+stremioPage)]
}

// holds reports whether name holds search, in any letter case.
func holds(name, search string) bool {
	return search == "" || strings.Contains(strings.ToLower(name), strings.ToLower(search))
}

// stremioChannels is a page of the user's channels of their IPTV sources
// (see library.Service.AppChannels), from skip.
func (h *Handler) stremioChannels(ctx context.Context, user accounts.User, base, search string, skip int) ([]stremio.Meta, error) {
	if !user.LiveTv {
		return nil, nil
	}
	channels, err := h.Library.AppChannels(ctx, user)
	if err != nil {
		return nil, err
	}
	channels = slices.DeleteFunc(channels, func(channel library.Item) bool { return !holds(channel.Name, search) })
	page := stremioWindow(channels, skip)
	metas := make([]stremio.Meta, 0, len(page))
	for _, channel := range page {
		metas = append(metas, stremioChannelMeta(base, channel))
	}
	return metas, nil
}

// stremioRecordingList is a page of the recordings the user sees, the
// finished ones only, the latest first, from skip.
func (h *Handler) stremioRecordingList(ctx context.Context, user accounts.User, base, search string, skip int) ([]stremio.Meta, error) {
	list, channels, err := h.listedRecordings(ctx, user)
	if err != nil {
		return nil, err
	}
	var items []library.Item
	for _, rec := range list {
		if !rec.InProgress() && holds(rec.Name, search) {
			items = append(items, recordingItem(rec, channels[rec.Channel]))
		}
	}
	page := stremioWindow(items, skip)
	metas := make([]stremio.Meta, 0, len(page))
	for _, item := range page {
		metas = append(metas, stremioPreview(base, item))
	}
	return metas, nil
}

// stremioImage is Polyfin's address of an item's image of imageType,
// which apps load without credentials, as Jellyfin apps do; "" when it
// has none. A movie's or series' poster TMDB may give stands for its
// Primary image while it has none (see library.Item.TMDBPoster).
func stremioImage(base string, item library.Item, imageType string) string {
	image := item.Images.URL(imageType)
	if image == "" && imageType == "Primary" {
		image = item.TMDBPoster
	}
	tag := library.ImageTag(image)
	if tag == "" {
		return ""
	}
	return base + "/Items/" + item.ID.String() + "/Images/" + imageType + "?tag=" + tag
}

// stremioIMDb is the IMDb identifier Stremio apps know a movie or series
// by, when Polyfin knows it: the one it is listed under, else the one its
// description gives; "" otherwise.
func stremioIMDb(item library.Item) string {
	if strings.HasPrefix(item.StremioID, "tt") && imdbShaped(item.StremioID) {
		return item.StremioID
	}
	if imdb := item.ProviderIDs["Imdb"]; imdbShaped(imdb) {
		return imdb
	}
	return ""
}

// imdbShaped reports whether id has the shape of an IMDb title's
// identifier.
func imdbShaped(id string) bool {
	digits, ok := strings.CutPrefix(id, "tt")
	return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
}

// stremioID is the identifier the addon names a title, a recording or a
// channel by: a movie's or series' IMDb identifier when Polyfin knows it,
// else Polyfin's own.
func stremioID(item library.Item) string {
	if item.Kind == library.KindMovie || item.Kind == library.KindSeries {
		if imdb := stremioIMDb(item); imdb != "" {
			return imdb
		}
	}
	return stremioPrefix + item.ID.String()
}

// stremioPreview describes a movie, a series, a recording or a collection
// as catalogs list it, with Polyfin's description and images, its poster
// of the shape the addon gives (an image Polyfin put in place of the
// addon's poster has none).
func stremioPreview(base string, item library.Item) stremio.Meta {
	meta := stremio.Meta{ID: stremioID(item), Type: stremioType(item.Kind), Name: item.Name, Description: item.Overview,
		Poster: stremioImage(base, item, "Primary"), Background: stremioImage(base, item, "Backdrop"), Logo: stremioImage(base, item, "Logo"),
		Genres: item.Genres}
	switch {
	case item.WidePrimary:
		meta.PosterShape = stremio.ShapeLandscape
	case item.PosterShape != "":
		meta.PosterShape = item.PosterShape
	}
	if item.ProductionYear > 0 {
		meta.ReleaseInfo = stremio.Text(strconv.Itoa(item.ProductionYear))
		if item.Kind == library.KindSeries && item.EndDate != nil && item.EndDate.Year() > item.ProductionYear {
			meta.ReleaseInfo += stremio.Text("-" + strconv.Itoa(item.EndDate.Year()))
		}
	}
	if item.PremiereDate != nil {
		meta.Released = item.PremiereDate.UTC().Format(time.RFC3339)
	}
	if item.Runtime > 0 {
		meta.Runtime = stremio.Text(strconv.Itoa(int(item.Runtime.Minutes())) + " min")
	}
	if item.CommunityRating > 0 {
		meta.ImdbRating = stremio.Text(strconv.FormatFloat(item.CommunityRating, 'f', 1, 64))
	}
	return meta
}

// stremioChannelMeta describes a channel, its logo as its poster.
func stremioChannelMeta(base string, channel library.Item) stremio.Meta {
	meta := stremio.Meta{ID: stremioID(channel), Type: "tv", Name: channel.Name, Poster: stremioImage(base, channel, "Primary"),
		PosterShape: stremio.ShapeSquare, Genres: channel.Genres}
	meta.Logo = meta.Poster
	if channel.Number != "" {
		meta.Description = channel.Number
	}
	return meta
}

// stremioMeta answers the description of a title, a recording, a channel
// or a collection the user may see, with a series' episodes: 404 for any
// other.
func (h *Handler) stremioMeta(w http.ResponseWriter, r *http.Request) {
	_, user, ok := h.openStremioLink(w, r)
	if !ok {
		return
	}
	id, found := strings.CutSuffix(r.PathValue("id"), ".json")
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	ctx, base := r.Context(), baseURL(r)
	var meta any
	var err error
	if r.PathValue("type") == "collection" {
		meta, found, err = h.stremioCollectionMeta(ctx, user, base, id)
	} else {
		meta, found, err = h.stremioDescribe(ctx, user, base, r.PathValue("type"), id)
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	writeStremio(w, struct {
		Meta any `json:"meta"`
	}{meta})
}

// stremioDescribe describes the title, recording or channel of kind the
// addon names id.
func (h *Handler) stremioDescribe(ctx context.Context, user accounts.User, base, kind, id string) (stremio.Meta, bool, error) {
	if kind == "tv" {
		channel, err := h.stremioChannel(ctx, user, id)
		if err != nil {
			return stremio.Meta{}, false, ignoreNotFound(err)
		}
		return stremioChannelMeta(base, channel), true, nil
	}
	titles, err := h.stremioTitlesOf(ctx, user, kind, id)
	if err != nil || len(titles) == 0 {
		return stremio.Meta{}, false, err
	}
	item := titles[0]
	meta := stremioPreview(base, item)
	if item.Kind != library.KindSeries {
		return meta, true, nil
	}
	episodes, err := h.Library.AppEpisodes(ctx, user, item.ID)
	if err != nil {
		return stremio.Meta{}, false, ignoreNotFound(err)
	}
	meta.Videos = make([]stremio.Video, 0, len(episodes))
	for _, episode := range episodes {
		video := stremio.Video{ID: stremioEpisodeID(meta.ID, episode), Title: episode.Name, Season: stremio.Number(episode.ParentIndexNumber),
			Episode: stremio.Number(episode.IndexNumber), Overview: episode.Overview, Thumbnail: stremioImage(base, episode, "Primary")}
		if episode.PremiereDate != nil {
			video.Released = episode.PremiereDate.UTC().Format(time.RFC3339)
		}
		if !episode.Available {
			video.Available = new(false)
		}
		meta.Videos = append(meta.Videos, video)
	}
	return meta, true, nil
}

// stremioEpisodeID names an episode of the series the addon names series:
// by its season and number after the series' IMDb identifier, as Stremio
// apps name episodes, else by Polyfin's identifier.
func stremioEpisodeID(series string, episode library.Item) string {
	if strings.HasPrefix(series, "tt") {
		return series + ":" + strconv.Itoa(episode.ParentIndexNumber) + ":" + strconv.Itoa(episode.IndexNumber)
	}
	return stremioPrefix + episode.ID.String()
}

func ignoreNotFound(err error) error {
	if errors.Is(err, library.ErrNotFound) {
		return nil
	}
	return err
}

// stremioTitlesOf finds the movies, series, home videos or recordings of
// kind, movie or series, the addon names id: those an IMDb identifier
// names as Jellyfin apps find them by it, a title of another addon's
// catalog that the user's addons describe included (see
// library.Service.AppTitlesByIMDb), or the one item of Polyfin's
// identifier. A home video and a recording are movies. None is found for
// a title the user may not see.
func (h *Handler) stremioTitlesOf(ctx context.Context, user accounts.User, kind, id string) ([]library.Item, error) {
	var want library.Kind
	switch kind {
	case "movie":
		want = library.KindMovie
	case "series":
		want = library.KindSeries
	default:
		return nil, nil
	}
	if imdbShaped(id) {
		return h.Library.AppTitlesByIMDb(ctx, user, want, id)
	}
	raw, ok := strings.CutPrefix(id, stremioPrefix)
	parsed, err := accounts.ParseID(raw)
	if !ok || err != nil {
		return nil, nil
	}
	item, err := h.Library.AppItem(ctx, user, parsed)
	switch {
	case err == nil && (item.Kind == want || want == library.KindMovie && item.Kind == library.KindVideo):
		return []library.Item{item}, nil
	case err != nil && !errors.Is(err, library.ErrNotFound):
		return nil, err
	case want == library.KindMovie && user.LiveTv:
		if recording, ok := h.recordingTitle(ctx, user, parsed); ok && !h.recordingInProgress(ctx, parsed) {
			return []library.Item{recording}, nil
		}
	}
	return nil, nil
}

// recordingInProgress reports whether the recording id is under way: it
// has no file to play yet.
func (h *Handler) recordingInProgress(ctx context.Context, id accounts.ID) bool {
	rec, err := h.Recordings.Recording(ctx, id)
	return err != nil || rec.InProgress()
}

// stremioChannel finds the channel the addon names id, among the user's
// channels of their IPTV sources.
func (h *Handler) stremioChannel(ctx context.Context, user accounts.User, id string) (library.Item, error) {
	raw, ok := strings.CutPrefix(id, stremioPrefix)
	parsed, err := accounts.ParseID(raw)
	if !ok || err != nil {
		return library.Item{}, library.ErrNotFound
	}
	return h.outputChannel(ctx, stremioOutput, user, parsed)
}

// stremioStreams answers the streams of a movie, an episode, a recording
// or a channel the user may see, as their Jellyfin apps offer them, those
// of stream addons included, each at Polyfin's address: none for any
// other, as Stremio apps ask every addon for the streams of what the user
// opens.
func (h *Handler) stremioStreams(w http.ResponseWriter, r *http.Request) {
	_, user, ok := h.openStremioLink(w, r)
	if !ok {
		return
	}
	id, found := strings.CutSuffix(r.PathValue("id"), ".json")
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	streams, err := h.stremioStreamsOf(r, user, r.PathValue("type"), id)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if streams == nil {
		streams = []stremio.Stream{}
	}
	writeStremio(w, struct {
		Streams []stremio.Stream `json:"streams"`
	}{streams})
}

// stremioStreamsOf lists the streams of what the addon names id, of kind.
func (h *Handler) stremioStreamsOf(r *http.Request, user accounts.User, kind, id string) ([]stremio.Stream, error) {
	ctx := r.Context()
	name := h.Accounts.Settings().ServerName
	if name == "" {
		name = "Polyfin"
	}
	if kind == "tv" {
		channel, err := h.stremioChannel(ctx, user, id)
		if err != nil {
			return nil, ignoreNotFound(err)
		}
		return []stremio.Stream{{Name: name, Description: channel.Name, URL: stremioRoot(r) + "/channels/" + channel.ID.String() + ".ts",
			BehaviorHints: stremio.StreamBehavior{NotWebReady: true}}}, nil
	}
	var played []library.Item
	var err error
	switch {
	case kind == "series":
		played, err = h.stremioEpisodes(ctx, user, id)
	case kind == "movie":
		played, err = h.stremioTitlesOf(ctx, user, kind, id)
	}
	if err != nil {
		return nil, err
	}
	// The titles' versions are asked together: an IMDb identifier may name
	// a title of Polyfin's own sources and an addon's.
	lists := make([][]library.Version, len(played))
	errs := make([]error, len(played))
	var asked sync.WaitGroup
	for i, item := range played {
		asked.Go(func() { lists[i], errs[i] = h.stremioVersions(ctx, user, item) })
	}
	asked.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	var streams []stremio.Stream
	given := map[string]bool{}
	for i, item := range played {
		p := playable{item: item, versions: lists[i], tracks: h.titleTracks(ctx, user, item)}
		// The versions are named as Jellyfin apps name them (see
		// versionNames).
		names := h.versionNames(ctx, item, lists[i])
		for _, version := range lists[i] {
			// A file both titles list is given once.
			if version.URL != "" && given[version.URL] {
				continue
			}
			converted, ok := h.stremioConverted(ctx, user, p, version)
			if !ok {
				continue
			}
			given[version.URL] = true
			streams = append(streams, stremioStream(name, stremioRoot(r), item, version, names[version.ID], converted))
		}
	}
	return streams, nil
}

// stremioEpisodes finds the episodes the addon names id: by their series'
// IMDb identifier, season and number, or the one of Polyfin's identifier.
func (h *Handler) stremioEpisodes(ctx context.Context, user accounts.User, id string) ([]library.Item, error) {
	if parts := stremioEpisode.FindStringSubmatch(id); parts != nil {
		season, _ := strconv.Atoi(parts[2])
		number, _ := strconv.Atoi(parts[3])
		series, err := h.Library.AppTitlesByIMDb(ctx, user, library.KindSeries, parts[1])
		if err != nil {
			return nil, err
		}
		var found []library.Item
		for _, s := range series {
			episodes, err := h.Library.AppEpisodes(ctx, user, s.ID)
			if err != nil {
				if errors.Is(err, library.ErrNotFound) {
					continue
				}
				return nil, err
			}
			for _, episode := range episodes {
				if episode.ParentIndexNumber == season && episode.IndexNumber == number {
					found = append(found, episode)
				}
			}
		}
		return found, nil
	}
	raw, ok := strings.CutPrefix(id, stremioPrefix)
	parsed, err := accounts.ParseID(raw)
	if !ok || err != nil {
		return nil, nil
	}
	episode, err := h.Library.AppItem(ctx, user, parsed)
	if err != nil || episode.Kind != library.KindEpisode {
		return nil, ignoreNotFound(err)
	}
	return []library.Item{episode}, nil
}

// stremioVersions lists the versions of a movie, an episode or a home
// video that the user is offered (see offered), as PlaybackInfo lists them
// (see library.Service.VersionsToPlay): Polyfin's own sources' and the
// stream addons', the addons asked with its waits and its remembered
// lists; or a finished recording's file.
func (h *Handler) stremioVersions(ctx context.Context, user accounts.User, item library.Item) ([]library.Version, error) {
	if item.Kind == library.KindRecording {
		return h.recordingVersions(ctx, item), nil
	}
	versions, _, err := h.Library.VersionsToPlay(ctx, user, item.ID)
	if err != nil {
		return nil, ignoreNotFound(err)
	}
	return h.offered(ctx, user, item, versions), nil
}

// stremioStream describes a version as a stream of the addon: played
// through Polyfin at its own address under the link, under, as it is (see
// stremioPlay) or, when converted, over HLS (see stremioHLS), with the
// text subtitle files beside it (see stremioSubtitle). short is its short
// name, when the version names setting gives one.
func stremioStream(name, under string, item library.Item, version library.Version, short string, converted bool) stremio.Stream {
	lines := []string{cmp.Or(short, version.Name, version.Filename)}
	var facts []string
	if version.Height > 0 {
		facts = append(facts, strconv.Itoa(version.Height)+"p")
	}
	if version.Size > 0 {
		facts = append(facts, strconv.FormatFloat(float64(version.Size)/(1<<30), 'f', 1, 64)+" GB")
	}
	if len(facts) > 0 {
		lines = append(lines, strings.Join(facts, " · "))
	}
	played := item.ID.String() + "/" + version.ID.String()
	stream := stremio.Stream{Name: name, Description: strings.Join(lines, "\n"), URL: under + "/play/" + played,
		BehaviorHints: stremio.StreamBehavior{BingeGroup: "polyfin-" + version.Addon, Filename: version.Filename,
			VideoSize: stremio.Number64(version.Size), NotWebReady: true}}
	if converted {
		stream.URL = under + "/hls/" + played + "/master.m3u8"
	}
	for _, file := range version.Subtitles {
		if stremioSubtitleFile(file) {
			stream.Subtitles = append(stream.Subtitles, stremio.Subtitle{ID: stremio.Text(file.ID.String()),
				URL: under + "/subtitles/" + played + "/" + file.ID.String() + ".srt", Lang: cmpOr(localization.LanguageCode(file.Language), "und")})
		}
	}
	return stream
}

// stremioSubtitleFile reports whether a version's subtitle file goes with
// its stream: a text file, beside the version's file or listed with it.
func stremioSubtitleFile(file library.ExternalSubtitle) bool {
	return file.Torrent == nil && !pictureFile(file)
}

// stremioConverted reports whether a version of p plays converted on
// Stremio apps, as its analysis tells: a local folder's file never
// analyzed is analyzed now. Another version never analyzed is offered as
// it is: its play converts it as one stream if it must (see stremioPlay),
// and its streams are offered over HLS once a play analyzed it. ok is
// false for a file whose analysis fails now: its play would be refused.
func (h *Handler) stremioConverted(ctx context.Context, user accounts.User, p playable, version library.Version) (converted, ok bool) {
	analysis, known := h.Playback.Analyzed(ctx, version.ID)
	if !known && version.LocalFolder {
		var err error
		if analysis, err = h.Playback.Analyze(ctx, version); err != nil {
			return false, false
		}
		known = true
	}
	if !known {
		return false, true
	}
	request := h.stremioRequest(user, false)
	streams := h.sourceStreams(ctx, p, version, analysis, true, true)
	decision, _, _ := h.trackDecision(p, version, streams, analysis, request, h.convertible(h.Accounts.Conversions(user), user, version), false)
	return !decision.DirectPlay, true
}

// stremioProfile is what Stremio and Nuvio apps play as it is: MP4,
// Matroska, WebM and MPEG-TS files of the video and audio codecs their
// players read, with their subtitle tracks, which the apps show
// themselves. Anything else is converted to H.264 and AAC in MPEG-TS: over
// HLS when hls is set, else as one stream.
func stremioProfile(hls bool) *playback.DeviceProfile {
	video := "h264,hevc,h265,av1,vp9"
	audio := "aac,mp3,ac3,eac3,opus,flac,vorbis,alac,mp2"
	profile := &playback.DeviceProfile{Name: stremioApp,
		DirectPlayProfiles: []playback.DirectPlayProfile{
			{Container: "mp4,m4v,mov", Type: "Video", VideoCodec: video, AudioCodec: audio},
			{Container: "mkv,webm", Type: "Video", VideoCodec: video + ",vp8", AudioCodec: audio},
			{Container: "ts,mpegts,m2ts", Type: "Video", VideoCodec: video + ",mpeg2video", AudioCodec: audio},
		},
		TranscodingProfiles: []playback.TranscodingProfile{{Container: "ts", Type: "Video", VideoCodec: "h264", AudioCodec: "aac,ac3",
			Protocol: "hls", Context: "Streaming", MaxAudioChannels: "6", OneFile: !hls}},
	}
	for _, format := range []string{"subrip", "srt", "ass", "ssa", "webvtt", "vtt", "mov_text", "pgssub", "dvdsub", "dvbsub", "dvb_subtitle"} {
		profile.SubtitleProfiles = append(profile.SubtitleProfiles, playback.SubtitleProfile{Format: format, Method: "Embed"})
	}
	return profile
}

// stremioRequest is the PlaybackInfo request a Stremio app's play stands
// for: stremioProfile, under the user's bitrate limit and quality group,
// with no subtitle asked: the app picks the file's tracks itself, and no
// subtitle is burned in. Over HLS, the version is converted.
func (h *Handler) stremioRequest(user accounts.User, hls bool) playbackInfoRequest {
	request := playbackInfoRequest{DeviceProfile: stremioProfile(hls), SubtitleStreamIndex: looseInt{value: -1, set: true}}
	if hls {
		request.EnableDirectPlay = new(false)
	}
	limitBitrate(&request, user)
	h.limitHeight(&request, user)
	return request
}

// stremioDevice is the device a Stremio app plays from, for the link's
// playbacks: one per link and address, so that a link installed on two
// devices counts two playbacks at once.
func stremioDevice(link accounts.AppLink, address string) accounts.ID {
	sum := sha256.Sum256([]byte("stremio " + link.ID.String() + " " + address))
	var id accounts.ID
	copy(id[:], sum[:])
	return id
}

// stremioTarget is what a link's play route names: a movie, an episode, a
// home video or a finished recording, and the version of it the user is
// offered among only.versions, which a conversion may go on from.
type stremioTarget struct {
	link    accounts.AppLink
	user    accounts.User
	item    library.Item
	only    onlyVersion
	version library.Version
}

// stremioTargetOf reads the item and the version a play route names, of
// Polyfin's own sources or of a stream addon, or answers the request
// itself. The version is found as the Jellyfin stream routes find it (see
// library.Service.Version): as the listing of the streams remembered it,
// the addon not asked again for each request over HLS; it plays while the
// user is offered it (see offered), among the title's versions remembered.
func (h *Handler) stremioTargetOf(w http.ResponseWriter, r *http.Request) (stremioTarget, bool) {
	link, user, ok := h.openStremioLink(w, r)
	if !ok {
		return stremioTarget{}, false
	}
	itemID, itemErr := accounts.ParseID(r.PathValue("item"))
	versionID, versionErr := accounts.ParseID(r.PathValue("version"))
	if itemErr != nil || versionErr != nil {
		w.WriteHeader(http.StatusNotFound)
		return stremioTarget{}, false
	}
	ctx := r.Context()
	item, err := h.Library.AppItem(ctx, user, itemID)
	switch {
	case err == nil && item.Kind != library.KindMovie && item.Kind != library.KindEpisode && item.Kind != library.KindVideo:
		w.WriteHeader(http.StatusNotFound)
		return stremioTarget{}, false
	case errors.Is(err, library.ErrNotFound):
		recording, found := library.Item{}, false
		if user.LiveTv {
			recording, found = h.recordingTitle(ctx, user, itemID)
		}
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return stremioTarget{}, false
		}
		item = recording
	case err != nil:
		h.internalError(w, r, err)
		return stremioTarget{}, false
	}
	var versions []library.Version
	if item.Kind == library.KindRecording {
		versions = h.recordingVersions(ctx, item)
	} else {
		version, err := h.Library.Version(ctx, user, item.ID, versionID)
		if errors.Is(err, library.ErrNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return stremioTarget{}, false
		}
		if err != nil {
			h.internalError(w, r, err)
			return stremioTarget{}, false
		}
		versions = []library.Version{version}
		if known, ok := h.Library.CachedVersions(ctx, user, item.ID); ok && slices.ContainsFunc(known, func(v library.Version) bool { return v.ID == version.ID }) {
			versions = known
		}
		versions = h.offered(ctx, user, item, versions)
	}
	at := slices.IndexFunc(versions, func(v library.Version) bool { return v.ID == versionID })
	if at < 0 {
		w.WriteHeader(http.StatusNotFound)
		return stremioTarget{}, false
	}
	return stremioTarget{link: link, user: user, item: item, only: onlyVersion{versions: versions, version: versionID}, version: versions[at]}, true
}

// stremioDeviceOf is the device of a Stremio app's request, among its
// link's (see stremioDevice), and the request's answer, counted for it
// (see meteredDevice).
func (h *Handler) stremioDeviceOf(w http.ResponseWriter, r *http.Request, link accounts.AppLink) (dlna.Device, *meteredWriter) {
	address := forwarded.Client(r)
	device := dlna.Device{ID: stremioDevice(link, address), Address: address, Name: link.Name}
	return device, h.meteredDevice(w, r, device.ID)
}

// stremioPlay serves a version of a movie, an episode, a home video or a
// finished recording to a Stremio app: the one the stream named, of
// Polyfin's own sources or relayed from a stream addon's link, as
// playVideo serves a DLNA device's, until the app leaves or the link no
// longer opens it (see watchIPTVLink).
func (h *Handler) stremioPlay(w http.ResponseWriter, r *http.Request) {
	target, ok := h.stremioTargetOf(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	device, counted := h.stremioDeviceOf(w, r, target.link)
	defer counted.release()
	// A recording plays while its user has Live TV, as it is listed.
	go h.watchIPTVLink(ctx, cancel, r, h.reopenAppLink(r, accounts.AppLinkStremio), target.item.Kind == library.KindRecording)
	h.playVideo(counted, r.WithContext(ctx), dlna.Play{Device: device, User: target.user, Item: target.item}, stremioPlayerOf(r),
		h.stremioRequest(target.user, false), &target.only)
}

// stremioHLS serves a version a Stremio app gets converted (see
// stremioConverted) over HLS, as Jellyfin apps get it, under the link: its
// master playlist, its media playlists, those of its lower qualities, and
// their segments, in which the app seeks. The play's first request chooses
// the conversion, which its next requests keep (see dlnaPlay.params); it
// counts as one of the user's playbacks at once, refused past them with
// 429, and reaches the end of each segment sent. Each request opens the
// link again: a link refused stops the play at its next request.
func (h *Handler) stremioHLS(w http.ResponseWriter, r *http.Request) {
	target, ok := h.stremioTargetOf(w, r)
	if !ok {
		return
	}
	segment := r.PathValue("playlistId") != ""
	name, playlist := strings.CutSuffix(r.PathValue("file"), ".m3u8")
	if !segment && (!playlist || name != "master" && name != "main") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	device, counted := h.stremioDeviceOf(w, r, target.link)
	defer counted.release()
	play := dlna.Play{Device: device, User: target.user, Item: target.item}
	var params, method string
	var converted plays.Converted
	var runtime time.Duration
	h.dlna.mu.Lock()
	if kept, ok := h.dlna.plays[dlnaKey(device.ID, target.item.ID)]; ok && kept.version == target.version.ID && kept.params != "" {
		params, method, converted, runtime = kept.params, kept.method, kept.converted, kept.runtime
	}
	h.dlna.mu.Unlock()
	var choice dlnaChosen
	if params == "" {
		if choice, ok = h.chooseDLNA(counted, r, play, h.stremioRequest(target.user, true), &target.only); !ok {
			return
		}
		defer choice.release()
		if !choice.chosen.decision.HLS {
			counted.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		method, converted = dlnaMethod(choice.chosen.decision)
		runtime = cmpDuration(choice.chosen.analysis.Duration, target.item.Runtime)
	}
	player := stremioPlayerOf(r)
	current, done, err := h.beginDLNA(r.Context(), play, player, target.version.ID, method, converted, runtime)
	if errors.Is(err, errDLNALimit) {
		counted.WriteHeader(player.limited)
		return
	}
	if err != nil {
		h.internalError(counted, r, err)
		return
	}
	defer done()
	if params == "" {
		source := h.decidedSource(r, choice.p, choice.chosen, choice.request, current.id)
		if _, params, _ = strings.Cut(source.TranscodingUrl, "?"); params == "" {
			counted.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		h.reasons.Put(current.id, choice.chosen.decision.Reasons)
	}
	h.dlna.mu.Lock()
	if current.params == "" {
		current.params = params
	}
	h.dlna.mu.Unlock()
	paramsRequest := r.Clone(r.Context())
	paramsRequest.URL = &url.URL{Path: r.URL.Path, RawQuery: params}
	req, ok := h.onlyConversion(counted, paramsRequest, target.user, target.item.ID, target.version.ID, current.id, &target.only)
	if !ok {
		return
	}
	// The subtitle files go with the stream (see stremioStream).
	req.uris, req.renditions = "", false
	conversion := func(http.ResponseWriter, *http.Request) (remuxRequest, bool) { return req, true }
	if !segment {
		h.servePlaylist(counted, r, name, conversion)
		return
	}
	h.serveSegment(counted, r, conversion)
	if _, ok := playlistVariant(strings.ToLower(r.PathValue("playlistId"))); !ok || r.Context().Err() != nil {
		return
	}
	number, _ := strings.CutSuffix(r.PathValue("file"), "."+req.remux.Format.Extension())
	if n, err := strconv.Atoi(number); err == nil && n >= 0 {
		if plan, err := h.Playback.RemuxPlan(r.Context(), req.remux); err == nil && n < plan.Len() {
			h.reachedDLNA(r.Context(), current, plan.End(n))
		}
	}
}

// stremioSubtitle serves a text subtitle file of a version a Stremio app
// plays (see stremioSubtitleFile), as SubRip.
func (h *Handler) stremioSubtitle(w http.ResponseWriter, r *http.Request) {
	target, ok := h.stremioTargetOf(w, r)
	if !ok {
		return
	}
	raw, srt := strings.CutSuffix(r.PathValue("file"), ".srt")
	id, err := accounts.ParseID(raw)
	at := slices.IndexFunc(target.version.Subtitles, func(file library.ExternalSubtitle) bool { return file.ID == id })
	if !srt || err != nil || at < 0 || !stremioSubtitleFile(target.version.Subtitles[at]) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	file, err := h.currentFile(r.Context(), target.version, target.version.Subtitles[at])
	var text subtitleText
	if err == nil {
		text, err = h.subtitleFile(r.Context(), file)
	}
	if err != nil {
		if r.Context().Err() == nil {
			h.Logger.Warn("A subtitle for a Stremio app could not be read", "addon", file.Addon, "error", err)
		}
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	data, contentType, _ := text.write("srt", 0)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
