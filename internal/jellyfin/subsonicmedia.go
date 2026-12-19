package jellyfin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/lyrics"
	"github.com/moodiness/polyfin/internal/mosaic"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/playlists"
	"github.com/moodiness/polyfin/internal/plays"
)

// A Subsonic app's songs play through Polyfin only: stream sends a song as
// it is, with byte ranges, or converted by Polyfin's audio conversion when
// the app asks for another format, a lower bitrate or a start further
// on, or when the song is above the user's bitrate limit. Each answer
// holds one of the user's playbacks at once for its app password, the
// app's device, as the media routes' answers hold theirs (see admitPlay),
// and ends within iptvRecheck once the password no longer opens it (see
// watchSubsonicLink).
//
// What the app plays is followed as the playbacks of Jellyfin apps are
// (see Options.Plays): the song the app reports as now playing (scrobble
// without submission), else the song it streams from its start, plays on
// its device, reported every subsonicReport, until it played its length,
// the app plays another, or it goes quiet for subsonicStale. While the app
// reports what it plays, a stream of another song is the next one read
// ahead, and changes nothing. A song played long enough by the listens'
// rule (see plays.Listened) is a listen of the user's, counted as the
// tracker counts it. An app's scrobble of a song as listened to, which
// it sends by the same rule, is trusted for what Polyfin did not see play
// long enough: a song played from the app's cache, offline, or read ahead
// while another was followed. It is kept once.

const (
	// subsonicReport is how often a playback is reported while it plays.
	subsonicReport = 10 * time.Second
	// subsonicStale ends a playback of a song of unknown length once its
	// app asked for nothing about it that long.
	subsonicStale = 10 * time.Minute
	// subsonicMargin is how short of the listens' rule a playback still
	// counts as the tracker's to decide: a scrobble trusts only those that
	// played clearly less.
	subsonicMargin = 5 * time.Second
	// subsonicDefaultBitrate is the bitrate a song is converted to when the
	// app names a format but no bitrate.
	subsonicDefaultBitrate = 192_000
)

// subsonicPlay is a song a Subsonic app plays, followed on the device of
// its app password.
type subsonicPlay struct {
	link      accounts.AppLink
	user      accounts.User
	app       string
	address   string
	song      library.Item
	version   accounts.ID
	method    string
	converted plays.Converted
	started   time.Time
	seen      time.Time
	// reported tells that the app reported the song as now playing;
	// submitted that it scrobbled it as listened to.
	reported, submitted bool
	// done ends the reports of the playback.
	done chan struct{}
}

// position is how far the play went at now: the time since it started, up
// to the song's length.
func (p *subsonicPlay) position(now time.Time) time.Duration {
	position := max(now.Sub(p.started), 0)
	if p.song.Runtime > 0 {
		position = min(position, p.song.Runtime)
	}
	return position
}

// subsonicEnded is the last song a device's playback ended on, and when
// it started; counted tells that it is a listen already, claimed that the
// app's scrobble of it came, after which a scrobble of it is a listen
// only once its time is past the song's.
type subsonicEnded struct {
	song    accounts.ID
	started time.Time
	counted bool
	claimed bool
}

// subsonicPlays are the songs Subsonic apps play, by app password.
type subsonicPlays struct {
	mu      sync.Mutex
	playing map[accounts.ID]*subsonicPlay
	ended   map[accounts.ID]subsonicEnded
}

func newSubsonicPlays() *subsonicPlays {
	return &subsonicPlays{playing: map[accounts.ID]*subsonicPlay{}, ended: map[accounts.ID]subsonicEnded{}}
}

// all returns copies of the playbacks under way.
func (s *subsonicPlays) all() []subsonicPlay {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := make([]subsonicPlay, 0, len(s.playing))
	for _, p := range s.playing {
		all = append(all, *p)
	}
	return all
}

// ofUser lists the app passwords whose apps play a song of user's, but
// except.
func (s *subsonicPlays) ofUser(user, except accounts.ID) []accounts.ID {
	s.mu.Lock()
	defer s.mu.Unlock()
	var links []accounts.ID
	for link, p := range s.playing {
		if p.user.ID == user && link != except {
			links = append(links, link)
		}
	}
	return links
}

// reportSubsonic tells the playbacks Polyfin follows of p, at position.
func (h *Handler) reportSubsonic(p *subsonicPlay, kind int, position time.Duration) {
	if h.Plays == nil {
		return
	}
	h.Plays.Report(plays.Report{Kind: kind, Device: p.link.ID, DeviceID: "subsonic-" + p.link.ID.String(), User: p.user.ID,
		UserName: p.user.Name, App: p.app, DeviceName: p.link.Name, Title: playedTitle(p.song), Position: position, PositionKnown: true,
		Method: p.method, Converted: p.converted, Sent: h.sentSoFar(p.link.ID.String())})
}

// beginSubsonic makes song what the app of c plays, unless it plays it
// already. reported tells that the app reports it as now playing; a
// stream (not reported) of another song than one the app reported is one
// read ahead, which changes nothing.
func (h *Handler) beginSubsonic(c *subsonicCall, song library.Item, version accounts.ID, method string, converted plays.Converted, reported bool) {
	now := h.now()
	h.subsonic.mu.Lock()
	current := h.subsonic.playing[c.link.ID]
	switch {
	case current != nil && current.song.ID == song.ID:
		current.seen = now
		current.reported = current.reported || reported
		if version != (accounts.ID{}) {
			current.version, current.method, current.converted = version, method, current.converted.Or(converted)
		}
		h.subsonic.mu.Unlock()
		return
	case current != nil && current.reported && !reported && now.Sub(current.seen) < subsonicStale:
		h.subsonic.mu.Unlock()
		return
	}
	play := &subsonicPlay{link: c.link, user: c.user, app: c.client, address: forwarded.Client(c.r), song: song, version: version,
		method: method, converted: converted, started: now, seen: now, reported: reported, done: make(chan struct{})}
	h.subsonic.playing[c.link.ID] = play
	var ended subsonicPlay
	trust := false
	if current != nil {
		trust, ended = h.endedSubsonic(current, now), *current
	}
	started := *play
	h.subsonic.mu.Unlock()
	if current != nil {
		h.endSubsonic(&ended, now, trust)
	}
	h.reportSubsonic(&started, plays.ReportStart, 0)
	go h.followSubsonic(play)
}

// followSubsonic reports p every subsonicReport while it plays, and ends it
// once it played its length, or, of unknown length, once its app went
// quiet for subsonicStale.
func (h *Handler) followSubsonic(p *subsonicPlay) {
	ticker := time.NewTicker(h.subsonicReport)
	defer ticker.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-ticker.C:
		}
		now := h.now()
		h.subsonic.mu.Lock()
		if h.subsonic.playing[p.link.ID] != p {
			h.subsonic.mu.Unlock()
			return
		}
		finished := p.song.Runtime > 0 && now.Sub(p.started) >= p.song.Runtime || p.song.Runtime <= 0 && now.Sub(p.seen) >= subsonicStale
		trust := false
		if finished {
			delete(h.subsonic.playing, p.link.ID)
			trust = h.endedSubsonic(p, now)
		}
		// Reported as it is now: the app's requests change it meanwhile.
		snapshot := *p
		h.subsonic.mu.Unlock()
		if finished {
			h.endSubsonic(&snapshot, now, trust)
			return
		}
		h.reportSubsonic(&snapshot, plays.ReportProgress, snapshot.position(now))
	}
}

// stopSubsonic ends what the app of link plays, if anything: its app
// password no longer opens the stream that played it.
func (h *Handler) stopSubsonic(link accounts.ID) {
	now := h.now()
	h.subsonic.mu.Lock()
	p := h.subsonic.playing[link]
	if p == nil {
		h.subsonic.mu.Unlock()
		return
	}
	delete(h.subsonic.playing, link)
	trust, ended := h.endedSubsonic(p, now), *p
	h.subsonic.mu.Unlock()
	h.endSubsonic(&ended, now, trust)
}

// endedSubsonic keeps p, which another song, its end or its app password
// took off its device at now, as the device's last ended song, under
// h.subsonic.mu, so that a scrobble of it finds it at once. It reports
// whether Polyfin trusts the app's scrobble of it: the tracker counts it
// by the listens' rule, else the app's scrobble counts.
func (h *Handler) endedSubsonic(p *subsonicPlay, now time.Time) bool {
	counted := listenedBy(p.song.Runtime, p.position(now)+subsonicMargin)
	h.subsonic.ended[p.link.ID] = subsonicEnded{song: p.song.ID, started: p.started, counted: counted || p.submitted, claimed: p.submitted}
	return p.submitted && !counted
}

// endSubsonic ends p, a copy of the playback endedSubsonic kept, at now:
// it reports the stop, and keeps the app's scrobble as a listen when
// trust.
func (h *Handler) endSubsonic(p *subsonicPlay, now time.Time, trust bool) {
	close(p.done)
	h.reportSubsonic(p, plays.ReportStop, p.position(now))
	if trust {
		h.trustListen(p.user, p.song, p.app, p.link.Name, p.started)
	}
}

// listenedBy reports whether a song of length that played for played is a
// listen by the rule.
func listenedBy(length, played time.Duration) bool {
	return plays.Listened(length, played)
}

// trustListen keeps a listen of song an app scrobbled, which Polyfin did
// not see play long enough: from started, for the song's length, as the
// app played it whole as far as Polyfin knows. A song of the listens'
// rule's shortest length or less is no listen, as for the tracker.
func (h *Handler) trustListen(user accounts.User, song library.Item, app, device string, started time.Time) {
	if h.History == nil || song.Runtime > 0 && song.Runtime <= plays.ShortestSong {
		return
	}
	played := song.Runtime
	if played <= 0 {
		played = plays.ListenAfter
	}
	t := playedTitle(song)
	l := plays.Listen{User: user.ID, Song: song.ID, Name: song.Name, AlbumID: t.AlbumID, Album: t.Album, Artists: t.Artists, App: app,
		Device: device, Started: started, Ended: started.Add(played), Played: played}
	ctx := context.Background()
	h.History.RecordListen(ctx, l)
	h.Listened(ctx, l)
}

// subsonicScrobble answers scrobble: each song (id), with when it played
// (time, in milliseconds), now playing, or listened to when submission is
// true, the default.
func (h *Handler) subsonicScrobble(c *subsonicCall) {
	ids := c.ids("id")
	if len(ids) == 0 {
		c.fail(ssMissing, "Required parameter is missing: id")
		return
	}
	submission := c.param("submission") != "false"
	items, err := h.Library.MusicItems(c.context(), c.user, ids)
	if err != nil {
		c.internalError(err)
		return
	}
	songs := map[accounts.ID]library.Item{}
	for _, item := range items {
		if item.Kind == library.KindTrack {
			songs[item.ID] = item
		}
	}
	times := c.form["time"]
	for i, id := range ids {
		song, ok := songs[id]
		if !ok {
			continue
		}
		at := h.now()
		if i < len(times) {
			if ms, err := strconv.ParseInt(times[i], 10, 64); err == nil && ms > 0 {
				at = time.UnixMilli(ms)
			}
		}
		if !submission {
			h.beginSubsonic(c, song, accounts.ID{}, "", plays.Converted{}, true)
			continue
		}
		h.submitSubsonic(c, song, at)
	}
	c.ok(&subsonicResponse{})
}

// submitSubsonic takes an app's scrobble of song as listened to, played
// from at: the playback of the song on the app's device counts it at its
// end, the tracker's or the app's; the first scrobble of the device's
// last ended song, counted already, counts nothing more, whatever its
// time, as an app playing from its cache sends it late; a later one counts
// nothing within the song's length and subsonicStale of its start; any
// other is trusted, as the app played it where Polyfin did not see it.
func (h *Handler) submitSubsonic(c *subsonicCall, song library.Item, at time.Time) {
	h.subsonic.mu.Lock()
	if current := h.subsonic.playing[c.link.ID]; current != nil && current.song.ID == song.ID {
		current.submitted = true
		h.subsonic.mu.Unlock()
		return
	}
	ended, known := h.subsonic.ended[c.link.ID]
	if known && ended.song == song.ID && ended.counted && !ended.claimed {
		ended.claimed = true
		h.subsonic.ended[c.link.ID] = ended
		h.subsonic.mu.Unlock()
		return
	}
	length := max(song.Runtime, plays.ShortestSong)
	same := known && ended.song == song.ID && at.Sub(ended.started).Abs() < length+subsonicStale
	if same && ended.counted {
		h.subsonic.mu.Unlock()
		return
	}
	h.subsonic.ended[c.link.ID] = subsonicEnded{song: song.ID, started: at, counted: true, claimed: true}
	h.subsonic.mu.Unlock()
	h.trustListen(c.user, song, c.client, c.link.Name, at)
}

// subsonicNowPlaying answers getNowPlaying: what the user's Subsonic apps
// play, and every user's for an administrator.
func (h *Handler) subsonicNowPlaying(c *subsonicCall) {
	now := h.now()
	var entries []ssNowPlayingEntry
	for _, p := range h.subsonic.all() {
		if p.user.ID != c.user.ID && !c.user.IsAdministrator {
			continue
		}
		data := c.data([]library.Item{p.song})
		entries = append(entries, ssNowPlayingEntry{ssChild: songChild(p.song, data[p.song.ID]), Username: p.user.Name,
			MinutesAgo: int(now.Sub(p.started) / time.Minute), PlayerID: subsonicFolderID(p.link.ID), PlayerName: p.link.Name})
	}
	c.ok(&subsonicResponse{NowPlaying: &ssNowPlaying{Entries: entries}})
}

// subsonicSessions describes the songs Subsonic apps play for the admin
// dashboard, each as the device of its app password.
func (h *Handler) subsonicSessions(ctx context.Context, plays []subsonicPlay) []LiveSession {
	sessions := make([]LiveSession, 0, len(plays))
	now := h.now()
	for _, p := range plays {
		device := accounts.Device{ID: p.link.ID, UserID: p.user.ID, LastActivityAt: p.seen,
			DeviceInfo: accounts.DeviceInfo{DeviceName: p.link.Name, Client: p.app, DeviceID: "subsonic-" + p.link.ID.String(), RemoteAddress: p.address}}
		session := LiveSession{User: p.user, Device: device,
			Playing: playback.NowPlaying{PlayState: playback.PlayState{Item: p.song.ID, MediaSourceID: p.version.String(),
				PlayMethod: dlnaPlayMethod(p.method), Position: p.position(now)}, User: p.user.ID, Started: p.started, CheckedIn: p.seen},
			Item: p.song, Found: true}
		if analysis, ok := h.Playback.Analyzed(ctx, p.version); ok {
			session.Source = &analysis
		}
		sessions = append(sessions, session)
	}
	return sessions
}

// subsonicFormats are the formats a song is converted to, by the name a
// Subsonic app asks for: the codec and the FFmpeg muxer, and the file
// extension and content type of the answer.
var subsonicFormats = map[string]struct{ codec, muxer, extension string }{
	"mp3":  {"mp3", "mp3", "mp3"},
	"opus": {"opus", "ogg", "opus"},
	"ogg":  {"vorbis", "ogg", "ogg"},
	"aac":  {"aac", "adts", "aac"},
	"m4a":  {"aac", "adts", "aac"},
	"flac": {"flac", "flac", "flac"},
}

// subsonicStream answers stream, and download (download): a song as it
// is, or converted (see the comment at the top of this file). A download
// is the file as it is, for a user who may download, and changes nothing
// of what the app plays.
func (h *Handler) subsonicStream(c *subsonicCall, download bool) {
	song, ok := c.music("id", library.KindTrack)
	if !ok {
		return
	}
	if download && !c.user.ContentDownloading {
		c.fail(ssUnauthorized, "User is not authorized for the given operation")
		return
	}
	ctx, cancel := context.WithCancel(playback.ForUser(c.context(), c.user.ID))
	defer cancel()
	versions, err := h.Library.Versions(ctx, c.user, song.ID)
	if err != nil || len(versions) == 0 {
		c.failure(errNotSubsonicMusic)
		return
	}
	version := versions[0]
	described, err := h.describeAudio(ctx, version, sentAudio)
	if err != nil {
		c.fail(ssGeneric, "The song cannot be read now")
		return
	}
	format := strings.ToLower(c.param("format"))
	asked := int64(c.number("maxBitRate", 0, 0, 1<<20)) * 1000
	offset := time.Duration(c.number("timeOffset", 0, 0, 1<<30)) * time.Second
	limit := int64(c.user.MaxBitrate)
	most := asked
	if limit > 0 && (most == 0 || limit < most) {
		most = limit
	}
	bitrate := described.source.Bitrate
	// Over the user's limit, a song plays only converted down to it.
	overLimit := overUserLimit(limit, bitrate)
	convert := overLimit
	if !download {
		_, named := subsonicFormats[format]
		convert = convert || named && format != described.source.Container || most > 0 && bitrate > most || offset > 0
	}
	if convert && !h.Accounts.Conversions(c.user).Audio {
		if overLimit {
			c.fail(ssUnauthorized, "The song is above the user's bitrate limit, and the user may not have songs converted")
			return
		}
		convert, offset = false, 0
	}
	counted := h.meteredDevice(c.w, c.r, c.link.ID)
	defer counted.release()
	if !h.admitPlay(counted, c.r, c.user, c.link.ID) {
		return
	}
	go h.watchSubsonicLink(ctx, cancel, c)
	method, converted := plays.DirectPlay, plays.Converted{}
	if convert {
		method, converted = plays.Conversion, plays.Converted{Audio: true}
	}
	if !download && c.r.Method != http.MethodHead {
		if firstBytesAsked(c.r) && offset == 0 {
			h.beginSubsonic(c, song, version.ID, method, converted, false)
		} else {
			h.touchSubsonic(c, song)
		}
	}
	if !convert {
		if !download {
			h.sendsTrack(c.link.ID, song.ID, nil, "")
		}
		delivery := playback.Delivery{Relay: true, ContentType: audioMimeTypes[described.source.Container]}
		if download {
			delivery.Attachment = song.Name + "." + cmpOr(described.source.Container, "audio")
		}
		if err := h.Playback.Serve(counted, c.r.WithContext(ctx), version, delivery); err != nil && ctx.Err() == nil {
			h.Logger.Warn("A song could not be served to a Subsonic app", "addon", version.AddonLog, "error", err)
		}
		return
	}
	target, ok := subsonicFormats[format]
	// FLAC takes no bitrate: under a limit, the song is converted to MP3.
	if !ok || target.codec == "flac" && most > 0 {
		target = subsonicFormats["mp3"]
	}
	rate := most
	if rate <= 0 {
		rate = subsonicDefaultBitrate
	}
	audio := &playback.AudioTarget{Codec: target.codec, Bitrate: max(rate, 32_000), Channels: 2}
	if target.codec == "flac" {
		audio.Bitrate = 0
	}
	audio.Downmix(described.source.Channels, described.source.ChannelLayout, h.Playback.Capabilities().Tuning)
	if !download {
		h.sendsTrack(c.link.ID, song.ID, audio, target.extension)
	}
	counted.Header().Set("Content-Type", audioMimeTypes[target.extension])
	if target.extension == "aac" {
		counted.Header().Set("Content-Type", "audio/aac")
	}
	counted.Header().Set("Cache-Control", "no-store")
	if c.r.Method == http.MethodHead {
		counted.WriteHeader(http.StatusOK)
		return
	}
	err = h.Playback.ConvertAudio(ctx, c.user.ID, version, audio, target.muxer, offset, stallBounded(counted))
	switch {
	case errors.Is(err, hls.ErrBusy):
		// Nothing was sent yet: the app may ask again later.
		h.Logger.Info("A song's conversion was refused: the server converts as many tracks as it may", "addon", version.AddonLog)
		c.fail(ssGeneric, "The server converts as many songs as it may; try again later")
	case err != nil && ctx.Err() == nil:
		h.Logger.Warn("A song could not be converted for a Subsonic app", "addon", version.AddonLog, "error", err)
	}
}

// watchSubsonicLink checks the app password of the stream c serves every
// iptvRecheck while ctx lasts, as watchIPTVLink checks an IPTV link, and
// ends the stream by cancel, and what its app plays, once the password no
// longer opens it: revoked or deleted with its user's permission or
// account, turned off, or refused by its user's hours or network. A check
// that fails otherwise lets it play on.
func (h *Handler) watchSubsonicLink(ctx context.Context, cancel context.CancelFunc, c *subsonicCall) {
	ticker := time.NewTicker(h.iptvRecheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		_, user, err := h.Accounts.AppLinkByID(ctx, accounts.AppLinkSubsonic, c.link.ID)
		if h.iptvRefusal(c.r, user, err) != 0 {
			cancel()
			h.stopSubsonic(c.link.ID)
			return
		}
	}
}

// firstBytesAsked reports whether r asks for a file from its start: with
// no range, or a range from its first byte.
func firstBytesAsked(r *http.Request) bool {
	ranges := r.Header.Get("Range")
	if ranges == "" {
		return true
	}
	spec, ok := strings.CutPrefix(ranges, "bytes=")
	return ok && strings.HasPrefix(strings.TrimSpace(spec), "0-")
}

// touchSubsonic notes that the app of c still plays song, which it seeks
// in.
func (h *Handler) touchSubsonic(c *subsonicCall, song library.Item) {
	h.subsonic.mu.Lock()
	defer h.subsonic.mu.Unlock()
	if current := h.subsonic.playing[c.link.ID]; current != nil && current.song.ID == song.ID {
		current.seen = h.now()
	}
}

// subsonicCoverArt answers getCoverArt: the artwork of a song, an album or
// an artist the user reaches, or of a playlist they see (see
// subsonicPlaylistCover), resized for size when asked as the Jellyfin API
// resizes for maxWidth and maxHeight.
func (h *Handler) subsonicCoverArt(c *subsonicCall) {
	if h.subsonicPlaylistCover(c) {
		return
	}
	item, ok := c.music("id", library.KindTrack, library.KindAlbum, library.KindArtist)
	if !ok {
		return
	}
	h.serveCoverArt(c, item.ID, "")
}

// subsonicPlaylistCover answers getCoverArt for a playlist of Polyfin's
// the user sees, whose cover is the playlist's own (see describePlaylist):
// the image they are shown of it through the Jellyfin API (see
// seenPlaylistImage); for a user shown the Playlists emblem, who gets no
// generated image, the artwork of its first song that shows one, its own
// or its album's. It reports whether id named such a playlist.
func (h *Handler) subsonicPlaylistCover(c *subsonicCall) bool {
	id, err := accounts.ParseID(c.param("id"))
	if err != nil {
		return false
	}
	p, err := h.Playlists.Get(c.context(), id)
	if errors.Is(err, playlists.ErrNotFound) || err == nil && (p.Watchlist || !p.Visible(c.user.ID)) {
		return false
	}
	if err != nil {
		c.internalError(err)
		return true
	}
	image, err := h.seenPlaylistImage(c.context(), c.user, p)
	if err != nil {
		c.internalError(err)
		return true
	}
	if image != library.EmblemImage(mosaic.EmblemPlaylists).URL() {
		h.serveCoverArt(c, p.ID, library.ImageTag(image))
		return true
	}
	found := map[accounts.ID]library.Item{}
	ids := make([]accounts.ID, len(p.Entries))
	for i, e := range p.Entries {
		ids[i] = e.Item
	}
	if err := h.songsOf(c, ids, found); err != nil {
		c.internalError(err)
		return true
	}
	songs, _ := playlistSongs(p, found)
	for _, song := range songs {
		switch {
		case song.Images.Primary != "":
			h.serveCoverArt(c, song.ID, "")
			return true
		case song.AlbumPoster != "":
			h.serveCoverArt(c, song.AlbumID, "")
			return true
		}
	}
	c.fail(ssNotFound, "The requested data was not found")
	return true
}

// serveCoverArt answers getCoverArt with the Primary image of item id, by
// its tag when tag is set, resized for size when asked.
func (h *Handler) serveCoverArt(c *subsonicCall, id accounts.ID, tag string) {
	image := c.r.Clone(c.context())
	query := url.Values{}
	if size := c.number("size", 0, 0, 4096); size > 0 {
		query.Set("maxWidth", strconv.Itoa(size))
		query.Set("maxHeight", strconv.Itoa(size))
	}
	image.URL = &url.URL{Path: c.r.URL.Path, RawQuery: query.Encode()}
	image.SetPathValue("itemId", id.String())
	image.SetPathValue("imageType", "Primary")
	image.SetPathValue("imageIndex", "")
	h.taggedArtwork(c.w, image, tag, false, true)
}

// subsonicLyrics answers getLyrics: the plain lyrics of the first song
// the user reaches of the artist and title asked for, found by a search of
// the title. A song without lyrics answers empty lyrics.
func (h *Handler) subsonicLyrics(c *subsonicCall) {
	artist, title := strings.TrimSpace(c.param("artist")), strings.TrimSpace(c.param("title"))
	answer := &ssLyrics{Artist: artist, Title: title}
	if title == "" {
		c.ok(&subsonicResponse{Lyrics: answer})
		return
	}
	found, err := h.Library.SearchMusic(c.context(), c.user, title, []library.Kind{library.KindTrack}, 20)
	if err == nil {
		found, err = h.musicOfUser(c, found)
	}
	if err != nil {
		c.internalError(err)
		return
	}
	for _, song := range found {
		if !strings.EqualFold(song.Name, title) || artist != "" && !strings.EqualFold(displayNames(song.Artists), artist) &&
			!strings.EqualFold(displayNames(song.AlbumArtists), artist) {
			continue
		}
		track, _ := lyricsTrack(song)
		words, ok, err := h.songLyrics(c.context(), c.user, song, track)
		if err != nil {
			c.internalError(err)
			return
		}
		if ok {
			answer.Artist, answer.Title = track.Artist, song.Name
			lines := make([]string, len(words.Lines))
			for i, line := range words.Lines {
				lines[i] = line.Text
			}
			answer.Value = strings.Join(lines, "\n")
		}
		break
	}
	c.ok(&subsonicResponse{Lyrics: answer})
}

// subsonicLyricsBySongID answers getLyricsBySongId (OpenSubsonic's
// songLyrics): a song's lyrics, synced line by line, in milliseconds, when
// they are. A song without lyrics lists none.
func (h *Handler) subsonicLyricsBySongID(c *subsonicCall) {
	song, ok := c.music("id", library.KindTrack)
	if !ok {
		return
	}
	track, _ := lyricsTrack(song)
	words, ok, err := h.songLyrics(c.context(), c.user, song, track)
	if err != nil {
		c.failure(err)
		return
	}
	list := &ssLyricsList{StructuredLyrics: []ssStructuredLyrics{}}
	if ok {
		structured := ssStructuredLyrics{Lang: "xxx", Synced: words.Synced, DisplayArtist: track.Artist, DisplayTitle: song.Name,
			Lines: subsonicLines(words)}
		list.StructuredLyrics = append(list.StructuredLyrics, structured)
	}
	c.ok(&subsonicResponse{LyricsList: list})
}

// subsonicLines are lyrics' lines, with their starts in milliseconds when
// they are synced.
func subsonicLines(words lyrics.Lyrics) []ssLine {
	lines := make([]ssLine, len(words.Lines))
	for i, line := range words.Lines {
		lines[i].Value = line.Text
		if words.Synced {
			lines[i].Start = new(line.Start.Milliseconds())
		}
	}
	return lines
}
