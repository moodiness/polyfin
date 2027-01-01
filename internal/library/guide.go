package library

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/semaphore"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/serverfile"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/workfolder"
	"github.com/moodiness/polyfin/internal/xmltv"
)

const (
	// GuideCheck is how often the lists and guides due are looked for
	// (see RefreshGuides).
	GuideCheck = 5 * time.Minute
	// Leave two checks to extend short schedules, but never repeatedly
	// fetch a successful guide on every tick.
	guideLead       = 2 * GuideCheck
	guideMinRefresh = 30 * time.Minute
	// programSweep is how often past programmes kept are deleted.
	programSweep = time.Hour
	// A guide download must answer within guideAnswer, send something at
	// least every guideStall and end within guideTimeout.
	guideAnswer  = 30 * time.Second
	guideStall   = time.Minute
	guideTimeout = 10 * time.Minute
	// Programmes are kept from guidePast before a download to guideAhead
	// days after it.
	guidePast  = 24 * time.Hour
	guideAhead = 8
	// maxGuideProgrammes and maxGuideChannels bound what a download keeps;
	// programmes are written as they are read, channels kept in memory
	// until the guide's end, maxGuideChannelMemory of it at most (see
	// channelMemory). The programmes read and not written yet take
	// maxQueuedProgrammes at most.
	maxGuideProgrammes    = 3_000_000
	maxGuideChannels      = 200_000
	maxGuideChannelMemory = 64 << 20
	maxQueuedProgrammes   = 16 << 20
	// maxFoldedTitle is how much of a programme's title is folded for
	// searches (see iptv.Fold), which may make it many times longer.
	maxFoldedTitle = 1 << 10
	// guideDownloadsAtOnce is how many guides download at once, one of
	// them at most of a user's own catalog: users' guides never hold back
	// the server's.
	guideDownloadsAtOnce = 2
)

// channelOverhead is about the memory a channel of a download takes until
// the guide's end besides its texts: its row of six values, the boxes of
// those, its place among the rows and its entry among the channels seen;
// a name takes nameOverhead besides its bytes. programmeOverhead is the
// same for a programme's row waiting for its write.
const (
	channelOverhead   = 320
	nameOverhead      = 16
	programmeOverhead = 512
)

// channelMemory is about the memory a channel of a download takes until
// the guide's end.
func channelMemory(id, icon, search string, names []string) int {
	size := channelOverhead + len(id) + len(icon) + len(search)
	for _, name := range names {
		size += nameOverhead + len(name)
	}
	return size
}

// programmeMemory is about the memory a programme's row takes until it is
// written, folded its title folded.
func programmeMemory(p xmltv.Programme, folded string) int64 {
	size := programmeOverhead + len(p.Channel) + len(p.Title) + len(p.SubTitle) + len(p.Description) + len(p.Icon) + len(folded)
	for _, category := range p.Categories {
		size += nameOverhead + len(category)
	}
	return int64(size)
}

// Codes of the reasons a guide could not be fetched, which the admin app
// shows.
const (
	guideUnreachable    = "unreachable"
	guidePrivateNetwork = "private_network"
	guideTooLarge       = "too_large"
	guideMalformed      = "malformed"
	guideRateLimited    = "rate_limited"
	// GuideChannelsUnreachable is a guide fetched for a catalog whose
	// channels could not be listed to map them.
	GuideChannelsUnreachable = "channels_unreachable"
	// A guide that is a file of the server is missing or unreadable, or
	// is a member's (see iptv.ErrLocalFile).
	guideFileUnreadable = "file_unreadable"
	guideFileRefused    = "file_refused"
	// guideEmpty is a guide that would remove all programmes or leave
	// only past ones in place of a usable schedule.
	guideEmpty = "empty"
)

var errTooManyProgrammes = errors.New("too many programmes")

// SpoolGuidesIn sets the folder XMLTV guides in ZIP archives are written
// to while they are read, which reading one needs: a folder of Polyfin's
// cache, writable in a read-only container. What a previous run left there
// is removed, unless Polyfin did not make the folder: it is then left as
// it is and refused (see workfolder.ErrOccupied). It is called before
// guides are fetched.
func (s *Service) SpoolGuidesIn(dir string) error {
	if err := workfolder.Guides.Empty(dir); err != nil {
		return err
	}
	s.guideDir = dir
	return nil
}

// RefreshGuides fetches the XMLTV guides due (see addons.Guide.NextFetch),
// or every guide when all is set, one after the other: each costs its
// source a download. A catalog that fetched one maps its channels to its
// guides again. A TV addon whose list was unavailable can finish matching
// against the saved schedules between downloads. Past programmes are
// deleted then (see
// SweepPrograms). The task scheduler runs it every
// GuideCheck, and an administrator runs it with all.
func (s *Service) RefreshGuides(ctx context.Context, all bool) error {
	catalogs, err := s.addons.LiveCatalogs(ctx, true)
	if err != nil {
		return err
	}
	hours := s.settings().LiveTvRefreshHours
	var pending []addons.LiveCatalog
	for _, c := range catalogs {
		due := slices.DeleteFunc(slices.Clone(c.Guides), func(g addons.Guide) bool {
			next := g.NextFetch(hours)
			return !all && next != nil && s.now().Before(*next) &&
				!serverfile.Changed(g.URL, g.CheckedAt, g.Error == guideFileUnreadable)
		})
		if len(due) > 0 || len(c.Guides) > 1 {
			if err := s.refreshCatalog(ctx, c, due, false); err != nil {
				if errors.Is(err, addons.ErrInvalidLibrary) {
					continue
				}
				return err
			}
		}
		if c.Addon.IPTV() || !awaitingChannels(c) {
			continue
		}
		if len(due) > 0 {
			// A second guide's failed download must not use up the
			// channel retry for a guide already saved. A successful
			// download has already tried to match the new generation.
			current, err := s.addons.LiveCatalogOf(ctx, c.Scope, c.Key)
			if err != nil && !errors.Is(err, addons.ErrInvalidLibrary) {
				return err
			}
			if err != nil || !current.Addon.Enabled || !slices.EqualFunc(c.Guides, current.Guides, func(a, b addons.Guide) bool {
				return a.ID == b.ID && a.Generation == b.Generation
			}) {
				continue
			}
			c = current
		}
		if awaitingChannels(c) {
			pending = append(pending, c)
		}
	}
	// Give due downloads priority over matching a guide already saved.
	for _, c := range pending {
		if s.guideRetryDue(c) {
			retry := context.WithValue(withRefreshing(withYielding(ctx)), guideRetryKey{}, true)
			_, err := s.automap(retry, c, mappingPlan{mode: automapAutomatic})
			if err != nil && !errors.Is(err, addons.ErrInvalidLibrary) {
				return err
			}
		}
	}
	if !s.sweepDue(s.now()) {
		return nil
	}
	if deleted, err := s.SweepPrograms(ctx); err != nil {
		return err
	} else if deleted > 0 {
		s.logger.Info("Deleted past programmes", "programmes", deleted)
	}
	return nil
}

// guideState protects the sweep time and reservations for channel reads.
type guideState struct {
	mu        sync.Mutex
	lastSweep time.Time
}

// A channel outage has its own backoff. Never move a guide's next XMLTV
// download, or count a failed channel read as a failed download.
type guideRetry struct {
	saved time.Time
	next  time.Time
	tries int
}

func awaitingChannels(c addons.LiveCatalog) bool {
	return slices.ContainsFunc(c.Guides, func(g addons.Guide) bool { return g.Error == GuideChannelsUnreachable })
}

func (s *Service) guideRetryDue(c addons.LiveCatalog) bool {
	var saved time.Time
	for _, g := range c.Guides {
		if g.Error == GuideChannelsUnreachable && g.CheckedAt != nil && g.CheckedAt.After(saved) {
			saved = *g.CheckedAt
		}
	}
	s.guides.mu.Lock()
	defer s.guides.mu.Unlock()
	r, ok := s.guideRetries.Get(c.Key)
	if !ok || !r.saved.Equal(saved) {
		r = guideRetry{saved: saved, next: saved.Add(GuideCheck), tries: 1}
	}
	now := s.now()
	if now.Before(r.next) {
		return false
	}
	r.tries++
	r.next = now.Add(iptv.Backoff(r.tries, time.Hour, 0))
	s.guideRetries.Put(c.Key, r)
	return true
}

// sweepDue reports whether past programmes are deleted now, at most every
// programSweep, and takes the turn.
func (s *Service) sweepDue(now time.Time) bool {
	s.guides.mu.Lock()
	defer s.guides.mu.Unlock()
	if now.Sub(s.guides.lastSweep) < programSweep {
		return false
	}
	s.guides.lastSweep = now
	return true
}

// RefreshGuide fetches every XMLTV guide of one of the scope's live TV
// catalogs now, then maps its channels again. How each download went is
// stored with its guide; the error is only for an unknown catalog
// (addons.ErrInvalidLibrary) or the database. A turned-off addon's guides
// are kept, and fetched once it is on.
func (s *Service) RefreshGuide(ctx context.Context, scope addons.Scope, key addons.LibraryKey) error {
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil || !c.Addon.Enabled {
		return err
	}
	return s.refreshCatalog(ctx, c, c.Guides, false)
}

// refreshCatalog maps a catalog again after a successful download or
// an edit to the list of guides (including a change of priority alone).
// Even without a new download a channel can run out of programmes.
func (s *Service) refreshCatalog(ctx context.Context, c addons.LiveCatalog, guides []addons.Guide, edited bool) error {
	ids := make([]accounts.ID, 0, len(guides))
	for _, g := range guides {
		stored, err := s.fetchGuide(ctx, c, g)
		if err != nil {
			return err
		}
		if stored {
			ids = append(ids, g.ID)
		}
	}
	if len(ids) == 0 && !edited {
		replacements, err := useAvailableGuide(ctx, s.db, c, s.now())
		if err != nil {
			return err
		}
		if len(replacements) > 0 {
			s.mappingsChanged()
		}
		return s.scheduleMappedGuides(ctx, s.db, c.Key, replacements, nil)
	}
	// The downloads made new generations current.
	c, err := s.addons.LiveCatalogOf(ctx, c.Scope, c.Key)
	if err != nil || !c.Addon.Enabled {
		return err
	}
	_, err = s.automap(ctx, c, mappingPlan{mode: automapAutomatic, downloaded: ids})
	if !errors.Is(err, errChannelsUnreachable) {
		return err
	}
	// The download succeeded. Check the existing schedules now and
	// finish matching when the channel list returns.
	// Mark only the generations whose channels we tried to list.
	var saved []accounts.ID
	var generations []int
	for _, g := range c.Guides {
		if slices.Contains(ids, g.ID) {
			saved = append(saved, g.ID)
			generations = append(generations, g.Generation)
		}
	}
	_, err = s.db.Exec(ctx, `UPDATE live_guides g SET error = $3 FROM unnest($1::uuid[], $2::int[]) AS d(id, generation)
		WHERE g.id = d.id AND g.generation = d.generation AND g.error = ''`, saved, generations, GuideChannelsUnreachable)
	s.guideLineups.Delete(c.Key)
	if err != nil {
		return err
	}
	return s.scheduleMappedGuides(ctx, s.db, c.Key, ids, nil)
}

// A long listing elsewhere in the file must not hide a short schedule on
// a mapped channel. After a download or a change of mapping, check each
// affected XMLTV ID once. A manual edit needs only the channel just set.
// The channel index rules out long schedules before we read the
// end times of short ones (which may overlap or arrive out of order).
func (s *Service) scheduleMappedGuides(ctx context.Context, db guideUpdater, key addons.LibraryKey, ids []accounts.ID, channel *accounts.ID) error {
	if len(ids) == 0 {
		return nil
	}
	interval := time.Duration(s.settings().LiveTvRefreshHours) * time.Hour
	_, err := db.Exec(ctx, `WITH mapped AS (
		SELECT DISTINCT guide_id, xmltv_id FROM live_guide_maps
		WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3 AND listed AND guide_id = ANY($4)
			AND ($9::uuid IS NULL OR channel_id = $9)
	), schedules AS (
		SELECT g.id, g.generation, greatest(g.fetched_at + $5::interval, min(last_show.until) - $6::interval) AS due
		FROM mapped m JOIN live_guides g ON g.id = m.guide_id
		CROSS JOIN LATERAL (
			SELECT max(p.ends_at) AS until FROM live_guide_programmes p
			WHERE p.guide_id = g.id AND p.generation = g.generation AND p.xmltv_id = m.xmltv_id
				AND NOT EXISTS (SELECT FROM live_guide_programmes later
					WHERE later.guide_id = g.id AND later.generation = g.generation AND later.xmltv_id = m.xmltv_id
						AND later.starts_at >= g.fetched_at + $7::interval)
		) last_show
		WHERE last_show.until > g.fetched_at
		GROUP BY g.id
	)
	UPDATE live_guides g SET next_try_at = s.due FROM schedules s
	WHERE g.id = s.id AND g.generation = s.generation AND g.failures = 0
		AND s.due < least(g.next_try_at, g.fetched_at + $8::interval)`,
		key.AddonID, key.CatalogType, key.CatalogID, ids, guideMinRefresh, guideLead, interval+guideLead, interval, channel)
	return err
}

// fetchGuide downloads a guide of a catalog and stores its channels and
// the programmes within the window around the download, once at a time
// for each guide: from guidePast before it, or as far back as the archive
// of the channels mapped to a guide channel reaches (see guideArchives).
// They are written under the guide's next generation as the guide is
// read, then made the current one, with the past programmes of the last
// download that such archives still keep and the new one no longer gives;
// a failure keeps the last download's and records why. It reports
// whether a new generation became current.
func (s *Service) fetchGuide(ctx context.Context, c addons.LiveCatalog, g addons.Guide) (bool, error) {
	stored, err, _ := s.flight.Do("guide "+g.ID.String(), func() (any, error) {
		// A download waits for its place (see guideDownloadsAtOnce).
		if c.Scope.Owner != nil {
			select {
			case s.memberGuideDownloads <- struct{}{}:
				defer func() { <-s.memberGuideDownloads }()
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		select {
		case s.guideDownloads <- struct{}{}:
			defer func() { <-s.guideDownloads }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		// The catalog may have waited behind other downloads. Check inside
		// the flight, before cleaning up, so a newer successful download
		// cannot be mistaken for an interrupted one. A failure changes the
		// retry schedule without changing the generation.
		var current bool
		err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM live_guides g JOIN addons a ON a.id = g.addon_id
			WHERE g.id = $1 AND g.generation = $2 AND g.failures = $3 AND g.checked_at IS NOT DISTINCT FROM $4 AND a.enabled)`,
			g.ID, g.Generation, g.Failures, g.CheckedAt).Scan(&current)
		if err != nil || !current {
			return nil, err
		}
		at := s.now()
		generation := g.Generation + 1
		// What an interrupted download left is dropped first.
		for _, table := range []string{"live_guide_programmes", "live_guide_channels"} {
			if _, err := s.db.Exec(ctx, "DELETE FROM "+table+" WHERE guide_id = $1 AND generation <> $2", g.ID, g.Generation); err != nil {
				return nil, err
			}
		}
		archives, err := s.guideArchives(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		download, err := s.downloadGuide(ctx, c, g, generation, at, archives)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		code := ""
		switch {
		case err == nil && download.programmes == 0 && g.Programmes > 0:
			code = guideEmpty
		case err == nil && !download.until.After(at) && g.Programmes > 0:
			// A replay-only guide can legitimately carry just the past.
			// A feed that used to cover live TV should retry even if its
			// previous schedule has just run out.
			var live bool
			if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM live_guide_programmes
				WHERE guide_id = $1 AND generation = $2 AND ends_at > least($3, $4::timestamptz))`,
				g.ID, g.Generation, at, g.FetchedAt).Scan(&live); err != nil {
				return nil, err
			}
			if live {
				code = guideEmpty
			}
		case err == nil:
		case errors.Is(err, stremio.ErrPrivateNetwork):
			code = guidePrivateNetwork
		case errors.Is(err, xmltv.ErrTooLarge), errors.Is(err, errTooManyProgrammes):
			code = guideTooLarge
		case errors.Is(err, xmltv.ErrMalformed):
			code = guideMalformed
		case errors.Is(err, iptv.ErrRateLimited):
			code = guideRateLimited
		case errors.Is(err, serverfile.ErrMissing), errors.Is(err, serverfile.ErrUnreadable):
			code = guideFileUnreadable
		case errors.Is(err, iptv.ErrLocalFile):
			code = guideFileRefused
		default:
			var pgErr interface{ SQLState() string }
			if errors.As(err, &pgErr) {
				// Deleting or replacing a guide while COPY is running
				// removes the parent row. Only ignore that particular
				// foreign key failure, so other catalogs still run.
				if pgErr.SQLState() == "23503" {
					var gone bool
					if checkErr := s.db.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 FROM live_guides WHERE id = $1)", g.ID).Scan(&gone); checkErr != nil || gone {
						return nil, checkErr
					}
				}
				return nil, err
			}
			code = guideUnreachable
		}
		if code != "" {
			s.logger.Warn("A Live TV guide could not be fetched", "catalog", c.Catalog.ID, "reason", code)
			for _, table := range []string{"live_guide_programmes", "live_guide_channels"} {
				if _, err := s.db.Exec(ctx, "DELETE FROM "+table+" WHERE guide_id = $1 AND generation = $2", g.ID, generation); err != nil {
					return nil, err
				}
			}
			var after time.Duration
			if limited, ok := errors.AsType[*iptv.RateLimitError](err); ok {
				after = limited.RetryAfter
			}
			failed := s.now()
			next := failed.Add(iptv.Backoff(g.Failures+1, time.Duration(s.settings().LiveTvRefreshHours)*time.Hour, after))
			_, err := s.db.Exec(ctx, "UPDATE live_guides SET checked_at = $2, error = $3, failures = failures + 1, next_try_at = $4 WHERE id = $1",
				g.ID, failed, code, next)
			return nil, err
		}
		// Complete legacy search keys before copying any into a new
		// generation. Downloads already supply them for every programme.
		if g.Generation != 0 && len(archives) > 0 {
			if err := s.foldGuideTitles(ctx); err != nil {
				return nil, err
			}
		}
		var updated, copied bool
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			kept, err := keepArchived(ctx, tx, g, generation, at, archives)
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE live_guides SET generation = $2, checked_at = $3, fetched_at = $3, error = '', channels = $4,
				programmes = $5, failures = 0, next_try_at = $6 WHERE id = $1`, g.ID, generation, at, download.channels,
				download.programmes+kept, download.refreshAt(at, s.settings().LiveTvRefreshHours))
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			updated, copied = true, kept > 0
			for _, table := range []string{"live_guide_programmes", "live_guide_channels"} {
				if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE guide_id = $1 AND generation <> $2", g.ID, generation); err != nil {
					return err
				}
			}
			return nil
		})
		// Which download of each guide is current is read again (see
		// longestProgrammes), whether the transaction ended stored or not.
		stored := s.guidesStored.Add(1)
		if err != nil || !updated {
			return nil, err
		}
		// A replay copied from the old download may be longer than
		// anything in the new XMLTV file. Measure those in the database.
		if !copied {
			s.guideSpans.Put(g.ID, guideSpan{generation: generation, longest: download.longest, stored: stored, changes: s.addons.Changes()})
		}
		s.analyzeGuides(ctx)
		// A first download without an archive can still leave legacy
		// listings in other guides.
		return true, s.foldGuideTitles(ctx)
	})
	return stored == true, err
}

// programmeRows feeds the programmes read from a guide to a COPY as they
// come; those waiting hold their memory of queued (see programmeMemory),
// given back as the COPY takes the next.
type programmeRows struct {
	rows    <-chan queuedProgramme
	queued  *semaphore.Weighted
	current queuedProgramme
}

// queuedProgramme is a programme's row and the memory it takes.
type queuedProgramme struct {
	values []any
	size   int64
}

func (p *programmeRows) Next() bool {
	p.queued.Release(p.current.size)
	row, ok := <-p.rows
	p.current = row
	return ok
}

func (p *programmeRows) Values() ([]any, error) { return p.current.values, nil }

func (p *programmeRows) Err() error { return nil }

type guideDownload struct {
	longest              time.Duration
	channels, programmes int
	until                time.Time
}

// refreshAt leaves two scheduler checks before the last listing ends.
// Space successful downloads by at least half an hour, even if the
// provider still returns the same short schedule. Leave next_try_at
// empty for normal schedules: older servers treat it as a retry that
// takes precedence over the configured interval.
func (d guideDownload) refreshAt(at time.Time, refreshHours int) *time.Time {
	if !d.until.After(at) {
		return nil
	}
	wait := max(guideMinRefresh, d.until.Sub(at)-guideLead)
	if wait >= time.Duration(refreshHours)*time.Hour {
		return nil
	}
	return new(at.Add(wait))
}

// downloadGuide reads a guide and writes its channels and programmes under
// generation: those from guidePast before at, and those of the guide
// channels archives names as far back as the days it gives. It reports
// how many it wrote.
func (s *Service) downloadGuide(ctx context.Context, c addons.LiveCatalog, g addons.Guide, generation int, at time.Time,
	archives map[string]time.Duration) (guideDownload, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	from, to := at.Add(-guidePast), at.AddDate(0, 0, guideAhead)
	rows := make(chan queuedProgramme, 256)
	queued := semaphore.NewWeighted(maxQueuedProgrammes)
	var channels [][]any
	// kept is the memory the channels take (see channelMemory).
	kept := 0
	var readErr error
	done := make(chan struct{})
	var download guideDownload
	// Guides may give programmes for channels they do not describe: those
	// are channels without names, which identifiers still match.
	programmeChannels := map[string]bool{}
	seen := map[string]bool{}
	go func() {
		defer close(done)
		defer close(rows)
		readErr = s.readGuide(ctx, c, g.URL, xmltv.Options{Language: s.settings().Language, SpoolDir: s.guideDir},
			func(channel xmltv.Channel) error {
				if seen[channel.ID] {
					return nil
				}
				if len(channels) >= maxGuideChannels {
					return errTooManyProgrammes
				}
				seen[channel.ID] = true
				names := channel.Names
				if names == nil {
					names = []string{}
				}
				search := channel.ID
				for _, name := range names {
					search += "\n" + name
				}
				search = iptv.Fold(search)
				if kept += channelMemory(channel.ID, channel.Icon, search, names); kept > s.guideChannelMemory {
					return errTooManyProgrammes
				}
				channels = append(channels, []any{g.ID, generation, channel.ID, names, channel.Icon, search})
				return nil
			},
			func(p xmltv.Programme) error {
				if !p.Stop.After(from) && !p.Stop.After(at.Add(-archives[p.Channel])) || !p.Start.Before(to) {
					return nil
				}
				download.longest = max(download.longest, p.Stop.Sub(p.Start))
				if p.Stop.After(download.until) {
					download.until = p.Stop
				}
				if download.programmes++; download.programmes > maxGuideProgrammes {
					return errTooManyProgrammes
				}
				if !seen[p.Channel] && !programmeChannels[p.Channel] {
					// The channel is written at the guide's end, its
					// identifier folded for its search.
					kept += channelMemory(p.Channel, "", p.Channel, nil)
					if len(programmeChannels) >= maxGuideChannels || kept > s.guideChannelMemory {
						return errTooManyProgrammes
					}
					programmeChannels[p.Channel] = true
				}
				folded := foldedGuideTitle(p.Title)
				size := programmeMemory(p, folded)
				if err := queued.Acquire(ctx, size); err != nil {
					return err
				}
				select {
				case rows <- queuedProgramme{values: []any{g.ID, generation, p.Channel, p.Start, p.Stop, p.Title, p.SubTitle, p.Description,
					nonNilStrings(p.Categories), positive(p.Season), positive(p.Episode), p.Icon, p.New, p.PreviouslyShown, folded}, size: size}:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
	}()
	source := &programmeRows{rows: rows, queued: queued}
	written, copyErr := s.db.CopyFrom(ctx, pgx.Identifier{"live_guide_programmes"}, []string{"guide_id", "generation", "xmltv_id", "starts_at",
		"ends_at", "title", "subtitle", "description", "categories", "season", "episode", "icon", "is_new", "previously_shown", "search"}, source)
	if copyErr != nil {
		cancel()
		for range rows {
		}
	}
	<-done
	if readErr != nil {
		return guideDownload{}, readErr
	}
	if copyErr != nil {
		return guideDownload{}, copyErr
	}
	for id := range programmeChannels {
		if !seen[id] {
			channels = append(channels, []any{g.ID, generation, id, []string{}, "", iptv.Fold(id)})
		}
	}
	if _, err := s.db.CopyFrom(ctx, pgx.Identifier{"live_guide_channels"}, []string{"guide_id", "generation", "xmltv_id", "names", "icon", "search"},
		pgx.CopyFromRows(channels)); err != nil {
		return guideDownload{}, err
	}
	download.channels, download.programmes = len(channels), int(written)
	return download, nil
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func positive(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

// readGuide downloads a guide and reads it (see xmltv.Read). The address
// never appears in errors: it may embed credentials. A provider that asks
// to slow down fails it with an iptv.RateLimitError, retried after a
// backoff (see RefreshGuides). A guide's address is its catalog's owner's
// choice, not its addon's: it is reached as that owner may, a member's on
// public addresses only, whose guide may not be a file of the server
// either.
func (s *Service) readGuide(ctx context.Context, c addons.LiveCatalog, address string, options xmltv.Options,
	channel func(xmltv.Channel) error, programme func(xmltv.Programme) error) error {
	if path, ok := serverfile.Path(address); ok {
		if c.Member {
			return iptv.ErrLocalFile
		}
		file, err := serverfile.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		return xmltv.Read(file, options, channel, programme)
	}
	ctx, cancel := context.WithTimeout(ctx, guideTimeout)
	defer cancel()
	// The guide of an IPTV source is mostly its provider's, whose host its
	// list was just asked of: it waits for the host's turn.
	if c.Addon.IPTV() {
		if err := iptv.Hosts.Wait(ctx, address); err != nil {
			return err
		}
	}
	answered := time.AfterFunc(guideAnswer, cancel)
	response, err := s.client.Open(ctx, http.MethodGet, address, http.Header{"Accept": {"application/xml, text/xml, */*"}}, c.Member)
	answered.Stop()
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if limited := iptv.RateLimited(response); limited != nil {
		iptv.Hosts.Delay(address, cmp.Or(limited.RetryAfter, 2*iptv.RequestGap))
		return limited
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: HTTP %d", stremio.ErrUnreachable, response.StatusCode)
	}
	body := &stallReader{r: response.Body, timer: time.AfterFunc(guideStall, cancel)}
	defer body.timer.Stop()
	return xmltv.Read(body, options, channel, programme)
}

// stallReader cancels a download, through its timer, when nothing comes
// for guideStall.
type stallReader struct {
	r     io.Reader
	timer *time.Timer
}

func (r *stallReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(guideStall)
	}
	return n, err
}

// guideMapping is the guide channel a channel takes its XMLTV programmes
// from, and the place among the view's catalogs of the catalog whose
// mapping it is.
type guideMapping struct {
	channel accounts.ID // The mapped channel, possibly a linked one.
	guide   accounts.ID
	xmltvID string
	catalog int
}

// guideMaps keeps the guide mappings of the live TV catalogs, by catalog,
// as guideMappings reads them: every guide page, search and channel
// opened needs those of its channels, thousands of rows for a large IPTV
// source, which change only when channels are mapped. They are kept
// until a mapping is written (see guideMapChanges) or the addons,
// libraries or guides change, and read again then.
type guideMaps struct {
	mu sync.Mutex
	// changes and addons are the counts of changes of the mappings and
	// of the addons the catalogs hold for.
	changes, addons uint64
	catalogs        map[addons.LibraryKey]map[accounts.ID]guideTarget
}

// guideTarget is the guide channel a channel is mapped to.
type guideTarget struct {
	guide   accounts.ID
	xmltvID string
}

// mappingsChanged tells that guide mappings were written: those kept
// are read again (see guideMaps).
func (s *Service) mappingsChanged() { s.guideMapChanges.Add(1) }

// catalogMappings returns the guide mappings of the catalogs of keys, by
// catalog then channel: those kept, and those of the others read in one
// statement, every mapping of the catalogs, and kept.
func (s *Service) catalogMappings(ctx context.Context, keys map[addons.LibraryKey]int) (map[addons.LibraryKey]map[accounts.ID]guideTarget, error) {
	changes, addonChanges := s.guideMapChanges.Load(), s.addons.Changes()
	found := make(map[addons.LibraryKey]map[accounts.ID]guideTarget, len(keys))
	var addonIDs []accounts.ID
	var types, catalogIDs []string
	s.guideMaps.mu.Lock()
	if s.guideMaps.catalogs == nil || s.guideMaps.changes != changes || s.guideMaps.addons != addonChanges {
		s.guideMaps.catalogs, s.guideMaps.changes, s.guideMaps.addons = map[addons.LibraryKey]map[accounts.ID]guideTarget{}, changes, addonChanges
	}
	for key := range keys {
		if catalog, ok := s.guideMaps.catalogs[key]; ok {
			found[key] = catalog
		} else {
			addonIDs, types, catalogIDs = append(addonIDs, key.AddonID), append(types, key.CatalogType), append(catalogIDs, key.CatalogID)
		}
	}
	s.guideMaps.mu.Unlock()
	if len(addonIDs) == 0 {
		return found, nil
	}
	read := make(map[addons.LibraryKey]map[accounts.ID]guideTarget, len(addonIDs))
	for i, addon := range addonIDs {
		read[addons.LibraryKey{AddonID: addon, CatalogType: types[i], CatalogID: catalogIDs[i]}] = map[accounts.ID]guideTarget{}
	}
	rows, err := s.db.Query(ctx, `SELECT m.channel_id, m.addon_id, m.catalog_type, m.catalog_id, m.guide_id, m.xmltv_id FROM live_guide_maps m
		JOIN unnest($1::uuid[], $2::text[], $3::text[]) AS c (addon_id, catalog_type, catalog_id)
			ON c.addon_id = m.addon_id AND c.catalog_type = m.catalog_type AND c.catalog_id = m.catalog_id
		WHERE m.listed AND m.guide_id IS NOT NULL`, addonIDs, types, catalogIDs)
	if err != nil {
		return nil, err
	}
	var channel accounts.ID
	var key addons.LibraryKey
	var target guideTarget
	if _, err := pgx.ForEachRow(rows, []any{&channel, &key.AddonID, &key.CatalogType, &key.CatalogID, &target.guide, &target.xmltvID}, func() error {
		read[key][channel] = target
		return nil
	}); err != nil {
		return nil, err
	}
	s.guideMaps.mu.Lock()
	keep := s.guideMaps.changes == changes && s.guideMaps.addons == addonChanges
	for key, catalog := range read {
		found[key] = catalog
		if keep {
			s.guideMaps.catalogs[key] = catalog
		}
	}
	s.guideMaps.mu.Unlock()
	return found, nil
}

// guideMappings returns the mapping of each of channels that has one, but
// those of skip, by item, with the channels mapped, by item: that of the
// first of its catalogs, for a channel two catalogs list (see
// catalogMappings), else, for a channel leading a link, that of the first
// channel linked to it that has one (see linkedGuides). The programmes of
// a channel share its item (see programItem).
func (s *Service) guideMappings(ctx context.Context, v view, channels map[string]*Item, skip map[string]bool) (map[accounts.ID]guideMapping,
	map[accounts.ID]*Item, error) {
	order := map[addons.LibraryKey]int{}
	for i, src := range v.channels {
		if src.guides > 0 {
			key := addons.LibraryKey{AddonID: src.addon.addon.ID, CatalogType: src.catalog.Type, CatalogID: src.catalog.ID}
			if _, ok := order[key]; !ok {
				order[key] = i
			}
		}
	}
	if len(order) == 0 {
		return nil, nil, nil
	}
	byID := make(map[accounts.ID]*Item, len(channels))
	for stremioID, channel := range channels {
		if !skip[stremioID] {
			byID[channel.ID] = channel
		}
	}
	if len(byID) == 0 {
		return nil, nil, nil
	}
	catalogs, err := s.catalogMappings(ctx, order)
	if err != nil {
		return nil, nil, err
	}
	mapped := map[accounts.ID]guideMapping{}
	for key, index := range order {
		catalog := catalogs[key]
		for id := range byID {
			target, ok := catalog[id]
			if current, seen := mapped[id]; ok && (!seen || index < current.catalog) {
				mapped[id] = guideMapping{channel: id, guide: target.guide, xmltvID: target.xmltvID, catalog: index}
			}
		}
	}
	s.linkedGuides(ctx, v, byID, mapped, order, catalogs)
	return mapped, byID, nil
}

// programmeColumns keeps each XMLTV listing's projection and scan in
// step. prefix receives the columns identifying the channel. The genres
// are needed even without Fields, for filters and programme flags.
func (q GuideQuery) programmeColumns(p *xmltv.Programme, prefix ...any) (string, []any) {
	fields := `p.starts_at, p.ends_at, p.title, p.subtitle, p.categories,
		coalesce(p.season, 0), coalesce(p.episode, 0), p.is_new, p.previously_shown`
	dest := append(prefix, &p.Start, &p.Stop, &p.Title, &p.SubTitle, &p.Categories, &p.Season, &p.Episode, &p.New, &p.PreviouslyShown)
	if !q.OmitOverview {
		fields += ", p.description"
		dest = append(dest, &p.Description)
	}
	if !q.OmitIcon {
		fields += ", p.icon"
		dest = append(dest, &p.Icon)
	}
	return fields, dest
}

// guidePrograms lists the programmes the XMLTV guides of the view's live
// TV catalogs give the channels that overlap [q.From, q.To) and that keep
// accepts, by start time then channel number, among channels with a
// mapping selected by guideMappings. Each start gives one programme. With a
// limit, the guide is read a window at a time from q.From until enough
// are kept. A listing marked by WithProgrammeNames reads only the
// programmes whose folded title holds its text (see guidesearch.go).
// Every programme listed is remembered by its identifier (see
// unsavedProgram).
func (s *Service) guidePrograms(ctx context.Context, mapped map[accounts.ID]guideMapping, byID map[accounts.ID]*Item, q GuideQuery,
	keep func(Item) bool) ([]Item, error) {
	if len(mapped) == 0 {
		return nil, nil
	}
	// byNumber orders channels by their numbers ("104.5" after "104"),
	// which programmes of the same start follow.
	channelIDs := slices.Collect(maps.Keys(mapped))
	byNumber := func(a, b accounts.ID) int {
		return cmp.Or(CompareChannelNumbers(byID[a].Number, byID[b].Number), bytes.Compare(a[:], b[:]))
	}
	var guideIDs []accounts.ID
	var xmltvIDs []string
	// targets lists the guide channel of each of channelIDs, in order.
	targets := func() {
		guideIDs, xmltvIDs = make([]accounts.ID, len(channelIDs)), make([]string, len(channelIDs))
		for i, id := range channelIDs {
			guideIDs[i], xmltvIDs[i] = mapped[id].guide, mapped[id].xmltvID
		}
	}
	named, filtered := programmeNames(ctx)
	grid := !filtered && q.Limit <= 0
	var blocks [][]Item
	var items []Item
	type start struct {
		rank int
		at   int64
	}
	last := start{rank: -1}
	starts := map[start]bool{}
	// add lists a programme of the channel ranked rank, as read from guide.
	add := func(rank int, guide accounts.ID, xmltvID string, p xmltv.Programme) {
		key := start{rank, p.Start.UnixNano()}
		if grid {
			// A single read orders equal starts of the same channel
			// together. Only searches and overlapping windows need a set.
			if key == last {
				return
			}
			last = key
		} else {
			if starts[key] || q.Limit > 0 && len(items) >= q.Limit {
				return
			}
			starts[key] = true
		}
		channel := channelIDs[rank]
		program, ok := guideItem(byID[channel], p)
		if !ok {
			return
		}
		if keep(program) {
			s.rememberProgram(program.ID, programRef{channel: byID[channel].StremioID, guide: guide, xmltvID: xmltvID, start: p.Start})
			// A day of TV can yield tens of thousands of large Items.
			// Grow in blocks and join once, without guessing how many
			// programmes survive the client's filters.
			if grid && len(items) == cap(items) && len(items) >= 256 {
				blocks = append(blocks, items)
				items = make([]Item, 0, len(items))
			}
			items = append(items, program)
		}
	}
	if filtered {
		if err := s.foldGuideTitles(ctx); err != nil {
			return nil, err
		}
		// A search finds few programmes: the channels of those it finds
		// are ordered alone.
		targets()
		before := func(a, b int) int { return byNumber(channelIDs[a], channelIDs[b]) }
		return items, s.searchedRead(ctx, guideIDs, xmltvIDs, named, q, before, func() int { return len(items) }, add)
	}
	// Each channel's rank is its place in that order.
	slices.SortFunc(channelIDs, byNumber)
	targets()
	var p xmltv.Programme
	var ordinal int
	fields, dest := q.programmeColumns(&p, &ordinal)
	read := func(from, to time.Time) error {
		// Read each station from its current generation's channel index.
		// OFFSET 0 keeps the guide lookup ahead of the programme scan.
		// The rank alone identifies the station, even for shared listings.
		rows, err := s.db.Query(ctx, `SELECT c.rank, p.*
			FROM unnest($1::uuid[], $2::text[]) WITH ORDINALITY AS c (guide_id, xmltv_id, rank)
			JOIN live_guides g ON g.id = c.guide_id
			CROSS JOIN LATERAL (
				SELECT `+fields+` FROM live_guide_programmes p
				WHERE p.guide_id = g.id AND p.generation = g.generation AND p.xmltv_id = c.xmltv_id
					AND p.ends_at > $3 AND p.starts_at < $4 OFFSET 0
			) p ORDER BY p.starts_at, c.rank`, guideIDs, xmltvIDs, from, to)
		if err != nil {
			return err
		}
		_, err = pgx.ForEachRow(rows, dest, func() error {
			rank := ordinal - 1 // WITH ORDINALITY starts at one.
			add(rank, guideIDs[rank], xmltvIDs[rank], p)
			return nil
		})
		return err
	}
	if q.Limit <= 0 {
		if err := read(q.From, q.To); err != nil {
			return nil, err
		}
		if len(blocks) > 0 {
			items = slices.Concat(append(blocks, items)...)
		}
		return items, nil
	}
	// A limited listing reads 6 hours, then a day, then the rest, which
	// keeps each read's sort small.
	from := q.From
	for _, span := range []time.Duration{6 * time.Hour, 24 * time.Hour, q.To.Sub(q.From)} {
		to := q.From.Add(span)
		if to.After(q.To) {
			to = q.To
		}
		if !to.After(from) {
			continue
		}
		// A programme that started before from is read with the window it
		// started in, and its start keeps it from being listed twice.
		if err := read(from, to); err != nil || len(items) >= q.Limit || !to.Before(q.To) {
			return items, err
		}
		from = to
	}
	return items, nil
}

// guideItem describes an XMLTV programme of a channel's guide, with its
// episode title and the guide's marks.
func guideItem(channel *Item, p xmltv.Programme) (Item, bool) {
	// Match the whole seconds of the RFC3339 listing. Only the start
	// needs its text form, for the identifier (see programIndex).
	start, end := p.Start.UTC().Truncate(time.Second), p.Stop.UTC().Truncate(time.Second)
	video := stremio.Video{
		Title:     p.Title,
		Overview:  p.Description,
		Thumbnail: p.Icon,
		Season:    stremio.Number(p.Season),
		Episode:   stremio.Number(p.Episode),
		StartTime: start.Format(time.RFC3339),
		Genres:    p.Categories,
	}
	item, ok := timedProgram(channel, video, p.SubTitle, &start, &end)
	item.New, item.Repeat = p.New, p.PreviouslyShown
	return item, ok
}
