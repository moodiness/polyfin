package hls

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The heights Automatic caps HDR tone mapped on the processor at: 1080p
// when a sample converted fast enough (see timeToneMapping),
// else 720p, which a processor keeps up with: the conversion to linear
// light and back costs about four times the encoding at 1080p.
const (
	LowToneMappedHeight  = 720
	HighToneMappedHeight = 1080
)

// fastToneMapping is how many times real time the sample must convert at
// for HighToneMappedHeight: room for the source's own decoding, and for
// a busier server than when timed.
const fastToneMapping = 1.5

// ToneMappedHeight is the height Automatic caps HDR tone mapped on the
// processor at: HighToneMappedHeight once the timings found the processor
// fast enough (the best recent one, see UseTimings), LowToneMappedHeight
// before, when they fail, and when the processor is too slow.
func (m *Manager) ToneMappedHeight() int {
	if height := m.toneMappedHeight.Load(); height > 0 {
		return int(height)
	}
	return LowToneMappedHeight
}

// ToneMappingTimed reports whether the processor's HDR tone mapping was
// timed, now or in a timing kept, failed ones included: ToneMappedHeight
// is then what a timing chose, not the height used until the first.
func (m *Manager) ToneMappingTimed() bool {
	return m.toneMappedHeight.Load() > 0
}

// UseNewServer tells that no administrator exists yet, so no library:
// with no timing kept, the processor's HDR tone mapping is then timed
// once the server is quiet rather than at startup (see
// timeToneMappingLater). It is called before SelectHardware.
func (m *Manager) UseNewServer(isNew bool) {
	m.newServer.Store(isNew)
}

// timeToneMappingLater times HDR tone mapped on the processor in the
// background, once the GPU's chains are timed (see measureLater), keeps
// how fast it converted, as settleProcessor makes it, and the height that
// gives, and logs where HDR is then tone mapped (see HDRPath). A timing
// made while the server was busy is made again later. With a timing of
// the processor kept from the last 7 days for this GPU, FFmpeg build and
// processor, failed ones included, it times nothing: the best applies,
// and the scheduled timings made when quiet keep it fresh (see Retime).
// On a new server (see UseNewServer), with no timing kept, it times once
// the server is quiet rather than at startup (see
// timeProcessorWhenQuiet). On another start with no timing kept, it
// times once the server has been quiet for a minute, within 30 minutes,
// the timing of the FFmpeg build used before applying until then (see
// timeProcessorAfterRestart). Close stops it.
func (m *Manager) timeToneMappingLater() {
	ctx, cancel := context.WithCancel(context.Background())
	m.measuring.Add(1)
	go func() {
		defer m.measuring.Done()
		defer cancel()
		go func() {
			select {
			case <-m.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		m.timingGPU.Wait()
		if ctx.Err() != nil {
			return
		}
		busy, later, restart, began := false, false, false, int64(0)
		if m.HasFilters("zscale", "tonemap") {
			m.retime.run.Lock()
			hw := m.Hardware()
			if speed, kept := m.keptProcessorSpeed(hw); kept {
				m.setProcessorSpeed(speed)
				m.logger.Info("The processor's HDR tone mapping is not timed at startup: its best timing of the last 7 days applies",
					"speed", speedText(speed), "height", m.ToneMappedHeight())
			} else if m.newServer.Load() {
				later, began = true, m.retime.now().UnixNano()
				m.logger.Info("The processor's HDR tone mapping is timed once the server is quiet: this is a new server",
					"height", m.ToneMappedHeight())
			} else if m.timings.on() {
				later, restart, began = true, true, m.retime.now().UnixNano()
				if speed, kept := m.lastBuildProcessorSpeed(hw); kept {
					m.setProcessorSpeed(speed)
					m.logger.Info("The processor's HDR tone mapping is timed once the server is quiet for a minute: the timing of the FFmpeg build used before applies until then",
						"speed", speedText(speed), "height", m.ToneMappedHeight())
				} else {
					m.logger.Info("The processor's HDR tone mapping is timed once the server is quiet for a minute: no timing of the last 7 days is kept",
						"height", m.ToneMappedHeight())
				}
			} else if _, speed, timed := m.timeToneMapping(ctx, hw); timed && ctx.Err() == nil {
				speed, busy = m.settleProcessor(hw, speed, false)
				m.setProcessorSpeed(speed)
			}
			m.retime.run.Unlock()
		}
		m.processorTimed.Store(true)
		m.logHDRPath()
		if busy {
			m.retryLater()
		}
		switch {
		case restart:
			m.timeProcessorAfterRestart(ctx, began)
		case later:
			m.timeProcessorWhenQuiet(ctx, began)
		}
	}()
}

// timeProcessorWhenQuiet times the processor's HDR tone mapping, as
// Retime does but without the GPU's chains, once Polyfin has done no work
// for quietFor since it started: a new server, with no library yet, is
// spared at startup a timing that keeps every processor busy for seconds
// and needs close to 1 GB of memory. Until it ends, Automatic caps HDR
// the processor tone maps at LowToneMappedHeight, which a processor
// keeps up with, and a GPU slower than real time keeps its HDR, up to
// that height (see HDRPath). A timing ending since began, when the wait
// started, as one an administrator started by hand, stands for it. It
// returns once timed, or ctx ended.
func (m *Manager) timeProcessorWhenQuiet(ctx context.Context, began int64) {
	timer := time.NewTimer(cmp.Or(m.retime.quiet, quietFor))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	_ = m.timeWhenQuiet(ctx, began, false, false)
}

// keptProcessorSpeed is the best speed the processor tone mapped HDR at
// on hw, nil for no GPU, among the timings kept of the last 7 days (see
// UseTimings), 0 when they all failed, and whether any is kept.
func (m *Manager) keptProcessorSpeed(hw *Hardware) (float64, bool) {
	if !m.timings.on() {
		return 0, false
	}
	best, _ := m.timings.best(m.logger, m.timingKey(hw), m.retime.now())
	speed, kept := best.Speeds[chainProcessor]
	return speed, kept
}

// lastBuildProcessorSpeed is the best speed the processor tone mapped HDR
// at on hw with the FFmpeg build last timed before this one (see
// lastBuild), and whether any is kept: until this build is timed, a
// guess better than LowToneMappedHeight. The processor's tone mapping is
// FFmpeg's zscale and tonemap filters and x264 or the GPU's encoder on
// the same processor and GPU, whose speed a new build rarely changes;
// the server converted at that height until it changed builds.
func (m *Manager) lastBuildProcessorSpeed(hw *Hardware) (float64, bool) {
	best, _ := m.timings.lastBuild(m.logger, m.timingKey(hw), m.retime.now())
	speed, kept := best.Speeds[chainProcessor]
	return speed, kept
}

// timeToneMapping converts a 4K HDR10 sample to 1080p with the processor's
// tone mapping, as conversions run on this server: decoded on hw when
// there is one, else in software, and encoded by hw's H.264 encoder, else
// by x264 at Polyfin's preset, with as many threads as the processors
// Polyfin may use (see timingThreads). Only that conversion is timed, not
// the sample's. It reports HighToneMappedHeight when the
// sample converted at fastToneMapping times real time or faster, else
// LowToneMappedHeight, with how many times real time it converted at, 0
// when it failed, and whether it timed at all; it logs what it timed, and
// why it failed.
func (m *Manager) timeToneMapping(ctx context.Context, hw *Hardware) (int, float64, bool) {
	encoding := VideoEncoding{Encoder: "libx264", Width: 1920, Height: 1080, ToneMap: true, ToneMapOnCPU: true}
	encoder := slices.Concat([]string{"-c:v", "libx264", "-preset", "veryfast"}, timingThreads())
	if hw != nil {
		if i := slices.IndexFunc(hw.Encoders, func(e string) bool { return strings.HasPrefix(e, "h264_") }); i >= 0 {
			encoding.Encoder, encoding.Hardware = hw.Encoders[i], hw
			encoder = []string{"-c:v", hw.Encoders[i]}
		}
	}
	if encoding.Hardware == nil && !slices.Contains(m.can.encoders, "libx264") {
		return LowToneMappedHeight, 0, false
	}
	dir, err := os.MkdirTemp(m.dir, "tone-mapping-")
	if err != nil {
		m.logger.Warn("The processor's HDR tone mapping could not be timed", "error", err)
		return LowToneMappedHeight, 0, false
	}
	defer os.RemoveAll(dir)
	sample := filepath.Join(dir, "hdr.mkv")
	took, err := time.Duration(0), m.makeHDRSample(ctx, hw, sample)
	if err == nil {
		took, err = m.timed(ctx, slices.Concat(probeStart, encoding.inputs(), []string{"-i", sample, "-vf", encoding.filters()}, encoder,
			[]string{"-f", "null", "-"}))
	}
	height := LowToneMappedHeight
	if speedOf(took, err) >= fastToneMapping {
		height = HighToneMappedHeight
	}
	m.logTimed(ctx, "Timed the processor's HDR tone mapping", err, "encoder", encoding.Encoder, "speed", speed(took, err), "height", height)
	return height, speedOf(took, err), true
}

// errNoHDREncoder reports that neither the GPU nor FFmpeg encodes HEVC in
// 10 bits.
var errNoHDREncoder = errors.New("no encoder writes HEVC in 10 bits")

// makeHDRSample writes a sample of 4K HDR10 test pattern to path (see
// makeSample), HEVC in 10 bits as HDR files are, from hw's encoder, else
// from x265: a GPU that encodes HEVC may still refuse 10 bits.
func (m *Manager) makeHDRSample(ctx context.Context, hw *Hardware, path string) error {
	pattern := samplePattern
	var encodes [][]string
	i := -1
	if hw != nil {
		i = slices.IndexFunc(hw.Encoders, func(e string) bool { return strings.HasPrefix(e, "hevc_") })
	}
	if i >= 0 {
		if hw.Method == "vaapi" {
			encodes = append(encodes, slices.Concat(hw.devices(), pattern, []string{"-vf", "format=p010le," + hdrTags + ",hwupload", "-c:v", hw.Encoders[i], "-profile:v", "main10"}))
		} else {
			encodes = append(encodes, slices.Concat(pattern, []string{"-vf", "format=p010le," + hdrTags, "-c:v", hw.Encoders[i], "-profile:v", "main10"}))
		}
	}
	if slices.Contains(m.can.encoders, "libx265") {
		encodes = append(encodes, slices.Concat(pattern, []string{"-vf", "format=yuv420p10le," + hdrTags, "-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:" + lightSample}))
	}
	err := errNoHDREncoder
	for _, encode := range encodes {
		if err = m.makeSample(ctx, encode, path); err == nil || ctx.Err() != nil {
			break
		}
	}
	return err
}

// timingThreads bounds the threads of x264 in a timing to the processors
// Go may use, where they are fewer than the system has: in a container
// limited to 2 of 10 processors, x264 would size its threads, and its
// memory, for the 10. Elsewhere x264 picks its own, as in conversions.
func timingThreads() []string {
	if n := runtime.GOMAXPROCS(0); n < runtime.NumCPU() {
		return []string{"-threads", strconv.Itoa(n)}
	}
	return nil
}
