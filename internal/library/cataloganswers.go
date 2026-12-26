package library

import (
	"context"

	"github.com/moodiness/polyfin/internal/stremio"
)

// catalogAnswer is private to one check. For addons, re-read the current
// list when building the result so a refresh can still withdraw a file.
type catalogAnswer struct {
	index             int
	answered, nothing bool
	local             []stremio.Stream
}

func (s *Service) catalogAnswers(ctx context.Context, t target, serving []streamSource, torrents bool, preview func([]Version) bool) ([]Version, bool, error) {
	answers := make([]catalogAnswer, len(serving))
	var incoming chan catalogAnswer
	pending := 0
	for i, entry := range serving {
		if !own(entry.addon) {
			key := entry.key()
			if _, fresh, _ := listOf(s, s.streamLists, key); fresh {
				answers[i].answered = true
				continue
			}
			if retry, ok := s.failedLately.Get(key); ok && s.now().Before(retry) {
				continue
			}
			host := stremio.HostOf(entry.addon.ManifestURL)
			if _, waits := s.catalogWaitLeft(host); waits || s.pace.paused(host) {
				continue
			}
		}
		if incoming == nil {
			incoming = make(chan catalogAnswer, len(serving))
		}
		pending++
		go func() {
			reply := catalogAnswer{index: i}
			if own(entry.addon) {
				var err error
				reply.local, err = s.fetchStreams(ctx, entry.installed, entry.contentType, entry.id)
				reply.answered = err == nil
			} else {
				reply.answered, reply.nothing = s.checkStreamList(ctx, entry)
			}
			incoming <- reply
		}()
	}

	// Only a list the source still confirms can prove availability. A list
	// restored from disk or carried over during follow-ups is useful on a
	// title page, but cannot confirm that a file is still offered.
	build := func(partial bool) ([]Version, bool) {
		lists := make([][]stremio.Stream, len(serving))
		complete := true
		found := len(t.embedded) > 0
		for i, answer := range answers {
			switch {
			case !answer.answered:
				complete = false
			case answer.nothing:
				continue
			case own(serving[i].addon):
				lists[i] = answer.local
			default:
				l, fresh, kept := listOf(s, s.streamLists, serving[i].key())
				if !fresh {
					// Empty answers are remembered longer for background checks.
					if !kept || len(l.items) != 0 {
						complete = false
					}
					continue
				}
				lists[i] = l.items[:l.answer]
				if l.answer < len(l.items) {
					complete = false
				}
			}
			found = found || len(lists[i]) > 0
		}
		if !found {
			return nil, complete
		}
		return s.buildVersions(t, serving, lists, torrents, s.versionChoices(ctx), partial, nil), complete
	}

	// A page whose sources are all ready needs only the final pass. While
	// waiting, combine replies already in the queue before checking filters.
	changed := len(t.embedded) > 0 || len(serving) > pending
	for pending > 0 {
		if changed && preview != nil && len(incoming) == 0 && ctx.Err() == nil {
			if versions, _ := build(true); len(versions) > 0 && preview(versions) {
				preview = nil
			}
			changed = false
		}
		reply := <-incoming
		answers[reply.index] = reply
		changed = changed || reply.answered && !reply.nothing
		pending--
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	versions, complete := build(false)
	return versions, complete, ctx.Err()
}
