package jellyfin

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/logs"
)

// The Subsonic API, with the OpenSubsonic extensions, serves Polyfin's
// music to Subsonic music apps at /rest/{method} and /rest/{method}.view,
// with GET or a POST form. An app signs in with the user's name and an app
// password of theirs, an app link of the subsonic kind (see
// accounts.AppLinkByPassword), given as p (plain or "enc:" and hex), or as
// t, the MD5 of the password and the salt s; or with the app password
// alone, as apiKey. The account's own password, its sign-in tokens and the
// Jellyfin API's keys are no app password: every request with them is
// refused. App passwords are counted per client as the app links' tokens
// are: a wrong one counts as a failure, and a client past its failures is
// refused them, never a valid app password. getOpenSubsonicExtensions
// alone answers without a sign-in, as OpenSubsonic asks. Browser apps are
// answered across origins, as the Jellyfin API answers them: credentials
// travel in the request, never in cookies.
//
// Answers are XML unless f is json. Lists read what Polyfin keeps, and ask
// no addon (see library.KeptAlbums); a search asks the music addons as the
// Jellyfin API's search does. Identifiers are those of the Jellyfin API's
// items, but for the music folders, which Subsonic numbers (see
// subsonicFolderID).

const (
	// subsonicVersion is the version of the Subsonic API Polyfin answers.
	subsonicVersion = "1.16.1"
	// subsonicType names Polyfin in the answers, as OpenSubsonic asks.
	subsonicType = "polyfin"
	// subsonicNamespace is the namespace of the XML answers.
	subsonicNamespace = "http://subsonic.org/restapi"
	// subsonicApp names the app of a Subsonic app's playbacks when it
	// gives no name of its own (c).
	subsonicApp = "Subsonic app"
	// subsonicFormLimit bounds the body of a POST form.
	subsonicFormLimit = 1 << 20
	// subsonicPasswordLimit and subsonicSaltLimit bound the password and
	// the salt an app signs in with: longer ones are refused before any
	// lookup.
	subsonicPasswordLimit = 128
	subsonicSaltLimit     = 64
)

// The error codes of the Subsonic API.
const (
	ssGeneric      = 0
	ssMissing      = 10
	ssClientOld    = 20
	ssServerOld    = 30
	ssWrongSignIn  = 40
	ssConflicting  = 43
	ssWrongAPIKey  = 44
	ssUnauthorized = 50
	ssNotFound     = 70
)

// subsonicCall is a request of a Subsonic app, once it signed in: its
// parameters, the format of its answer, its user and the app password it
// signed in with, which stands for its device.
type subsonicCall struct {
	h      *Handler
	w      http.ResponseWriter
	r      *http.Request
	form   url.Values
	json   bool
	user   accounts.User
	link   accounts.AppLink
	client string
	// status is the status of the answer, 200 unless set.
	status int
}

// subsonicMethods are the methods of the API, by name.
func (h *Handler) subsonicMethods() map[string]func(*subsonicCall) {
	return map[string]func(*subsonicCall){
		"ping":              func(c *subsonicCall) { c.ok(&subsonicResponse{}) },
		"getLicense":        func(c *subsonicCall) { c.ok(&subsonicResponse{License: &ssLicense{Valid: true}}) },
		"tokenInfo":         func(c *subsonicCall) { c.ok(&subsonicResponse{TokenInfo: &ssTokenInfo{Username: c.user.Name}}) },
		"getUser":           h.subsonicUser,
		"getMusicFolders":   h.subsonicMusicFolders,
		"getIndexes":        h.subsonicIndexes,
		"getArtists":        h.subsonicArtists,
		"getArtist":         h.subsonicArtist,
		"getAlbum":          h.subsonicAlbum,
		"getSong":           h.subsonicSong,
		"getMusicDirectory": h.subsonicDirectory,
		"getGenres":         h.subsonicGenres,
		"getAlbumList":      func(c *subsonicCall) { h.subsonicAlbumList(c, false) },
		"getAlbumList2":     func(c *subsonicCall) { h.subsonicAlbumList(c, true) },
		"getRandomSongs":    h.subsonicRandomSongs,
		"getSongsByGenre":   h.subsonicSongsByGenre,
		"getStarred":        func(c *subsonicCall) { h.subsonicStarred(c, false) },
		"getStarred2":       func(c *subsonicCall) { h.subsonicStarred(c, true) },
		"getNowPlaying":     h.subsonicNowPlaying,
		"search2":           func(c *subsonicCall) { h.subsonicSearch(c, false) },
		"search3":           func(c *subsonicCall) { h.subsonicSearch(c, true) },
		"getPlaylists":      h.subsonicPlaylists,
		"getPlaylist":       h.subsonicPlaylist,
		"createPlaylist":    h.subsonicCreatePlaylist,
		"updatePlaylist":    h.subsonicUpdatePlaylist,
		"deletePlaylist":    h.subsonicDeletePlaylist,
		"stream":            func(c *subsonicCall) { h.subsonicStream(c, false) },
		"download":          func(c *subsonicCall) { h.subsonicStream(c, true) },
		"getCoverArt":       h.subsonicCoverArt,
		"getLyrics":         h.subsonicLyrics,
		"getLyricsBySongId": h.subsonicLyricsBySongID,
		"scrobble":          h.subsonicScrobble,
		"star":              func(c *subsonicCall) { h.subsonicStar(c, true) },
		"unstar":            func(c *subsonicCall) { h.subsonicStar(c, false) },
		"setRating":         h.subsonicSetRating,
		"getPlayQueue":      h.subsonicPlayQueue,
		"savePlayQueue":     h.subsonicSavePlayQueue,
		// What Polyfin does not keep answers empty, sparing apps an error.
		"getArtistInfo2":   func(c *subsonicCall) { c.ok(&subsonicResponse{ArtistInfo2: &ssInfo{}}) },
		"getAlbumInfo2":    func(c *subsonicCall) { c.ok(&subsonicResponse{AlbumInfo: &ssInfo{}}) },
		"getTopSongs":      func(c *subsonicCall) { c.ok(&subsonicResponse{TopSongs: &ssSongs{Songs: []ssChild{}}}) },
		"getSimilarSongs2": func(c *subsonicCall) { c.ok(&subsonicResponse{SimilarSongs2: &ssSongs{Songs: []ssChild{}}}) },
		"getScanStatus":    func(c *subsonicCall) { c.ok(&subsonicResponse{ScanStatus: &ssScanStatus{}}) },
		"getInternetRadioStations": func(c *subsonicCall) {
			c.ok(&subsonicResponse{InternetRadioStations: &ssRadioStations{Stations: []struct{}{}}})
		},
		"getPodcasts":  func(c *subsonicCall) { c.ok(&subsonicResponse{Podcasts: &ssPodcasts{Channels: []struct{}{}}}) },
		"getBookmarks": func(c *subsonicCall) { c.ok(&subsonicResponse{Bookmarks: &ssBookmarks{Bookmarks: []struct{}{}}}) },
	}
}

// subsonicExtensions are the OpenSubsonic extensions Polyfin supports.
var subsonicExtensions = []ssExtension{
	{Name: "apiKeyAuthentication", Versions: []int{1}},
	{Name: "formPost", Versions: []int{1}},
	{Name: "songLyrics", Versions: []int{1}},
	{Name: "transcodeOffset", Versions: []int{1}},
}

// SubsonicAPI serves the Subsonic API under /rest/.
func (h *Handler) SubsonicAPI() http.Handler {
	methods := h.subsonicMethods()
	return cors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		c := &subsonicCall{h: h, w: w, r: r}
		if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD, POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, subsonicFormLimit)
		if err := r.ParseForm(); err != nil {
			c.form = r.URL.Query()
			c.json = c.form.Get("f") == "json"
			c.fail(ssGeneric, "The form could not be read")
			return
		}
		c.form = r.Form
		c.json = c.form.Get("f") == "json"
		name, _ := strings.CutPrefix(r.URL.Path, "/rest/")
		name = strings.TrimSuffix(name, ".view")
		if name == "getOpenSubsonicExtensions" {
			c.ok(&subsonicResponse{Extensions: subsonicExtensions})
			return
		}
		method, found := methods[name]
		if !found {
			c.status = http.StatusNotFound
			c.fail(ssNotFound, "Unknown method")
			return
		}
		if !c.checkVersion() || !h.subsonicSignIn(c) {
			return
		}
		// A request builds the user's view of the library once.
		c.r = r.WithContext(library.PerRequest(r.Context()))
		method(c)
	}))
}

// checkVersion answers a request of a client that names no version of
// the API, or one Polyfin does not speak, and reports whether it goes on.
func (c *subsonicCall) checkVersion() bool {
	version := c.form.Get("v")
	if version == "" {
		c.fail(ssMissing, "Required parameter is missing: v")
		return false
	}
	parts := strings.Split(version, ".")
	major, err := strconv.Atoi(parts[0])
	minor := 0
	if err == nil && len(parts) > 1 {
		minor, err = strconv.Atoi(parts[1])
	}
	switch {
	case err != nil:
		c.fail(ssMissing, "Unknown version: "+version)
	case major < 1:
		c.fail(ssClientOld, "Incompatible Subsonic REST protocol version: the app must be upgraded")
	case major > 1 || minor > 16:
		c.fail(ssServerOld, "Incompatible Subsonic REST protocol version: Polyfin speaks "+subsonicVersion)
	default:
		return true
	}
	return false
}

// subsonicSignIn signs a request in with an app password, as the package
// comment tells, or answers it: its user must be allowed app passwords,
// and to connect now and from where they are.
func (h *Handler) subsonicSignIn(c *subsonicCall) bool {
	form := c.form
	apiKey, name, password, token, salt := form.Get("apiKey"), form.Get("u"), form.Get("p"), form.Get("t"), form.Get("s")
	switch {
	case apiKey != "" && (name != "" || password != "" || token != "" || salt != ""):
		c.fail(ssConflicting, "Multiple conflicting authentication mechanisms provided")
		return false
	case apiKey == "" && name == "":
		c.fail(ssMissing, "Required parameter is missing: u")
		return false
	case apiKey == "" && password != "" && (token != "" || salt != ""):
		c.fail(ssConflicting, "Multiple conflicting authentication mechanisms provided")
		return false
	case apiKey == "" && password == "" && (token == "" || salt == ""):
		c.fail(ssMissing, "Required parameter is missing: p, or t and s")
		return false
	}
	if len(password) > subsonicPasswordLimit || len(salt) > subsonicSaltLimit || token != "" && !md5Hex(token) {
		c.fail(ssWrongSignIn, "Wrong username or password")
		return false
	}
	ctx := c.r.Context()
	var link accounts.AppLink
	var user accounts.User
	var err error
	switch {
	case apiKey != "":
		link, user, err = h.Accounts.AppLinkByToken(ctx, accounts.AppLinkSubsonic, apiKey)
	case password != "":
		if hexed, ok := strings.CutPrefix(password, "enc:"); ok {
			decoded, decodeErr := hex.DecodeString(hexed)
			if decodeErr != nil {
				c.fail(ssWrongSignIn, "Wrong username or password")
				return false
			}
			password = string(decoded)
		}
		// Found by its hash, so that it needs no key to open its sealed
		// copy.
		link, user, err = h.Accounts.AppLinkByPassword(ctx, accounts.AppLinkSubsonic, name, password)
	default:
		token = strings.ToLower(token)
		link, user, err = h.Accounts.AppLinkBySaltedPassword(ctx, accounts.AppLinkSubsonic, name, func(stored string) bool {
			// The app may hash the password as it is kept or as it is
			// shown, in either letter case: each form is compared.
			matched := 0
			for _, form := range accounts.AppPasswordForms(stored) {
				sum := md5.Sum([]byte(form + salt))
				matched |= subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(token))
			}
			return matched == 1
		})
	}
	switch {
	case errors.Is(err, accounts.ErrAppLinkUnknown):
		// Counted per client, apart from the sign-ins: past its failures,
		// a client is told to wait.
		if attempt, _ := h.AppLinks.Reserve(forwarded.Client(c.r)); attempt == nil {
			c.status = http.StatusTooManyRequests
			c.fail(ssWrongSignIn, "Too many failed sign-ins from this address: try again later")
			return false
		} else {
			attempt.Fail()
		}
		if apiKey != "" {
			c.fail(ssWrongAPIKey, "Invalid API key")
		} else {
			c.fail(ssWrongSignIn, "Wrong username or password")
		}
		return false
	case errors.Is(err, accounts.ErrAppLinksOff):
		c.fail(ssUnauthorized, "Subsonic apps are off for this user")
		return false
	case err != nil:
		c.internalError(err)
		return false
	case h.outsideHours(user) || remoteRefused(c.r, user):
		c.fail(ssUnauthorized, "This user may not connect now, or from this network")
		return false
	}
	c.user, c.link = user, link
	c.client = appName(form.Get("c"))
	return true
}

// md5Hex reports whether token has the shape of an MD5 in hexadecimal.
func md5Hex(token string) bool {
	_, err := hex.DecodeString(token)
	return len(token) == 2*md5.Size && err == nil
}

// appName is the name a Subsonic app gives itself, on one line and 64
// characters at most, subsonicApp when it gives none.
func appName(name string) string {
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if runes := []rune(name); len(runes) > 64 {
		name = string(runes[:64])
	}
	if name == "" {
		return subsonicApp
	}
	return name
}

// ok answers the request with its payload.
func (c *subsonicCall) ok(payload *subsonicResponse) {
	payload.Status = "ok"
	c.write(payload)
}

// fail answers the request with an error of code.
func (c *subsonicCall) fail(code int, message string) {
	c.write(&subsonicResponse{Status: "failed", Error: &ssError{Code: code, Message: message}})
}

// internalError logs err and answers the request with a generic error,
// unless the app left.
func (c *subsonicCall) internalError(err error) {
	if c.r.Context().Err() != nil {
		return
	}
	c.h.Logger.Error("A Subsonic API request failed", "path", logs.Route(c.r), "error", err)
	c.fail(ssGeneric, "The request failed")
}

// failure answers err of the library: a song, album, artist or folder
// that is none of the user's is not found.
func (c *subsonicCall) failure(err error) {
	if errors.Is(err, library.ErrNotFound) || errors.Is(err, errNotSubsonicMusic) {
		c.fail(ssNotFound, "The requested data was not found")
		return
	}
	c.internalError(err)
}

// errNotSubsonicMusic reports an item that is no music the user reaches
// through their music folders, or not of the kind asked for.
var errNotSubsonicMusic = errors.New("not music of the user's folders")

// write writes an answer in the request's format, with c.status, 200
// unless set.
func (c *subsonicCall) write(payload *subsonicResponse) {
	payload.Version, payload.Type, payload.ServerVersion, payload.OpenSubsonic = subsonicVersion, subsonicType, c.h.PolyfinVersion, true
	header := c.w.Header()
	header.Set("Cache-Control", "no-store")
	status := c.status
	if status == 0 {
		status = http.StatusOK
	}
	if c.json {
		header.Set("Content-Type", "application/json; charset=utf-8")
		c.w.WriteHeader(status)
		if c.r.Method == http.MethodHead {
			return
		}
		_ = json.NewEncoder(c.w).Encode(struct {
			Response *subsonicResponse `json:"subsonic-response"`
		}{payload})
		return
	}
	header.Set("Content-Type", "text/xml; charset=utf-8")
	c.w.WriteHeader(status)
	if c.r.Method == http.MethodHead {
		return
	}
	payload.Namespace = subsonicNamespace
	_, _ = io.WriteString(c.w, xml.Header)
	_ = xml.NewEncoder(c.w).Encode(payload)
}

// param is a parameter's value, "" when the request does not give it.
func (c *subsonicCall) param(name string) string { return c.form.Get(name) }

// required is a parameter's value, or answers the request: a parameter
// missing is error 10.
func (c *subsonicCall) required(name string) (string, bool) {
	value := c.form.Get(name)
	if value == "" {
		c.fail(ssMissing, "Required parameter is missing: "+name)
		return "", false
	}
	return value, true
}

// number is an integer parameter, fallback when missing or unreadable,
// held between low and high.
func (c *subsonicCall) number(name string, fallback, low, high int) int {
	n, err := strconv.Atoi(c.form.Get(name))
	if err != nil {
		return fallback
	}
	return min(max(n, low), high)
}

// id reads an identifier parameter, or answers the request: one missing is
// error 10, one that names nothing Polyfin could hold error 70.
func (c *subsonicCall) id(name string) (accounts.ID, bool) {
	value, ok := c.required(name)
	if !ok {
		return accounts.ID{}, false
	}
	id, err := accounts.ParseID(value)
	if err != nil {
		c.fail(ssNotFound, "The requested data was not found")
		return accounts.ID{}, false
	}
	return id, true
}

// ids reads the identifiers of a parameter given several times; one that
// names nothing Polyfin could hold is left out.
func (c *subsonicCall) ids(name string) []accounts.ID {
	var ids []accounts.ID
	for _, value := range c.form[name] {
		if id, err := accounts.ParseID(value); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// context is the request's context.
func (c *subsonicCall) context() context.Context { return c.r.Context() }
