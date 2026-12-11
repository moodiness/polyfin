package jellyfin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/serverstats"
	"github.com/moodiness/polyfin/internal/tasks"
)

// Server events: GET /api/sse/events streams to administrators' tools, as
// server-sent events, what happens on the server, in the format of the
// Media Server SSE plugin for Jellyfin, which Tracearr reads: Tracearr
// finds the stream at the plugin's address, and leaves polling for it,
// without a plugin to install. Each event is named, its data one line of
// JSON whose unknown fields are left out:
//
//   - hello, first, with Polyfin's version and "jellyfin" as the server;
//   - ping, every serverEventPing;
//   - playing, progress, paused and stopped, from the apps' playback
//     reports (see publishPlayback);
//   - session.start and session.end, as devices sign in or come back
//     online, and are signed out;
//   - server.stats, every serverStatsEvery while a stream is open;
//   - task.started and task.completed, from the scheduled tasks;
//   - library.item.added, from the scans of local folders;
//   - download.transcoded, from the converted downloads.
//
// The stream holds every user's playback: an administrator's token or an
// API key opens it. Each stream keeps serverEventBuffer events waiting at
// most; one that falls further behind is closed, for its client to open
// it again and read the server's state anew.

// serverEventsPath is the stream's address, the plugin's.
const serverEventsPath = "/api/sse/events"

const (
	// serverEventBuffer is how many events a stream keeps waiting, as
	// the plugin's.
	serverEventBuffer = 512
	// serverEventPing is how often a stream is pinged, as the plugin's:
	// Tracearr opens it again after 90 seconds without an event.
	serverEventPing = 30 * time.Second
	// serverStatsEvery is how often the server's load is sampled while a
	// stream is open, as the plugin's.
	serverStatsEvery = 6 * time.Second
	// serverEventWriteWait bounds each write to a stream, whose client
	// may stop reading without closing it.
	serverEventWriteWait = time.Minute
)

// serverEvent is an event's data, in the plugin's fields and order; the
// fields left empty are left out.
type serverEvent struct {
	SessionID                string   `json:"sessionId,omitempty"`
	ItemID                   string   `json:"itemId,omitempty"`
	UserID                   string   `json:"userId,omitempty"`
	State                    string   `json:"state,omitempty"`
	PositionTicks            *int64   `json:"positionTicks,omitempty"`
	PlayedToCompletion       *bool    `json:"playedToCompletion,omitempty"`
	Version                  string   `json:"version,omitempty"`
	Server                   string   `json:"server,omitempty"`
	TaskID                   string   `json:"taskId,omitempty"`
	TaskName                 string   `json:"taskName,omitempty"`
	TaskCategory             string   `json:"taskCategory,omitempty"`
	At                       *int64   `json:"at,omitempty"`
	HostCPUUtilization       *float64 `json:"hostCpuUtilization,omitempty"`
	ProcessCPUUtilization    *float64 `json:"processCpuUtilization,omitempty"`
	HostMemoryUtilization    *float64 `json:"hostMemoryUtilization,omitempty"`
	ProcessMemoryUtilization *float64 `json:"processMemoryUtilization,omitempty"`
	DeviceID                 string   `json:"deviceId,omitempty"`
	Phase                    string   `json:"phase,omitempty"`
	Bitrate                  *int64   `json:"bitrate,omitempty"`
	Width                    *int     `json:"width,omitempty"`
	Height                   *int     `json:"height,omitempty"`
	VideoCodec               string   `json:"videoCodec,omitempty"`
	AudioCodec               string   `json:"audioCodec,omitempty"`
	Container                string   `json:"container,omitempty"`
	BytesTranscoded          *int64   `json:"bytesTranscoded,omitempty"`
}

// serverEventFrame is the event name carrying data, as a stream sends it.
func serverEventFrame(name string, data serverEvent) []byte {
	encoded, _ := json.Marshal(data)
	frame := make([]byte, 0, len(name)+len(encoded)+16)
	frame = append(frame, "event: "...)
	frame = append(frame, name...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, encoded...)
	return append(frame, "\n\n"...)
}

// statsSampler measures the server's load (see serverstats.Sampler).
type statsSampler interface {
	Sample() (serverstats.Sample, bool)
}

// serverEvents are the streams open, which every event is sent to.
type serverEvents struct {
	// ping and statsEvery are serverEventPing and serverStatsEvery, which
	// tests shorten; sampler makes the sampler of each run of the stats,
	// and now tells the time their samples are dated with.
	ping, statsEvery time.Duration
	sampler          func() statsSampler
	now              func() time.Time
	logger           *slog.Logger

	mu      sync.Mutex
	streams map[*eventStream]struct{}
	// done is closed once the server stops: the streams end.
	done   chan struct{}
	closed bool
	// stopStats ends the stats' run while a stream is open, and
	// statsEnded is closed once it returned.
	stopStats  chan struct{}
	statsEnded chan struct{}
}

// eventStream is a stream open: the events waiting, and fellBehind,
// closed once it was dropped for falling behind.
type eventStream struct {
	events     chan []byte
	fellBehind chan struct{}
}

func newServerEvents(now func() time.Time, logger *slog.Logger) *serverEvents {
	return &serverEvents{ping: serverEventPing, statsEvery: serverStatsEvery,
		sampler: func() statsSampler { return serverstats.New() }, now: now, logger: logger,
		streams: map[*eventStream]struct{}{}, done: make(chan struct{})}
}

// listened reports whether a stream is open, for the events that take
// work to describe.
func (e *serverEvents) listened() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.streams) > 0
}

// open opens a stream; false once the server stops. The first stream
// starts the stats.
func (e *serverEvents) open() (*eventStream, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, false
	}
	stream := &eventStream{events: make(chan []byte, serverEventBuffer), fellBehind: make(chan struct{})}
	e.streams[stream] = struct{}{}
	if len(e.streams) == 1 {
		e.stopStats, e.statsEnded = make(chan struct{}), make(chan struct{})
		go e.sampleStats(e.sampler(), e.stopStats, e.statsEnded)
	}
	return stream, true
}

// leave forgets a stream that ended, unless it was already.
func (e *serverEvents) leave(stream *eventStream) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, open := e.streams[stream]; open {
		e.forget(stream)
	}
}

// forget forgets stream, and stops the stats after the last one. e.mu is
// held.
func (e *serverEvents) forget(stream *eventStream) {
	delete(e.streams, stream)
	if len(e.streams) == 0 && e.stopStats != nil {
		close(e.stopStats)
		e.stopStats = nil
	}
}

// publish sends an event to every stream. A stream whose events waiting
// fill its buffer falls behind: it is dropped, and closed.
func (e *serverEvents) publish(name string, data serverEvent) {
	if !e.listened() {
		return
	}
	frame := serverEventFrame(name, data)
	e.mu.Lock()
	defer e.mu.Unlock()
	for stream := range e.streams {
		select {
		case stream.events <- frame:
		default:
			e.forget(stream)
			close(stream.fellBehind)
			e.logger.Warn("A client of the server events fell behind: its stream is closed, for it to connect again",
				"waiting", serverEventBuffer)
		}
	}
}

// close ends the streams as the server stops.
func (e *serverEvents) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	close(e.done)
	for stream := range e.streams {
		e.forget(stream)
	}
}

// sampleStats sends server.stats every statsEvery until stop is closed,
// from sampler's samples: its first only starts the count.
func (e *serverEvents) sampleStats(sampler statsSampler, stop <-chan struct{}, ended chan<- struct{}) {
	defer close(ended)
	ticker := time.NewTicker(e.statsEvery)
	defer ticker.Stop()
	sampler.Sample()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			sample, ok := sampler.Sample()
			if !ok {
				continue
			}
			e.publish("server.stats", serverEvent{At: new(e.now().Unix()), HostCPUUtilization: sample.HostCPU,
				ProcessCPUUtilization: sample.ProcessCPU, HostMemoryUtilization: sample.HostMemory, ProcessMemoryUtilization: sample.ProcessMemory})
		}
	}
}

// helloVersion is the version hello tells: Polyfin's release, in the
// dotted numbers Tracearr compares with the plugin's releases, else
// 0.0.0.0, as the plugin tells when it knows none.
func helloVersion(version string) string {
	version, _, _ = strings.Cut(strings.TrimPrefix(version, "v"), "+")
	version, _, _ = strings.Cut(version, "-")
	parts := strings.Split(version, ".")
	if len(parts) < 3 || len(parts) > 4 {
		return "0.0.0.0"
	}
	for _, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return "0.0.0.0"
		}
	}
	return version
}

// serverEventStream streams the server events (see serverEvents). The
// stream stays open until its client closes it, it falls behind, or the
// server stops, and is no request under way for the work that waits for
// the apps' requests to end (see appRequests).
func (h *Handler) serverEventStream(w http.ResponseWriter, r *http.Request) {
	h.requests.end()
	defer h.requests.begin()
	stream, ok := h.events.open()
	if !ok {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer h.events.leave(stream)
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	control := http.NewResponseController(w)
	send := func(frame []byte) bool {
		// Each write has its own time limit, which replaces the server's
		// for the whole answer.
		_ = control.SetWriteDeadline(time.Now().Add(serverEventWriteWait))
		if _, err := w.Write(frame); err != nil {
			return false
		}
		return control.Flush() == nil
	}
	if !send(serverEventFrame("hello", serverEvent{Version: helloVersion(h.PolyfinVersion), Server: "jellyfin"})) {
		return
	}
	ping := time.NewTicker(h.events.ping)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.events.done:
			return
		case <-stream.fellBehind:
			return
		case frame := <-stream.events:
			if !send(frame) {
				return
			}
		case <-ping.C:
			if !send(serverEventFrame("ping", serverEvent{})) {
				return
			}
		}
	}
}

// publishPlayback sends the event of a playback report of the caller of
// ctx, of item: playing as it starts, progress or paused as it goes on,
// stopped as it stops, with completed, whether the stop completed the
// item. The session is the device's, as /Sessions lists it, which an API
// key has not. Theme songs and videos, trailers and pre-rolls are left
// out, as the plugin leaves theme media out.
func (h *Handler) publishPlayback(c caller, event playbackEvent, state playback.PlayState, positionKnown bool, item library.Item, completed bool) {
	if !h.events.listened() || c.Device.ID == (accounts.ID{}) || item.Kind == library.KindThemeSong || item.Kind == library.KindPreroll ||
		item.Kind == library.KindExtra && (item.ExtraType == library.ExtraTrailer || item.ExtraType == library.ExtraThemeSong ||
			item.ExtraType == library.ExtraThemeVideo) {
		return
	}
	data := serverEvent{SessionID: c.Device.ID.String(), ItemID: item.ID.String(), UserID: c.User.ID.String()}
	if positionKnown {
		data.PositionTicks = new(int64(state.Position / 100))
	}
	name := ""
	switch {
	case event == playbackStarted:
		name, data.State = "playing", "playing"
	case event == playbackProgressed && state.Paused:
		name, data.State = "paused", "paused"
	case event == playbackProgressed:
		name, data.State = "progress", "playing"
	default:
		name, data.State, data.PlayedToCompletion = "stopped", "stopped", new(completed)
	}
	h.events.publish(name, data)
}

// sessionStarted sends session.start for a device signed in or back
// online.
func (h *Handler) sessionStarted(device accounts.Device) {
	h.events.publish("session.start", serverEvent{SessionID: device.ID.String(), UserID: device.UserID.String()})
}

// sessionsEnded sends session.end for each device signed out.
func (h *Handler) sessionsEnded(out accounts.SignOut) {
	for _, device := range out.Devices {
		h.events.publish("session.end", serverEvent{SessionID: device.ID.String(), UserID: device.UserID.String()})
	}
}

// taskStarted and taskEnded send task.started and task.completed for the
// runs of the scheduled tasks, named as /ScheduledTasks names them; the
// state is how the run ended, as the task's last result tells it.
func (h *Handler) taskStarted(run tasks.Started) {
	if !h.events.listened() {
		return
	}
	info := run.Describe(h.Accounts.Settings().Language)
	h.events.publish("task.started", serverEvent{TaskID: info.ID, TaskName: info.Name, TaskCategory: info.Category})
}

func (h *Handler) taskEnded(run tasks.Ended) {
	if !h.events.listened() {
		return
	}
	info := run.Describe(h.Accounts.Settings().Language)
	h.events.publish("task.completed", serverEvent{TaskID: info.ID, TaskName: info.Name, State: string(run.Status)})
}

// LocalTitlesAdded sends library.item.added for each of the movies and
// episodes a scan of a local folder or a network share found new (see
// localfiles.Service.UseAdded).
func (h *Handler) LocalTitlesAdded(items []accounts.ID) {
	for _, item := range items {
		h.events.publish("library.item.added", serverEvent{ItemID: item.String()})
	}
}

// publishDownload sends download.transcoded for a converted download of
// play, in the container of extension, as it starts and, with the bytes
// sent, as it ends. A download whose device is not known is left out:
// Tracearr matches the event with the device's session.
func (h *Handler) publishDownload(ctx context.Context, phase string, play *downloadPlay, remux playback.Remux, extension string, sent *int64) {
	if play.device == (accounts.ID{}) || !h.events.listened() {
		return
	}
	device, err := h.Accounts.Device(ctx, play.device)
	if err != nil {
		return
	}
	data := serverEvent{ItemID: play.item.String(), UserID: play.user.String(), DeviceID: device.DeviceID, Phase: phase,
		Container: strings.ToLower(extension), BytesTranscoded: sent}
	if video := remux.ConvertVideo; video != nil {
		data.VideoCodec, data.Width, data.Height, data.Bitrate = video.Codec, new(video.Width), new(video.Height), new(video.Bitrate)
		if audio := remux.ConvertAudio; audio != nil {
			*data.Bitrate += audio.Bitrate
		}
	}
	if audio := remux.ConvertAudio; audio != nil {
		data.AudioCodec = audio.Codec
	}
	h.events.publish("download.transcoded", data)
}
