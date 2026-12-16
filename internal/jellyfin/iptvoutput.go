package jellyfin

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"hash"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/plays"
)

// Playlists for IPTV apps: a user gives an app an app link of kind
// accounts.AppLinkIPTV, whose token the addresses below hold, as M3U and
// XMLTV give an app no other way to sign in. The token opens these routes
// only, and every other route refuses it as any unknown token.
//
//	GET /iptv/{token}/playlist.m3u      the user's channels, as an M3U
//	                                    playlist;
//	GET /iptv/{token}/guide.xml         their programmes, as an XMLTV
//	                                    guide, gzipped when asked (see
//	                                    package server's compress);
//	GET /iptv/{token}/guide.xml.gz      the same guide, always gzipped;
//	GET /iptv/{token}/channels/{id}.ts  a channel's stream, as MPEG-TS.
//
// The channels are those the user's apps list, with their numbers, names,
// groups and logos, read from what Polyfin keeps: no addon is asked while
// the app waits (see library.Service.KeptChannels). The guide spans the
// days apps' guides span, and hides what parental control hides there.
// Both are written as they are encoded, the guide a few channels at a
// time, and answer 304 while nothing they list changed for the link.
//
// A channel's stream reaches the app through Polyfin only: an MPEG-TS
// stream from its shared feed, an HLS playlist or a DASH manifest copied
// into MPEG-TS by FFmpeg as it comes. Each stream counts as one of the
// user's playbacks at once, and its other limits apply: allowed hours,
// the local network, the quality group and the bitrate. While it plays,
// its link is checked again every iptvRecheck: a link revoked, deleted,
// turned off or refused by the user's hours or network ends it.

const (
	// iptvApp names the app of the streams of IPTV apps in sessions and
	// statistics.
	iptvApp = "IPTV app"
	// iptvGuideBatch is how many channels' programmes the guide reads at
	// once: it holds those only.
	iptvGuideBatch = 100
	// iptvFormat versions what the playlist and the guide write, so that
	// a change of it changes their ETags.
	iptvFormat = "1"
	// iptvRecheck is how often a stream's link is checked again while it
	// plays (see watchIPTVLink).
	iptvRecheck = 15 * time.Second
	// iptvGuidesAtOnce bounds the guides written at once. A guide holds
	// 45 to 65 MiB of heap and takes about 2 s of CPU while it is
	// written; apps fetch it every few hours, so one that waits for a
	// place loses little, while 4 at once bound the heap they take to
	// about 260 MiB and leave the other cores of a small server to
	// playback. The answers 304 take no place. A user's guides are
	// written one at a time, the next waiting before it takes a place:
	// the apps of one user, however slowly they read, hold one place
	// only, and leave the others to other users.
	iptvGuidesAtOnce = 4
)

// AppPlaylists serves the routes of the links for IPTV apps, under /iptv/. An
// address no route serves answers 404, logged nowhere: its path holds a
// token.
func (h *Handler) AppPlaylists() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /iptv/{token}/playlist.m3u", h.iptvPlaylist)
	mux.HandleFunc("GET /iptv/{token}/guide.xml", h.iptvGuide)
	mux.HandleFunc("GET /iptv/{token}/guide.xml.gz", h.iptvGuide)
	mux.HandleFunc("GET /iptv/{token}/channels/{file}", h.iptvStream)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Robots-Tag", "noindex, nofollow")
		header.Set("Referrer-Policy", "no-referrer")
		// A request builds the user's view of the library once.
		mux.ServeHTTP(w, r.WithContext(library.PerRequest(r.Context())))
	})
}

// openIPTVLink reads the link of the request's token, of kind, with its
// user as they are now, or answers the request. A token that is no link's
// of kind counts as a failure of its client, in a count of the app links'
// own, and is refused with 429 once the client is past its failures. A
// valid link counts nothing and is never refused for its client's
// failures. Text that is no token at all is refused without counting.
func (h *Handler) openIPTVLink(w http.ResponseWriter, r *http.Request, kind string) (accounts.AppLink, accounts.User, bool) {
	token := r.PathValue("token")
	if !accounts.WellFormedAppLinkToken(token) {
		w.WriteHeader(http.StatusUnauthorized)
		return accounts.AppLink{}, accounts.User{}, false
	}
	link, user, err := h.Accounts.AppLinkByToken(r.Context(), kind, token)
	switch status := h.iptvRefusal(r, user, err); {
	case status == http.StatusUnauthorized:
		if attempt, _ := h.AppLinks.Reserve(forwarded.Client(r)); attempt == nil {
			status = http.StatusTooManyRequests
		} else {
			attempt.Fail()
		}
		w.WriteHeader(status)
		return link, user, false
	case status != 0:
		w.WriteHeader(status)
		return link, user, false
	case err != nil:
		h.internalError(w, r, err)
		return link, user, false
	}
	return link, user, true
}

// iptvRefusal is the status refusing a request r of user, whose link
// AppLinkByToken read with err: 401 for no link, 403 for a link turned
// off or a user outside their hours or network; 0 when it opens or err
// is another error.
func (h *Handler) iptvRefusal(r *http.Request, user accounts.User, err error) int {
	switch {
	case errors.Is(err, accounts.ErrAppLinkUnknown):
		return http.StatusUnauthorized
	case errors.Is(err, accounts.ErrAppLinksOff):
		return http.StatusForbidden
	case err == nil && (h.outsideHours(user) || remoteRefused(r, user)):
		return http.StatusForbidden
	}
	return 0
}

// watchIPTVLink checks the link of the stream r serves every iptvRecheck
// while ctx lasts, and ends the stream by cancel once the link no longer
// opens it: revoked or deleted, turned off, or refused by its user's
// hours or network; for a channel's stream, live, once its user lost Live
// TV too. reopen reads the link again, with its user as they are now. A
// check that fails otherwise lets it play on.
func (h *Handler) watchIPTVLink(ctx context.Context, cancel context.CancelFunc, r *http.Request,
	reopen func(context.Context) (accounts.AppLink, accounts.User, error), live bool) {
	ticker := time.NewTicker(h.iptvRecheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		_, user, err := reopen(ctx)
		if h.iptvRefusal(r, user, err) != 0 || err == nil && live && !user.LiveTv {
			cancel()
			return
		}
	}
}

// reopenAppLink reads again the link of kind of the token of r.
func (h *Handler) reopenAppLink(r *http.Request, kind string) func(context.Context) (accounts.AppLink, accounts.User, error) {
	token := r.PathValue("token")
	return func(ctx context.Context) (accounts.AppLink, accounts.User, error) {
		return h.Accounts.AppLinkByToken(ctx, kind, token)
	}
}

// iptvAnswers keeps, for each link and answer, the ETag it was last
// given with and when that ETag was first given, its Last-Modified. A run
// of Polyfin starts with none: each answer is new once, and its ETags
// hold salt, which tells the runs apart.
type iptvAnswers struct {
	mu     sync.Mutex
	salt   [16]byte
	tagged map[string]iptvTagged
}

type iptvTagged struct {
	etag     string
	modified time.Time
}

func newIPTVAnswers() *iptvAnswers {
	a := &iptvAnswers{tagged: map[string]iptvTagged{}}
	_, _ = rand.Read(a.salt[:])
	return a
}

// maxIPTVAnswers bounds the answers remembered: past it, they are all
// forgotten, and each is new once more.
const maxIPTVAnswers = 10_000

// modified returns when the answer key was first given with etag,
// remembering now for an etag it was not last given with.
func (a *iptvAnswers) modified(key, etag string, now time.Time) time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	if tagged, ok := a.tagged[key]; ok && tagged.etag == etag {
		return tagged.modified
	}
	if len(a.tagged) >= maxIPTVAnswers {
		clear(a.tagged)
	}
	now = now.UTC().Truncate(time.Second)
	a.tagged[key] = iptvTagged{etag: etag, modified: now}
	return now
}

// newIPTVHash starts the ETag of an answer: the format, the run and the
// answer's name.
func (h *Handler) newIPTVHash(name string) hash.Hash {
	sum := sha256.New()
	writeHashed(sum, iptvFormat)
	sum.Write(h.iptvAnswers.salt[:])
	writeHashed(sum, name)
	return sum
}

// writeHashed writes text to sum with its length, so that texts written
// one after the other are told apart.
func writeHashed(sum hash.Hash, text string) {
	_ = binary.Write(sum, binary.BigEndian, uint64(len(text)))
	sum.Write([]byte(text))
}

// iptvTag is the strong ETag of sum.
func iptvTag(sum hash.Hash) string {
	return `"` + hex.EncodeToString(sum.Sum(nil)[:16]) + `"`
}

// iptvAnswerKey is the key of the answer name of link remembered under
// base: base, which the request's host sets, is kept as a short hash.
func iptvAnswerKey(link accounts.ID, name, base string) string {
	sum := sha256.Sum256([]byte(base))
	return link.String() + " " + name + " " + hex.EncodeToString(sum[:8])
}

// notModified sets the answer's validators, and answers 304 when the app
// holds the answer already: by its ETag, or the ETag package server's
// compress gives its gzipped variant, else by its date.
func (h *Handler) notModified(w http.ResponseWriter, r *http.Request, key, etag string) bool {
	modified := h.iptvAnswers.modified(key, etag, h.now())
	header := w.Header()
	header.Set("ETag", etag)
	header.Set("Last-Modified", modified.Format(http.TimeFormat))
	header.Set("Cache-Control", "private, no-cache")
	if match := r.Header.Values("If-None-Match"); len(match) > 0 {
		held, ok := hasETag(strings.Join(match, ","), etag)
		if !ok {
			return false
		}
		if held != etag {
			header.Set("ETag", held)
			header.Add("Vary", "Accept-Encoding")
		}
	} else if since, err := http.ParseTime(r.Header.Get("If-Modified-Since")); err != nil || modified.After(since) {
		return false
	}
	w.WriteHeader(http.StatusNotModified)
	return true
}

// hasETag reports whether the If-None-Match list holds etag or its
// gzipped variant, compared weakly, or is *, and returns the ETag held.
func hasETag(list, etag string) (string, bool) {
	gzipped := strings.TrimSuffix(etag, `"`) + `-gzip"`
	for candidate := range strings.SplitSeq(list, ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		switch candidate {
		case "*", etag:
			return etag, true
		case gzipped:
			return gzipped, true
		}
	}
	return "", false
}

// iptvChannelAddress is the address of a channel's stream for the link of
// token, under base.
func iptvChannelAddress(base, token string, channel accounts.ID) string {
	return base + "/iptv/" + token + "/channels/" + channel.String() + ".ts"
}

// iptvImage is Polyfin's address of an item's primary image, which apps
// load without credentials, as Jellyfin apps do; "" when it has none.
func iptvImage(base string, item library.Item) string {
	tag := library.ImageTag(item.Images.Primary)
	if tag == "" {
		return ""
	}
	return base + "/Items/" + item.ID.String() + "/Images/Primary?tag=" + tag
}

// m3uValue is text as an M3U attribute's value or a channel's name: on
// one line, without the double quotes that end a value.
func m3uValue(text string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n':
			return ' '
		case '"':
			return '\''
		}
		return r
	}, text)
}

// channelGroupName is the group a channel is listed in: its first genre,
// the category of an IPTV source's channel.
func channelGroupName(channel library.Item) string {
	if len(channel.Genres) > 0 {
		return channel.Genres[0]
	}
	return ""
}

// writePlaylist writes the M3U playlist of channels, whose guide is at
// guide, under base, each channel's stream at the address address gives.
func writePlaylist(out io.Writer, base, guide string, channels []library.Item, address func(library.Item) string) error {
	w := bufio.NewWriterSize(out, 32<<10)
	_, _ = io.WriteString(w, "#EXTM3U url-tvg=\""+guide+"\" x-tvg-url=\""+guide+"\"\n")
	for _, channel := range channels {
		name := m3uValue(channel.Name)
		_, _ = io.WriteString(w, `#EXTINF:-1 tvg-id="`+channel.ID.String()+`" tvg-chno="`+m3uValue(channel.Number)+`" tvg-name="`+name+`"`)
		if logo := iptvImage(base, channel); logo != "" {
			_, _ = io.WriteString(w, ` tvg-logo="`+logo+`"`)
		}
		if group := channelGroupName(channel); group != "" {
			_, _ = io.WriteString(w, ` group-title="`+m3uValue(group)+`"`)
		}
		_, _ = io.WriteString(w, ","+name+"\n"+address(channel)+"\n")
	}
	return w.Flush()
}

// iptvPlaylist answers the playlist of the link's user (see
// serveAppPlaylist).
func (h *Handler) iptvPlaylist(w http.ResponseWriter, r *http.Request) {
	link, user, ok := h.openIPTVLink(w, r, accounts.AppLinkIPTV)
	if !ok {
		return
	}
	channels, err := h.Library.KeptChannels(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	base, token := baseURL(r), r.PathValue("token")
	h.serveAppPlaylist(w, r, link, channels, base+"/iptv/"+token+"/guide.xml", func(channel library.Item) string {
		return iptvChannelAddress(base, token, channel.ID)
	})
}

// serveAppPlaylist answers the playlist of channels for link (see
// writePlaylist): written once into its ETag, then, unless the app holds
// it, again to the app.
func (h *Handler) serveAppPlaylist(w http.ResponseWriter, r *http.Request, link accounts.AppLink, channels []library.Item, guide string,
	address func(library.Item) string) {
	base := baseURL(r)
	sum := h.newIPTVHash("playlist")
	_ = writePlaylist(sum, base, guide, channels, address)
	if h.notModified(w, r, iptvAnswerKey(link.ID, "playlist", base), iptvTag(sum)) {
		return
	}
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_ = writePlaylist(w, base, guide, channels, address)
}

// guideSpan is the span of the guide given to apps at now: the days the
// apps' guide reads, from yesterday to guideDays ahead, in UTC.
func guideSpan(now time.Time) (time.Time, time.Time) {
	today := now.UTC().Truncate(24 * time.Hour)
	return today.AddDate(0, 0, -1), today.AddDate(0, 0, guideDays+1)
}

// iptvGuide answers the XMLTV guide of the link's user's channels (see
// serveGuide).
func (h *Handler) iptvGuide(w http.ResponseWriter, r *http.Request) {
	link, user, ok := h.openIPTVLink(w, r, accounts.AppLinkIPTV)
	if !ok {
		return
	}
	h.serveGuide(w, r, link, user, strings.HasSuffix(r.URL.Path, ".gz"))
}

// serveGuide answers the XMLTV guide of the user's channels for link,
// gzipped when asked. Its ETag sums up its channels and what their
// programmes depend on (see library.Service.GuideVersion), and the day,
// which moves its span.
func (h *Handler) serveGuide(w http.ResponseWriter, r *http.Request, link accounts.AppLink, user accounts.User, gzipped bool) {
	guide, err := h.Library.NewKeptGuide(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	channels := guide.Channels
	version, err := h.Library.GuideVersion(r.Context(), user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	base := baseURL(r)
	from, to := guideSpan(h.now())
	// gzipped is told apart in the ETag.
	sum := h.newIPTVHash("guide")
	writeHashed(sum, version)
	writeHashed(sum, from.Format(time.DateOnly))
	writeHashed(sum, strconv.FormatBool(gzipped))
	if err := writeGuideChannels(sum, base, channels); err != nil {
		h.internalError(w, r, err)
		return
	}
	if h.notModified(w, r, iptvAnswerKey(link.ID, "guide "+strconv.FormatBool(gzipped), base), iptvTag(sum)) {
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/xml; charset=utf-8")
	if gzipped {
		header.Set("Content-Type", "application/gzip")
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	release, err := h.iptvGuideUsers.take(r.Context(), user.ID)
	if err != nil {
		return
	}
	defer release()
	select {
	case h.iptvGuides <- struct{}{}:
		defer func() { <-h.iptvGuides }()
	case <-r.Context().Done():
		return
	}
	w.WriteHeader(http.StatusOK)
	out := io.Writer(w)
	if gzipped {
		compressed := gzip.NewWriter(w)
		defer compressed.Close()
		out = compressed
	}
	err = writeGuide(r.Context(), out, guide, base, from, to)
	if err != nil && r.Context().Err() == nil {
		h.Logger.Warn("A guide for an IPTV app could not be written whole", "error", err)
	}
}

// writeGuideChannels writes the guide's channel elements.
func writeGuideChannels(out io.Writer, base string, channels []library.Item) error {
	w := bufio.NewWriterSize(out, 32<<10)
	for _, channel := range channels {
		_, _ = io.WriteString(w, `<channel id="`+channel.ID.String()+`"><display-name>`)
		_ = xml.EscapeText(w, []byte(channel.Name))
		_, _ = io.WriteString(w, "</display-name><display-name>")
		_ = xml.EscapeText(w, []byte(channel.Number))
		_, _ = io.WriteString(w, "</display-name>")
		if logo := iptvImage(base, channel); logo != "" {
			_, _ = io.WriteString(w, `<icon src="`)
			_ = xml.EscapeText(w, []byte(logo))
			_, _ = io.WriteString(w, `"/>`)
		}
		_, _ = io.WriteString(w, "</channel>\n")
	}
	return w.Flush()
}

// xmltvTime is a time as XMLTV writes it.
func xmltvTime(t time.Time) string {
	return t.UTC().Format("20060102150405 -0700")
}

// writeGuide writes the XMLTV guide of g's channels over [from, to), the
// programmes of iptvGuideBatch channels at a time, each batch sent once
// written: only a batch's programmes are held at once.
func writeGuide(ctx context.Context, out io.Writer, g *library.KeptGuide, base string, from, to time.Time) error {
	channels := g.Channels
	w := bufio.NewWriterSize(out, 64<<10)
	_, _ = io.WriteString(w, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE tv SYSTEM \"xmltv.dtd\">\n"+
		"<tv generator-info-name=\"Polyfin\">\n")
	if err := writeGuideChannels(w, base, channels); err != nil {
		return err
	}
	ids := make([]accounts.ID, 0, iptvGuideBatch)
	for start := 0; start < len(channels); start += iptvGuideBatch {
		ids = ids[:0]
		for _, channel := range channels[start:min(start+iptvGuideBatch, len(channels))] {
			ids = append(ids, channel.ID)
		}
		programs, err := g.Programs(ctx, ids, from, to)
		if err != nil {
			return err
		}
		for _, program := range programs {
			writeProgramme(w, base, program)
		}
		if err := w.Flush(); err != nil {
			return err
		}
		if flusher, ok := out.(http.Flusher); ok {
			flusher.Flush()
		}
	}
	_, _ = io.WriteString(w, "</tv>\n")
	return w.Flush()
}

// writeProgramme writes a programme element, its children in the order
// of XMLTV's DTD.
func writeProgramme(w *bufio.Writer, base string, p library.Item) {
	if p.StartDate == nil || p.EndDate == nil || p.Channel == nil {
		return
	}
	element := func(name, text string) {
		if text == "" {
			return
		}
		_, _ = io.WriteString(w, "<"+name+">")
		_ = xml.EscapeText(w, []byte(text))
		_, _ = io.WriteString(w, "</"+name+">")
	}
	_, _ = io.WriteString(w, `<programme start="`+xmltvTime(*p.StartDate)+`" stop="`+xmltvTime(*p.EndDate)+`" channel="`+
		p.Channel.ID.String()+`">`)
	_, _ = io.WriteString(w, "<title>")
	_ = xml.EscapeText(w, []byte(p.Name))
	_, _ = io.WriteString(w, "</title>")
	element("sub-title", p.EpisodeTitle)
	element("desc", p.Overview)
	for _, genre := range p.Genres {
		element("category", genre)
	}
	if icon := iptvImage(base, p); icon != "" {
		_, _ = io.WriteString(w, `<icon src="`)
		_ = xml.EscapeText(w, []byte(icon))
		_, _ = io.WriteString(w, `"/>`)
	}
	if p.IndexNumber > 0 || p.ParentIndexNumber > 0 {
		season, episode := "", ""
		if p.ParentIndexNumber > 0 {
			season = strconv.Itoa(p.ParentIndexNumber - 1)
		}
		if p.IndexNumber > 0 {
			episode = strconv.Itoa(p.IndexNumber - 1)
		}
		_, _ = io.WriteString(w, `<episode-num system="xmltv_ns">`+season+"."+episode+".</episode-num>")
		var onscreen strings.Builder
		if p.ParentIndexNumber > 0 {
			onscreen.WriteString("S" + twoDigits(p.ParentIndexNumber))
		}
		if p.IndexNumber > 0 {
			onscreen.WriteString("E" + twoDigits(p.IndexNumber))
		}
		_, _ = io.WriteString(w, `<episode-num system="onscreen">`+onscreen.String()+"</episode-num>")
	}
	switch {
	case p.Repeat:
		_, _ = io.WriteString(w, "<previously-shown/>")
	case p.New:
		_, _ = io.WriteString(w, "<new/>")
	}
	if rating := p.ParentalRating(); rating != "" {
		_, _ = io.WriteString(w, "<rating><value>")
		_ = xml.EscapeText(w, []byte(rating))
		_, _ = io.WriteString(w, "</value></rating>")
	}
	_, _ = io.WriteString(w, "</programme>\n")
}

// twoDigits writes n with at least two digits.
func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// appOutput is one of Polyfin's outputs for apps that cannot sign in, by
// the kind of link that opens it: kind names it, app names the app of its
// streams in sessions and statistics.
type appOutput struct {
	kind, app string
}

// iptvOutput is the playlists' for IPTV apps; xtreamOutput the Xtream
// API's.
var (
	iptvOutput   = appOutput{kind: accounts.AppLinkIPTV, app: iptvApp}
	xtreamOutput = appOutput{kind: accounts.AppLinkXtream, app: xtreamApp}
)

// iptvStream serves a channel's stream to the IPTV app of the link (see
// appChannelStream).
func (h *Handler) iptvStream(w http.ResponseWriter, r *http.Request) {
	h.appChannelStream(w, r, iptvOutput)
}

// outputChannel returns the channel id of user that out plays: one of
// their channels for IPTV apps, one of their IPTV sources' for Stremio
// apps (see library.Service.AppChannel).
func (h *Handler) outputChannel(ctx context.Context, out appOutput, user accounts.User, id accounts.ID) (library.Item, error) {
	if out.kind == accounts.AppLinkStremio {
		if !user.LiveTv {
			return library.Item{}, library.ErrNotFound
		}
		return h.Library.AppChannel(ctx, user, id)
	}
	channel, err := h.Library.Item(ctx, user, id)
	if err == nil && channel.Kind != library.KindChannel {
		err = library.ErrNotFound
	}
	return channel, err
}

// appChannelStream serves a channel's stream to the app of the link of out
// (see streamChannel).
func (h *Handler) appChannelStream(w http.ResponseWriter, r *http.Request, out appOutput) {
	link, user, ok := h.openIPTVLink(w, r, out.kind)
	if !ok {
		return
	}
	raw, found := strings.CutSuffix(r.PathValue("file"), ".ts")
	id, err := accounts.ParseID(raw)
	if !found || err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	h.streamChannel(w, r, out, link, user, id, h.reopenAppLink(r, out.kind))
}

// streamChannel serves a channel's stream to the app of link, of out: the
// first of its streams that plays, tried as live playback tries them, as
// MPEG-TS, until the app leaves, the stream ends or the link no longer
// opens it, as reopen reads it again (see watchIPTVLink).
func (h *Handler) streamChannel(w http.ResponseWriter, r *http.Request, out appOutput, link accounts.AppLink, user accounts.User, id accounts.ID,
	reopen func(context.Context) (accounts.AppLink, accounts.User, error)) {
	ctx, cancel := context.WithCancel(playback.ForUser(r.Context(), user.ID))
	defer cancel()
	channel, err := h.outputChannel(ctx, out, user, id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "video/mp2t")
		w.WriteHeader(http.StatusOK)
		return
	}
	versions, err := h.Library.Versions(ctx, user, id)
	if err != nil || len(versions) == 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	// Each stream is a playback of its own: it holds a place among the
	// user's playbacks at once while it is sent, so that a link pasted
	// into several apps counts each of them.
	play := &iptvPlay{id: randomID(), session: out.kind + randomHex(8), out: out, link: link, user: user, channel: channel,
		address: forwarded.Client(r)}
	counted := h.meteredDevice(w, r, play.id)
	defer counted.release()
	if !h.admitPlay(counted, r, user, play.id) {
		return
	}
	go h.watchIPTVLink(ctx, cancel, r, reopen, true)
	r = r.WithContext(ctx)
	status := http.StatusBadGateway
	// above is the stream closest to the user's quality group above it,
	// or the first above their bitrate, converted down when no stream
	// within them plays. The streams within the quality group come first;
	// a linked channel's sources in order (see playback.Service.TuneOrder).
	var above *library.Version
	var aboveAnalysis media.Analysis
	candidates := slices.DeleteFunc(h.inGroup(ctx, user, h.Playback.TallestFirst(ctx, versions)), func(v library.Version) bool {
		return h.Playback.Failed(v.ID)
	})
	// The tune ends as the stream starts: the sources that failed before
	// it are held back while it plays, and those it goes on from later are
	// held back by the switch, not released at its end.
	tune := h.Playback.StartTune(candidates)
	defer tune.End()
	var switchedTo *library.Version
	failover := playback.Failover{Alternates: h.channelSources(user, channel),
		Switched: func(v library.Version) {
			switchedTo = &v
			h.Playback.NoteSwitch(play.session, v)
		}}
	for _, version := range h.Playback.TuneOrder(ctx, user.ID, candidates, h.Accounts.Settings().VersionAttempts) {
		analysis, err := h.Playback.AnalyzeLive(ctx, version)
		if err != nil {
			tune.Failed(version, err)
			continue
		}
		if !user.FitsGroup(videoHeight(analysis)) || overUserLimit(int64(user.MaxBitrate), analysis.Bitrate) {
			if above == nil {
				above, aboveAnalysis = &version, analysis
			}
			status = http.StatusForbidden
			continue
		}
		switchedTo = nil
		started := func() {
			// A stream whose first source did not open starts from the
			// one it went on from.
			played := version
			if switchedTo != nil {
				played = *switchedTo
			}
			tune.Played(played)
			tune.End()
		}
		sent, refused, err := h.sendIPTVStream(counted, r, play, version, plays.DirectStream, started, func(out io.Writer) error {
			if playback.Manifest(analysis) {
				return h.Playback.CopyLive(ctx, user.ID, version, play.session, out)
			}
			return h.Playback.ServeChannelOn(out.(http.ResponseWriter), r, version, true, failover)
		})
		if !sent && ctx.Err() == nil {
			tune.Failed(version, err)
		}
		if sent || ctx.Err() != nil {
			// A stream that ended is the playback's end: the app reads no
			// further ahead, and its place is given back at once.
			h.served.stopped(user.ID, play.id)
			return
		}
		if refused != 0 {
			status = refused
		}
	}
	if above != nil {
		if remux, ok := h.iptvConversion(user, play, *above, aboveAnalysis); ok {
			sent, refused, _ := h.sendIPTVStream(counted, r, play, *above, plays.Conversion, nil, func(out io.Writer) error {
				return h.Playback.ConvertLive(ctx, remux, out)
			})
			if sent || ctx.Err() != nil {
				h.served.stopped(user.ID, play.id)
				return
			}
			if refused != 0 {
				status = refused
			}
		}
	}
	if ctx.Err() == nil {
		counted.WriteHeader(status)
	}
}

// iptvConversion is the conversion of a stream above the user's quality
// group or bitrate down within them, as MPEG-TS, as the apps' live
// conversions make it (see conversionLimits): H.264, the audio of the
// variant read copied. ok is false when the user may not have video
// converted, or the server cannot convert it.
func (h *Handler) iptvConversion(user accounts.User, play *iptvPlay, version library.Version, analysis media.Analysis) (playback.Remux, bool) {
	if !h.Accounts.Conversions(user).Video {
		return playback.Remux{}, false
	}
	var limits playback.Limits
	limits.Group, limits.Server = h.Accounts.ConversionCaps(user)
	if most := int64(user.MaxBitrate); most > 0 {
		limits.Video, limits.Bitrate, limits.ByUser = most, most, true
	}
	streams := playback.MediaStreams(analysis, nil, h.Accounts.Settings().Language)
	i := slices.IndexFunc(streams, func(s playback.MediaStream) bool { return s.Type == "Video" })
	if i < 0 {
		return playback.Remux{}, false
	}
	conversion := playback.ConvertVideo("h264", limits, streams[i], h.Playback.Capabilities())
	if conversion == nil {
		return playback.Remux{}, false
	}
	audio := slices.IndexFunc(analysis.Streams, func(s media.Stream) bool { return s.Type == "audio" })
	if audio >= 0 {
		audio = playback.PlayedAudio(analysis, analysis.Streams[audio].Index)
	}
	return playback.Remux{Session: play.session, User: user.ID, Device: play.id.String(), Version: version, Audio: audio,
		Format: hls.TS, ConvertVideo: conversion, Channel: play.channel.Name}, true
}

// sendIPTVStream sends a version of the play's channel's stream, which
// send writes, and reports whether any of it went out, and send's error;
// refused is the status a refusal of the server's live encodings or
// conversions tells, 0 otherwise. method is how it reaches the app (see
// plays.Methods); started, when set, is called as the first bytes go
// out. While it is sent, the play is listed among the sessions; once its
// first bytes go out, it is reported every iptvReport, dlnaReport but in
// tests, as a DLNA device's channel is, and a version that sends nothing,
// which the next one follows, reports no playback.
func (h *Handler) sendIPTVStream(w http.ResponseWriter, r *http.Request, play *iptvPlay, version library.Version, method string,
	started func(), send func(out io.Writer) error) (sent bool, refused int, err error) {
	report := plays.Report{Kind: plays.ReportStart, Device: play.id, DeviceID: play.out.kind + "-" + play.link.ID.String(), User: play.user.ID,
		UserName: play.user.Name, App: play.out.app, DeviceName: play.link.Name, Title: playedTitle(play.channel), Method: method}
	if method == plays.Conversion {
		report.Converted = plays.Converted{Video: true}
	}
	began := h.now()
	var reporting atomic.Bool
	out := &firstBytes{w: w, onStart: func() {
		if h.Plays != nil {
			h.Plays.Report(report)
			reporting.Store(true)
		}
		if started != nil {
			started()
		}
	}}
	play.version, play.method, play.started = version.ID, method, began
	h.iptvPlays.add(play)
	defer h.iptvPlays.remove(play.id)
	// The progress reports end before the stop report: one after it would
	// start the playback again.
	done, reported := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(reported)
		ticker := time.NewTicker(h.iptvReport)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
			}
			at := h.now()
			h.iptvPlays.seen(play.id, at)
			if reporting.Load() {
				progress := report
				progress.Kind, progress.Position, progress.PositionKnown, progress.Sent = plays.ReportProgress, at.Sub(began), true,
					h.sentSoFar(play.id.String())
				h.Plays.Report(progress)
			}
		}
	}()
	err = send(out)
	close(done)
	<-reported
	if reporting.Load() {
		report.Kind, report.Position, report.PositionKnown, report.Sent = plays.ReportStop, h.now().Sub(began), true, h.sentSoFar(play.id.String())
		h.Plays.Report(report)
	}
	if err != nil && out.started && r.Context().Err() == nil {
		h.Logger.Warn("A channel's stream for an app stopped", "app", play.out.app, "addon", version.AddonLog, "error", err)
	}
	if errors.Is(err, hls.ErrBusy) {
		refused = http.StatusServiceUnavailable
	}
	return out.started, refused, err
}

// iptvPlay is a stream sent to an app of out: id is its playback, which
// meters it, session names its encoding.
type iptvPlay struct {
	id      accounts.ID
	session string
	out     appOutput
	link    accounts.AppLink
	user    accounts.User
	channel library.Item
	address string
	// version is the stream sent, method how (see plays.Methods); started
	// and lastSeen tell when it began and was last reported.
	version  accounts.ID
	method   string
	started  time.Time
	lastSeen time.Time
}

// iptvPlays are the streams sent to IPTV apps, by playback.
type iptvPlays struct {
	mu    sync.Mutex
	plays map[accounts.ID]iptvPlay
}

func newIPTVPlays() *iptvPlays { return &iptvPlays{plays: map[accounts.ID]iptvPlay{}} }

func (p *iptvPlays) add(play *iptvPlay) {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := *play
	kept.lastSeen = kept.started
	p.plays[play.id] = kept
}

func (p *iptvPlays) seen(id accounts.ID, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if play, ok := p.plays[id]; ok {
		play.lastSeen = at
		p.plays[id] = play
	}
}

func (p *iptvPlays) remove(id accounts.ID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.plays, id)
}

// all returns copies of the streams under way.
func (p *iptvPlays) all() []iptvPlay {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := make([]iptvPlay, 0, len(p.plays))
	for _, play := range p.plays {
		all = append(all, play)
	}
	return all
}

// iptvSessions describes the streams sent to IPTV and Stremio apps for the
// admin dashboard, each as the device of its link playing its channel.
func (h *Handler) iptvSessions(ctx context.Context, plays []iptvPlay, encodings map[string][]hls.Running) []LiveSession {
	sessions := make([]LiveSession, 0, len(plays))
	now := h.now()
	for _, play := range plays {
		device := accounts.Device{ID: play.id, UserID: play.user.ID, LastActivityAt: play.lastSeen,
			DeviceInfo: accounts.DeviceInfo{DeviceName: play.link.Name, Client: play.out.app, DeviceID: play.out.kind + "-" + play.link.ID.String(),
				RemoteAddress: play.address}}
		session := LiveSession{User: play.user, Device: device,
			Playing: playback.NowPlaying{PlayState: playback.PlayState{Item: play.channel.ID, MediaSourceID: play.version.String(),
				PlaySessionID: play.session, PlayMethod: dlnaPlayMethod(play.method), Position: now.Sub(play.started)}, User: play.user.ID,
				Started: play.started, CheckedIn: play.lastSeen},
			Item: play.channel, Found: true, Encodings: encodings[play.session]}
		version := play.version
		// The source a linked channel went on from (see ServeChannelOn).
		if switched, ok := h.Playback.SwitchedTo(play.session); ok {
			version, session.Switched = switched.ID, switchedName(switched, play.channel.Kind)
			session.version = version
		}
		if analysis, ok := h.Playback.Analyzed(ctx, version); ok {
			session.Source = &analysis
		}
		sessions = append(sessions, session)
	}
	return sessions
}

// firstBytes sends a stream's answer once its first bytes come, each
// write at once: before, an error status a server of the stream writes
// is kept from the app, which another stream may then serve.
type firstBytes struct {
	w       http.ResponseWriter
	header  http.Header
	status  int
	started bool
	// onStart, when set, is called as the first bytes go out.
	onStart func()
}

func (f *firstBytes) Header() http.Header {
	if f.header == nil {
		f.header = http.Header{}
	}
	return f.header
}

func (f *firstBytes) WriteHeader(status int) {
	if !f.started && f.status == 0 {
		f.status = status
	}
}

func (f *firstBytes) Write(p []byte) (int, error) {
	if !f.started {
		if f.status != 0 && f.status != http.StatusOK {
			return len(p), nil
		}
		f.started = true
		if f.onStart != nil {
			f.onStart()
		}
		header := f.w.Header()
		for name, values := range f.header {
			header[name] = values
		}
		header.Set("Content-Type", "video/mp2t")
		header.Set("Cache-Control", "no-store")
		f.w.WriteHeader(http.StatusOK)
	}
	n, err := f.w.Write(p)
	_ = http.NewResponseController(f.w).Flush()
	return n, err
}

// Flush sends what was written, once the answer started.
func (f *firstBytes) Flush() {
	if f.started {
		_ = http.NewResponseController(f.w).Flush()
	}
}
