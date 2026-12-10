package jellyfin

import (
	"cmp"
	"context"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/cache"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Among the addon subtitles of a language, Polyfin marks the one that
// fits the version played best (see bestTimed). To have several to
// compare, it reads, in the background, the first of them in the user's
// subtitle language, and syncs and measures them against the version's
// speech once it is known (see playback.Service.SyncSubtitle).
const (
	// rankedPerLanguage is how many addon subtitles of a language are
	// read for a version to be measured: subtitle addons list many per
	// language, those given for the file first, and each is a request to
	// an addon. Those read otherwise, as the app shows them, are measured
	// all the same.
	rankedPerLanguage = 5
	// rankQueue bounds the versions whose subtitles wait to be measured,
	// one subtitle at a time; a version dropped is queued again by its
	// next PlaybackInfo.
	rankQueue = 8
	// rankTime bounds the measures of a version's subtitles.
	rankTime = 10 * time.Minute
)

// rankJob is the addon subtitles of a version to read and measure.
type rankJob struct {
	version accounts.ID
	files   []library.ExternalSubtitle
}

// subtitleRanking is the versions whose subtitles wait to be measured:
// jobs, one at a time, and waiting, those of versions whose speech is not
// known yet, run once it is found (see playback.Service.OnSpeechFound).
// The worker measures on ctx, which Close ends, and done tells when it
// stopped; no job is queued once closed.
type subtitleRanking struct {
	mu      sync.Mutex
	jobs    []rankJob
	running bool
	closed  bool
	waiting *cache.Cache[accounts.ID, rankJob]
	ctx     context.Context
	cancel  context.CancelFunc
	done    sync.WaitGroup
}

func newSubtitleRanking() *subtitleRanking {
	ctx, cancel := context.WithCancel(stremio.InBackground(context.Background()))
	return &subtitleRanking{waiting: cache.New[accounts.ID, rankJob](200, time.Hour), ctx: ctx, cancel: cancel}
}

// Close stops measuring subtitles: the queue is dropped, the measure under
// way ends, and Close returns once the worker stopped, before the
// services it reads close.
func (h *Handler) Close() {
	r := h.ranking
	r.mu.Lock()
	r.closed, r.jobs = true, nil
	r.mu.Unlock()
	r.cancel()
	r.done.Wait()
}

// rankSubtitles has the addon subtitles in language of a version of a
// title of kind measured in the background (see toMeasure), when the
// settings sync them: at once when the version's speech is known, else
// once it is found. An empty language is the server's. Only the versions
// whose speech is looked for are ranked, as playback.Service.FindSpeech
// and findSpeech choose them: those of movies and episodes, but for a
// torrent's, one that holds its source's connection and one that is not
// one file.
func (h *Handler) rankSubtitles(ctx context.Context, kind library.Kind, version library.Version, files versionSubtitles, language string) {
	settings := h.Accounts.Settings()
	if !settings.SyncAddonSubtitles || kind != library.KindMovie && kind != library.KindEpisode || version.Torrent != nil ||
		version.HoldsConnection || h.Playback.ReadsInput(version) || len(files.front)+len(files.later) == 0 {
		return
	}
	job := rankJob{version: version.ID, files: toMeasure(files, cmp.Or(language, settings.Language), h.Playback.SubtitleSyncs(ctx, version.ID))}
	if len(job.files) == 0 {
		return
	}
	// Waiting first: a speech found as it is checked then finds the job.
	h.ranking.waiting.Put(version.ID, job)
	if _, known := h.Playback.Speech(ctx, version.ID); !known {
		return
	}
	h.ranking.waiting.Delete(version.ID)
	h.queueRanking(job)
}

// speechFound queues the measures waiting for the speech of version.
func (h *Handler) speechFound(version accounts.ID) {
	if job, ok := h.ranking.waiting.Get(version); ok {
		h.ranking.waiting.Delete(version)
		h.queueRanking(job)
	}
}

// toMeasure are the addon subtitles of files in language not measured
// yet against their version among the first rankedPerLanguage of them, in
// the order the version lists them, but for those listed with its stream,
// made for its file, which come first; the title's follow, those the
// addons gave for the file first (see playableToPlay).
func toMeasure(files versionSubtitles, language string, syncs map[accounts.ID]playback.SubtitleSync) []library.ExternalSubtitle {
	var chosen []library.ExternalSubtitle
	seen := 0
	for _, list := range [...][]library.ExternalSubtitle{files.front[files.titles:], files.front[:files.titles], files.later} {
		for _, file := range list {
			if !addonSubtitle(file) || !localization.SameLanguage(file.Language, language) {
				continue
			}
			if seen == rankedPerLanguage {
				return chosen
			}
			seen++
			if kept, ok := syncs[file.ID]; !ok || !kept.Measured {
				chosen = append(chosen, file)
			}
		}
	}
	return chosen
}

// queueRanking queues a job, in place of the one of its version waiting,
// unless the queue is full or closed.
func (h *Handler) queueRanking(job rankJob) {
	r := h.ranking
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	if i := slices.IndexFunc(r.jobs, func(queued rankJob) bool { return queued.version == job.version }); i >= 0 {
		r.jobs[i] = job
		return
	}
	if len(r.jobs) == rankQueue {
		return
	}
	r.jobs = append(r.jobs, job)
	if !r.running {
		r.running = true
		r.done.Add(1)
		go h.rankQueued()
	}
}

// rankQueued runs the jobs queued, one at a time, until none is left.
func (h *Handler) rankQueued() {
	r := h.ranking
	defer r.done.Done()
	for {
		r.mu.Lock()
		if len(r.jobs) == 0 {
			r.running = false
			r.mu.Unlock()
			return
		}
		job := r.jobs[0]
		r.jobs = r.jobs[1:]
		r.mu.Unlock()
		h.rank(job)
	}
}

// rank reads and measures the subtitles of a job, one at a time, while
// the settings sync them and until Close. Each is read as apps' requests
// read it, kept with the texts read lately; one that cannot be read is
// skipped. A panic is logged with its stack, and the queue goes on.
func (h *Handler) rank(job rankJob) {
	ctx, cancel := context.WithTimeout(h.ranking.ctx, rankTime)
	defer cancel()
	defer func() {
		if cause := recover(); cause != nil {
			h.Logger.Error("Measuring the subtitles of a version ended on a panic", "panic", fmt.Sprint(cause), "stack", string(debug.Stack()))
		}
	}()
	for _, file := range job.files {
		if !h.Accounts.Settings().SyncAddonSubtitles || ctx.Err() != nil {
			return
		}
		if text, err := h.subtitleFile(ctx, file); err == nil && ctx.Err() == nil {
			h.Playback.SyncSubtitle(ctx, job.version, file.ID, text.cues)
		}
	}
}
