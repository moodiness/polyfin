package library

import (
	"context"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// Item details answer with the versions Polyfin knows, without waiting for
// the addons whose streams it does not remember, or remembers stale: it
// asks them in the background (see VersionsNow), then asks them again a
// little later (see followUpList), and Pending tells how many it still
// asks, for a page to add their versions as they come. An addon that
// failed is not asked again in the background for a while (see
// failedFor), so that a page following the title does not have it asked
// at each of its reads.

const (
	// askedFor is how long the addons asked for a user's title are counted;
	// their requests end well before, within the client's timeout.
	askedFor = 5 * time.Minute
	// maxAsked bounds the titles counted at once.
	maxAsked = 2000
	// failedFor is how long an addon's failure to list a title's streams
	// is remembered: item details and the title's versions page list
	// what they know meanwhile, its stale list or nothing, without asking
	// it again. Playing, Ask addons again, Try again and a refresh still
	// ask it at once.
	failedFor = 3 * time.Minute
)

type askedKey struct {
	user, item accounts.ID
}

// asked holds the addons still asked for a user's title.
type asked struct {
	mu     sync.Mutex
	addons map[accounts.ID]bool
	// elapsed is the last background lookup for each addon on this
	// user's page. Follow-ups are separate from that initial lookup.
	elapsed   map[accounts.ID]time.Duration
	deadlines MenuDeadlines
}

// asking returns a copy of the addons still asked.
func (a *asked) asking() map[accounts.ID]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.addons) == 0 {
		return nil
	}
	asking := make(map[accounts.ID]bool, len(a.addons))
	for addon := range a.addons {
		asking[addon] = true
	}
	return asking
}

// done records that an addon is no longer asked.
func (a *asked) done(addon accounts.ID, start time.Time) {
	elapsed := time.Since(start)
	a.mu.Lock()
	delete(a.addons, addon)
	if a.elapsed == nil {
		a.elapsed = make(map[accounts.ID]time.Duration)
	}
	a.elapsed[addon] = elapsed
	a.mu.Unlock()
}

// add records the addons of sources not asked yet as asked, and returns
// them.
func (a *asked) add(sources []streamSource) []streamSource {
	a.mu.Lock()
	defer a.mu.Unlock()
	var added []streamSource
	for _, entry := range sources {
		if !a.addons[entry.addon.ID] {
			a.addons[entry.addon.ID] = true
			delete(a.elapsed, entry.addon.ID)
			a.deadlines = MenuDeadlines{}
			added = append(added, entry)
		}
	}
	return added
}

// VersionsNow lists, as Versions does, the versions of a movie or an
// episode known now, without waiting for addons: those of the addons whose
// streams are remembered, stale ones included (see staleLists), and of
// IPTV sources. It asks the other addons, and those whose list is stale,
// in the background, for later requests, which share their answers (see
// Pending). complete reports whether no further lookup is pending, even
// during the retry delay after a failure.
func (s *Service) VersionsNow(ctx context.Context, user accounts.User, id accounts.ID) (versions []Version, complete bool, err error) {
	versions, state, err := s.VersionsForDetails(ctx, user, id)
	return versions, err == nil && state != VersionsPending, err
}

// VersionsForDetails lists the same versions as VersionsNow. A finished
// lookup that failed cannot establish a new complete menu size.
func (s *Service) VersionsForDetails(ctx context.Context, user accounts.User, id accounts.ID) ([]Version, VersionState, error) {
	return s.versionsOf(ctx, user, id, askLater)
}

// KnownVersions lists, as Versions does, the versions of a movie or an
// episode known now, stale ones included, asking no addon.
func (s *Service) KnownVersions(ctx context.Context, user accounts.User, id accounts.ID) ([]Version, error) {
	versions, _, err := s.versionsOf(ctx, user, id, knownOnly)
	return versions, err
}

// MenuVersions reads the choices for an open movie or episode without
// asking addons. It reports whether every list in this snapshot was fresh.
// A reply can already be visible while its worker is still notifying pages.
func (s *Service) MenuVersions(ctx context.Context, user accounts.User, item accounts.ID) ([]Version, bool, error) {
	page, ok := s.tracked().pages.Get(askedKey{user.ID, item})
	if !ok {
		// Among many open pages this one may already have been dropped.
		versions, state, err := s.versionsOf(ctx, user, item, menuOnly)
		return versions, err == nil && state == VersionsReady, err
	}
	versions, missing := s.listVersions(ctx, page.t, page.serving, menuOnly, s.settings().TorrentsAllowed(user))
	return versions, len(missing.ask) == 0, nil
}

// Pending is how many addons are still asked, in the background, for the
// streams of a user's title: for the first time, or since their list
// expired (see VersionsNow), or again, their follow-ups scheduled or
// running (see followUpList). An addon that fails is no longer asked: its
// versions are left out, as they are when a request waits for it, but for
// those of its stale list, which item details keep listing. The title's
// page follows its versions from then on (see FollowedProgress).
func (s *Service) Pending(ctx context.Context, user accounts.User, id accounts.ID) (int, error) {
	t, v, err := s.target(ctx, user, id)
	if err != nil {
		return 0, err
	}
	if AudioKind(t.kind) {
		return 0, nil
	}
	serving := s.streamServing(ctx, v, t)
	s.tracked().pages.Put(askedKey{user.ID, t.item}, titlePage{t: t, serving: serving})
	return s.pendingOf(user.ID, t, serving, nil), nil
}

// Asking reports whether addons are still asked in the background for a
// user's title, by its own identifier, for their first answer or since
// their list expired (see VersionsNow): the requests PlaybackInfo joins.
// Follow-ups do not count (see followUpList). It reads only what is kept
// in memory.
func (s *Service) Asking(user accounts.User, title accounts.ID) bool {
	a, ok := s.asked.Get(askedKey{user.ID, title})
	if !ok {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.addons) > 0
}

// MenuDeadlines bounds collecting a first batch of versions and waiting
// for missing choices from an earlier menu. Both start with the first
// page to collect replies, whichever deadline that page uses.
type MenuDeadlines struct {
	Batch, Restore time.Time
}

// CollectUntil shares both deadlines across visits to the same lookup.
// Only a new addon request resets them. When no request remains, the
// caller should read the final set of versions.
func (s *Service) CollectUntil(user accounts.User, title accounts.ID, deadlines MenuDeadlines) (MenuDeadlines, bool) {
	a, ok := s.asked.Get(askedKey{user.ID, title})
	if !ok {
		return MenuDeadlines{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.addons) == 0 {
		return MenuDeadlines{}, false
	}
	if a.deadlines == (MenuDeadlines{}) {
		a.deadlines = deadlines
	}
	return a.deadlines, true
}

// pendingOf counts the addons among serving still asked for a user's
// title: for the first time, since their list expired, or again, their
// follow-ups scheduled or running. Each counts once, whichever way it is
// asked. Those asked are read first: one that answers meanwhile has its
// follow-up scheduled before it stops being asked, so it is never missed.
// missing includes lookups the current snapshot doesn't have yet.
func (s *Service) pendingOf(user accounts.ID, t target, serving []streamSource, missing map[streamKey]bool) int {
	var asking map[accounts.ID]bool
	if a, ok := s.asked.Get(askedKey{user, t.item}); ok {
		asking = a.asking()
	}
	s.followUps.mu.Lock()
	defer s.followUps.mu.Unlock()
	n := 0
	for _, entry := range serving {
		_, following := s.followUps.running[followKey{listStreams, entry.key()}]
		if asking[entry.addon.ID] || following || missing[entry.key()] {
			n++
		}
	}
	return n
}

// AskAgain asks the user's addons again for the streams of a movie or an
// episode, as a refresh of the title does for its streams only: each
// addon's stream list for it is forgotten, the one saved included, its
// follow-ups stop, and the addons are asked in the background, as item
// details ask them (see VersionsNow). Addons still asked for the title are
// left to answer. ErrNotFound is returned for an item the user cannot
// reach, or that is neither a movie, a home video nor an episode.
func (s *Service) AskAgain(ctx context.Context, user accounts.User, id accounts.ID) error {
	t, v, err := s.target(ctx, user, id)
	if err != nil {
		return err
	}
	if t.kind != KindMovie && t.kind != KindVideo && t.kind != KindEpisode {
		return ErrNotFound
	}
	serving := s.streamServing(ctx, v, t)
	// Every version remembered is forgotten, torrents included, whoever
	// may play them.
	known, _ := s.listVersions(ctx, t, serving, knownOnly, true)
	for _, version := range known {
		s.versions.Delete(version.ID)
	}
	for _, entry := range serving {
		// An IPTV source's or a local folder's streams are Polyfin's own,
		// never kept.
		if !own(entry.addon) {
			s.forgetStreams(ctx, entry.key())
		}
	}
	if _, _, err := s.VersionsNow(ctx, user, id); err != nil {
		return err
	}
	// The title's other pages hear that its addons are asked again.
	s.versionsChanged(t.item)
	return nil
}

// askStreams asks addons for a user's title's streams in the background,
// detached from the request, but for those already asked for it. Each
// addon is asked once at a time whoever asks (see streams), so a request
// that waits for every version, such as PlaybackInfo, joins them. Each
// addon done, answering or not, is told to whoever follows the title's
// versions (see OnVersionsChanged).
func (s *Service) askStreams(ctx context.Context, user accounts.User, t target, missing missingLists) {
	unknown := missing.ask
	if len(unknown) == 0 {
		return
	}
	key := askedKey{user.ID, t.item}
	// Concurrent first visits must join the same set. Storing it again
	// keeps it as long as its latest requests.
	var a *asked
	s.asked.Update(key, func(kept *asked, ok bool) (*asked, bool) {
		if !ok {
			kept = &asked{addons: make(map[accounts.ID]bool, len(unknown))}
		}
		a = kept
		return kept, true
	})
	for _, entry := range a.add(unknown) {
		go func() {
			defer s.versionsChanged(t.item)
			defer a.done(entry.addon.ID, time.Now())
			if done := missing.running[entry.key()]; done != nil {
				// The lookup can finish between a play picking a file
				// and this goroutine starting. A failure is an answer too.
				<-done
				return
			}
			// The request ending does not stop the addon being asked, the
			// server stopping does (see detached).
			detached, done := s.detached(ctx)
			defer done()
			// A failure, or an answer of notices alone, is logged where the
			// addon is asked, once (see askStreamsOf).
			_, _ = s.streams(detached, entry.installed, entry.contentType, entry.id)
		}()
	}
}
