package jellyfin

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/stremio"
)

// subsonicSuite is a test server with the Subsonic API on, and, when made
// with music, a local music folder of four songs made by FFmpeg.
type subsonicSuite struct {
	testServer
	t *testing.T
	// api is the address of the Subsonic API's routes, /rest/.
	api     string
	folders *localfiles.Service
	ffmpeg  string
	history *plays.History
	// listens are the listens the tracker counted, as main keeps them.
	tracker *plays.Tracker
}

// newSubsonicSuite makes a suite allowing failures wrong app passwords per
// client; music adds the music folder, which needs POLYFIN_TEST_FFMPEG.
func newSubsonicSuite(t *testing.T, failures int, music bool) subsonicSuite {
	t.Helper()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if music && ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	ffprobe := "ffprobe-not-installed"
	if ffmpeg != "" {
		ffprobe = filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	}
	suite := subsonicSuite{t: t, ffmpeg: ffmpeg}
	suite.testServer = newProbingServer(t, failures, ffprobe, func(o *Options, pool *pgxpool.Pool) {
		suite.folders = localfiles.New(pool, addons.New(pool, stremio.NewClient("test")), o.Library, slog.New(slog.DiscardHandler),
			o.Accounts.Settings, nil)
		t.Cleanup(suite.folders.Close)
		o.Library.UseLocal(suite.folders)
		suite.folders.UseFiles(o.Playback.LocalFiles(suite.folders.Open), o.Playback.LocalInputs(suite.folders))
		if ffmpeg != "" {
			suite.folders.UseTools(ffprobe, ffmpeg)
		}
		// Listens and the activity log are kept as main keeps them.
		suite.history = plays.NewHistory(pool, o.Accounts.Settings, o.Logger)
		log := o.Activity
		suite.tracker = plays.NewTracker(func(c plays.Change) {
			log.Played(t.Context(), c)
			if listen, ok := plays.ListenOf(c); ok {
				suite.history.RecordListen(t.Context(), listen)
			}
		})
		o.Plays, o.History = suite.tracker, suite.history
	})
	suite.handler.subsonicReport = 20 * time.Millisecond
	suite.setting(t, func(s *accounts.Settings) { s.SubsonicApps, s.PlaybackHistory = true, true })
	api := httptest.NewServer(suite.handler.SubsonicAPI())
	t.Cleanup(api.Close)
	suite.api = api.URL + "/rest/"
	if music {
		suite.music()
	}
	return suite
}

// music makes the music folder Records and scans it: two songs of an
// album of Tone Quartet, of Ambient, one of Square Club, of Metal, and one
// of The Echoes, each 32 seconds long.
func (s subsonicSuite) music() accounts.ID {
	t := s.t
	t.Helper()
	dir := t.TempDir()
	cover := filepath.Join(dir, "Tone Quartet", "Sine Studies", "cover.png")
	if err := os.MkdirAll(filepath.Dir(cover), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(s.ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=red:s=256x256", "-frames:v", "1", cover).
		CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	s.song(dir, "Tone Quartet/Sine Studies/01 First Light.flac", 32, "title=First Light", "artist=Tone Quartet", "album=Sine Studies",
		"track=1", "genre=Ambient", "date=2001", "lyrics=[00:01.00]A first line\n[00:02.50]A second line")
	s.song(dir, "Tone Quartet/Sine Studies/02 Second Wind.flac", 32, "title=Second Wind", "artist=Tone Quartet", "album=Sine Studies",
		"track=2", "genre=Ambient", "date=2001")
	s.song(dir, "Square Club/Pulse Works/01 Square One.mp3", 32, "title=Square One", "artist=Square Club", "album=Pulse Works", "track=1",
		"genre=Metal", "date=1999")
	s.song(dir, "The Echoes/Echo Valley/01 Far Call.flac", 32, "title=Far Call", "artist=The Echoes", "album=Echo Valley", "track=1",
		"genre=Ambient", "date=2010")
	return s.scanned("Records", dir)
}

// song makes a song of seconds at rel in dir with FFmpeg, with tags.
func (s subsonicSuite) song(dir, rel string, seconds int, tags ...string) {
	s.t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=" + strconv.Itoa(seconds), "-ac", "2"}
	for _, tag := range tags {
		args = append(args, "-metadata", tag)
	}
	if out, err := exec.Command(s.ffmpeg, append(args, path)...).CombinedOutput(); err != nil {
		s.t.Fatalf("%v: %s", err, out)
	}
}

// scanned adds dir as the music folder name and scans it.
func (s subsonicSuite) scanned(name, dir string) accounts.ID {
	s.t.Helper()
	folder, err := s.folders.Add(s.t.Context(), localfiles.NewFolder{Name: name, Path: dir, Kind: localfiles.KindMusic})
	if err != nil {
		s.t.Fatal(err)
	}
	if err := s.folders.Scan(s.t.Context(), folder.ID); err != nil {
		s.t.Fatal(err)
	}
	return folder.ID
}

// listener makes a user allowed app passwords, changed by change, and an
// app password of theirs for device.
func (s subsonicSuite) listener(name, device string, change func(*accounts.UserChanges)) (accounts.User, string) {
	s.t.Helper()
	user := s.user(name, func(c *accounts.UserChanges) {
		c.SubsonicApps = new(true)
		if change != nil {
			change(c)
		}
	})
	_, password, err := s.store.CreateAppLink(s.t.Context(), user.ID, accounts.AppLinkSubsonic, device)
	if err != nil {
		s.t.Fatal(err)
	}
	return user, password
}

// signedIn are the parameters of a request signed in as name with
// password, as it is.
func signedIn(name, password string) url.Values {
	return url.Values{"u": {name}, "p": {password}, "v": {"1.16.1"}, "c": {"Test app"}}
}

// subsonicAnswer is an answer of the API, as JSON.
type subsonicAnswer struct {
	status int
	body   []byte
	header http.Header
	// response is subsonic-response, nil when the body is not JSON.
	response map[string]any
}

// errorCode is the code of the answer's error, -1 for none.
func (a subsonicAnswer) errorCode() int {
	if failed, ok := a.response["error"].(map[string]any); ok {
		code, _ := failed["code"].(float64)
		return int(code)
	}
	return -1
}

// call asks the API's method with params, as JSON, by GET.
func (s subsonicSuite) call(method string, params url.Values) subsonicAnswer {
	s.t.Helper()
	query := url.Values{}
	for k, v := range params {
		query[k] = v
	}
	query.Set("f", "json")
	return s.request(http.MethodGet, method, query, nil)
}

// request asks method with params in its address and form in its body.
func (s subsonicSuite) request(verb, method string, params url.Values, form url.Values) subsonicAnswer {
	s.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequestWithContext(s.t.Context(), verb, s.api+method+"?"+params.Encode(), body)
	if err != nil {
		s.t.Fatal(err)
	}
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		s.t.Fatal(err)
	}
	defer response.Body.Close()
	answer := subsonicAnswer{status: response.StatusCode, header: response.Header}
	answer.body, _ = io.ReadAll(response.Body)
	var envelope map[string]map[string]any
	if json.Unmarshal(answer.body, &envelope) == nil {
		answer.response = envelope["subsonic-response"]
	}
	return answer
}

// ok asks method with params as JSON, and fails unless it answers ok.
func (s subsonicSuite) ok(method string, params url.Values) map[string]any {
	s.t.Helper()
	answer := s.call(method, params)
	if answer.status != http.StatusOK || answer.response["status"] != "ok" {
		s.t.Fatalf("%s: %d %s", method, answer.status, answer.body)
	}
	return answer.response
}

// xmlNode is an element of an XML answer.
type xmlNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []xmlNode  `xml:",any"`
	Text     string     `xml:",chardata"`
}

func (n xmlNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// children are the child elements of n named name.
func (n xmlNode) children(name string) []xmlNode {
	var found []xmlNode
	for _, c := range n.Children {
		if c.XMLName.Local == name {
			found = append(found, c)
		}
	}
	return found
}

// xmlCall asks method with params as XML, and returns its root.
func (s subsonicSuite) xmlCall(method string, params url.Values) xmlNode {
	s.t.Helper()
	answer := s.request(http.MethodGet, method, params, nil)
	if !strings.HasPrefix(answer.header.Get("Content-Type"), "text/xml") || !strings.HasPrefix(string(answer.body), xml.Header) {
		s.t.Fatalf("%s as XML: %s %s", method, answer.header.Get("Content-Type"), answer.body)
	}
	var root xmlNode
	if err := xml.Unmarshal(answer.body, &root); err != nil {
		s.t.Fatalf("%s as XML: %v in %s", method, err, answer.body)
	}
	if root.XMLName.Local != "subsonic-response" || root.XMLName.Space != subsonicNamespace {
		s.t.Fatalf("%s: root %v", method, root.XMLName)
	}
	return root
}

// listAt is the list of maps at key of m.
func listAt(m map[string]any, key string) []map[string]any {
	values, _ := m[key].([]any)
	result := make([]map[string]any, 0, len(values))
	for _, v := range values {
		if entry, ok := v.(map[string]any); ok {
			result = append(result, entry)
		}
	}
	return result
}

func object(m map[string]any, key string) map[string]any {
	found, _ := m[key].(map[string]any)
	return found
}

// fieldOf is the string field key of each entry.
func fieldOf(entries []map[string]any, key string) []string {
	result := make([]string, len(entries))
	for i, e := range entries {
		result[i], _ = e[key].(string)
	}
	return result
}

// tokenOf is the token of the token sign-in for password and salt.
func tokenOf(password, salt string) string {
	sum := md5.Sum([]byte(password + salt))
	return hex.EncodeToString(sum[:])
}
