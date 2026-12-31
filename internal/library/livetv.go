package library

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/xmltv"
)

// guideDays is how many days of programmes a guide may span from today,
// as far as Jellyfin's guide goes by default.
const guideDays = 7

// LiveCatalog reports whether catalogs of a Stremio type list live TV
// channels rather than titles: the tv type, whose streams are live.
func LiveCatalog(catalogType string) bool { return catalogType == "tv" }

// HasChannels reports whether the user has live TV catalogs, or channels
// Polyfin airs, without asking their addons.
func (s *Service) HasChannels(ctx context.Context, user accounts.User) (bool, error) {
	v, err := s.view(ctx, user)
	return len(v.channels) > 0 || len(v.virtual) > 0, err
}

// Channels lists the user's live TV channels: those of their live TV
// catalogs, in catalog order, each once, then the channels Polyfin airs.
// Stremio gives channels no number: a channel is numbered by its place in
// the list, unless its IPTV source, or the channel Polyfin airs, gives it
// one.
func (s *Service) Channels(ctx context.Context, user accounts.User) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	channels, records := s.channels(ctx, v)
	return s.overridden(channels), s.save(ctx, records)
}

// channels lists the channels of a view, with the records that find them
// again. A catalog that cannot be read is left out, as from a collection,
// and so is a section of one read by section (see livesections.go).
// The channels the user's channel rule hides are left out too, but keep
// their place in the numbering, so that a channel shows the same number
// to every user. The channels Polyfin airs follow those of the catalogs,
// numbered after all of them. It describes every channel: a request that
// needs a few of them lists the lineup (see lineup.go).
func (s *Service) channels(ctx context.Context, v view) ([]Item, []record) {
	return s.lineup(ctx, v, false).all(ctx)
}

// channelItem describes a channel from its catalog entry. TV addons give a
// channel's logo as its poster, or only as its logo. A tuner's channel
// shows the tuner's number ("5.1"). Its rating is the one country gives.
func (s *Service) channelItem(meta stremio.Meta, number int, country string) Item {
	item := Item{ID: itemID(channelKey(meta.ID)), Kind: KindChannel, Number: cmp.Or(meta.GuideNumber, strconv.Itoa(number)), Available: true}
	s.fromMeta(&item, meta, country)
	item.Images = channelImages(meta)
	// A channel has no release, runtime or credits of its own.
	item.ProductionYear, item.PremiereDate, item.EndDate, item.Runtime, item.People = 0, nil, nil, 0, nil
	item.linked = meta.Linked
	return item
}

func channelImages(meta stremio.Meta) Images {
	return Images{Primary: cmp.Or(meta.Poster, meta.Logo), Backdrop: meta.Background}
}

// guideIcons finds the icons of the guide channels the channels ids of a
// catalog, without a logo, are mapped to, by channel: such a channel shows
// its guide channel's icon, as in Jellyfin (ListingsManager.cs,
// AddMetadata, lines 303-305), which tuners' channels need, their line-up
// giving no logo. Those of many channels are read for the whole catalog
// (see guideMappings).
func (s *Service) guideIcons(ctx context.Context, src source, ids []accounts.ID) (map[accounts.ID]string, error) {
	if src.guides == 0 || len(ids) == 0 {
		return nil, nil
	}
	const query = `SELECT m.channel_id, gc.icon FROM live_guide_maps m JOIN live_guides g ON g.id = m.guide_id
		JOIN live_guide_channels gc ON gc.guide_id = g.id AND gc.generation = g.generation AND gc.xmltv_id = m.xmltv_id
		WHERE m.addon_id = $1 AND m.catalog_type = $2 AND m.catalog_id = $3 AND m.listed AND gc.icon <> ''`
	var asked map[accounts.ID]bool
	var rows pgx.Rows
	var err error
	if len(ids) > manyChannels {
		asked = make(map[accounts.ID]bool, len(ids))
		for _, id := range ids {
			asked[id] = true
		}
		rows, err = s.db.Query(ctx, query, src.addon.addon.ID, src.catalog.Type, src.catalog.ID)
	} else {
		rows, err = s.db.Query(ctx, query+` AND m.channel_id = ANY($4)`, src.addon.addon.ID, src.catalog.Type, src.catalog.ID, ids)
	}
	if err != nil {
		return nil, err
	}
	icons := map[accounts.ID]string{}
	var channel accounts.ID
	var icon string
	_, err = pgx.ForEachRow(rows, []any{&channel, &icon}, func() error {
		if asked == nil || asked[channel] {
			icons[channel] = icon
		}
		return nil
	})
	return icons, err
}

// guideIcon finds the icon of the guide channel a channel is mapped to, ""
// for none (see guideIcons): that of its first catalog's mapping, which
// may be another catalog than the channel's, a member's own included. It
// tells whether the icon is reached confined, as the addon of that
// catalog, whose guide names it, is (see guideConfined).
func (s *Service) guideIcon(ctx context.Context, channel accounts.ID) (string, bool, error) {
	var icon string
	var confined bool
	err := s.db.QueryRow(ctx, `SELECT gc.icon, `+addons.ConfinedSQL("a")+` FROM live_guide_maps m JOIN live_guides g ON g.id = m.guide_id
		JOIN live_guide_channels gc ON gc.guide_id = g.id AND gc.generation = g.generation AND gc.xmltv_id = m.xmltv_id
		JOIN addons a ON a.id = m.addon_id
		WHERE m.channel_id = $1 AND m.listed AND gc.icon <> '' ORDER BY m.addon_id, m.catalog_type, m.catalog_id LIMIT 1`, channel).Scan(&icon, &confined)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return icon, confined, err
}

// guideConfined reports whether the images a guide names are reached
// confined: as the addon of the catalog the guide belongs to is, a
// member's own or one not on the local network (see addons.ConfinedSQL),
// whichever addon the channel it gives programmes is from. A guide gone
// confines them.
func (s *Service) guideConfined(ctx context.Context, guide accounts.ID) (bool, error) {
	confined := true
	err := s.db.QueryRow(ctx, `SELECT `+addons.ConfinedSQL("a")+` FROM live_guides g JOIN addons a ON a.id = g.addon_id WHERE g.id = $1`,
		guide).Scan(&confined)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	return confined, err
}

// channel describes a channel listed before, from what Polyfin remembers
// of it, when the user still has the live TV catalog that listed it and
// their channel rule shows it: players ask for it with every segment,
// which must not list the catalogs again. An IPTV source answers at once
// whether it still shows the channel, and in which category: its groups
// may have been chosen since. A channel whose Show in apps is off is
// found for the recordings only (see ForRecordings).
func (s *Service) channel(ctx context.Context, v view, r record) (Item, error) {
	if item, ok := v.virtualChannel(r); ok {
		return item, nil
	}
	index := slices.IndexFunc(v.channels, func(src source) bool {
		return r.Addon != nil && src.addon.addon.ID == *r.Addon && src.catalog.Type == r.CatalogType && src.catalog.ID == r.CatalogID
	})
	if r.Kind != KindChannel || r.Meta == nil || index < 0 {
		return Item{}, ErrNotFound
	}
	src := v.channels[index]
	var group string
	var linked []string
	if src.addon.addon.IPTV() {
		current, err := s.fetchMeta(ctx, src.addon, r.CatalogType, r.Meta.ID)
		if errors.Is(err, stremio.ErrNotFound) || err == nil && current.Hidden && !forRecordings(ctx) {
			return Item{}, ErrNotFound
		} else if err != nil {
			return Item{}, err
		}
		group, _ = channelGroup(src, current)
		// The channels linked to it now (see linkedServing).
		linked = current.Linked
	} else {
		group, _ = channelGroup(src, *r.Meta)
	}
	if !v.allowsChannel(src, group, r.Meta.ID) {
		return Item{}, ErrNotFound
	}
	meta := *r.Meta
	meta.GuideNumber, meta.Linked = r.GuideNumber, linked
	return s.channelItem(meta, r.Number, v.country), nil
}

// loadListed is load, which also finds a channel of one of the user's IPTV
// sources that no listing recorded yet: apps may open it by the identifier
// its line-up gives, as the admin app shows it, before any app listed the
// channels. The user's channels are then listed and recorded, as Channels
// does, which numbers the channel; one the user does not see stays
// ErrNotFound. A channel's record is loaded once for a request (see
// requestChannel).
func (s *Service) loadListed(ctx context.Context, v view, id accounts.ID) (record, error) {
	now := s.now()
	if r, ok := requestChannel(ctx, now, id); ok {
		return r, nil
	}
	r, err := s.load(ctx, id)
	if errors.Is(err, ErrNotFound) && s.iptv != nil && len(v.channels) > 0 {
		addon, sourceErr := s.iptv.ChannelSource(ctx, id)
		if errors.Is(sourceErr, stremio.ErrNotFound) {
			return record{}, ErrNotFound
		} else if sourceErr != nil {
			return record{}, sourceErr
		}
		if !slices.ContainsFunc(v.channels, func(src source) bool { return src.addon.addon.ID == addon }) {
			return record{}, ErrNotFound
		}
		_, records := s.channels(ctx, v)
		if err := s.save(ctx, records); err != nil {
			return record{}, err
		}
		r, err = s.load(ctx, id)
	}
	if err == nil && r.Kind == KindChannel {
		keepRequestChannel(ctx, now, r)
	}
	return r, err
}

// Programs lists the programmes of the user's channels that overlap
// [from, to), by start time (see Guide).
func (s *Service) Programs(ctx context.Context, user accounts.User, from, to time.Time) ([]Item, error) {
	return s.Guide(ctx, user, GuideQuery{From: from, To: to})
}

// GuideQuery narrows a listing of programmes.
type GuideQuery struct {
	// Now is the instant the caller used to select current programmes.
	// A zero time uses the start of the listing.
	Now time.Time
	// From and To bound the programmes listed: those overlapping them.
	From, To time.Time
	// Channels keeps the programmes of these channels; nil keeps every
	// channel's.
	Channels []accounts.ID
	// Keep keeps the programmes it accepts; nil keeps all.
	Keep func(Item) bool
	// OmitOverview and OmitIcon allow the XMLTV grid to skip the
	// description and artwork when neither Keep nor the caller needs
	// the respective field. Opening a programme still reads both.
	OmitOverview, OmitIcon bool
	// Limit, when positive, lists the first Limit programmes kept, by
	// start time then channel number (by channel number with ByChannel),
	// and reads the guide no further.
	Limit int
	// ByChannel lists the programmes by channel number, then by start
	// time, as On Now lists what airs: with a Limit, only the first
	// channels' programmes are read, as many as it takes.
	ByChannel bool
	// First, with ByChannel, lists the programmes of these channels
	// before the others', each group by channel number: On Now lists a
	// user's favorite channels first. Other identifiers count for nothing.
	First map[accounts.ID]bool
	// Shown, when set, is the part of the listing an answer shows, which
	// apps find again: only its programmes and channels are recorded. A
	// listing counted further than its page records its page.
	Shown func(programs []Item) []Item
	// Kept lists the channels and Native EPG programmes of the catalog
	// pages kept only, asking no addon, and has those missing fetched in
	// the background for the next listing (see keptOrLater): what airs
	// now on the home screen, which jellyfin-web waits for before it
	// fills any of its rows, answers at once however slow an addon is.
	Kept bool
	// OneTwin lists an XMLTV programme once among the channels mapped to
	// its guide channel: on the first one that plays, those of First
	// first, then by number (see livetwins.go). Apps show recommended
	// programmes as cards without a channel name, and play their channel.
	OneTwin bool
	// Categories, for a search (see WithProgrammeNames), reads the XMLTV
	// guides for the programmes one of whose categories holds one of
	// these words, whatever their case, alone: Keep still decides, and
	// must keep none of the others. A category filter keeps few of the
	// programmes whose title holds a common word.
	Categories []string
}

// Guide lists the programmes of the user's channels that q asks for, by
// start time, from the guides of the addons that publish one: Stremio's
// Native EPG, where a live TV catalog asked for a UTC day lists its
// channels with that day's programmes. Only the days from yesterday to
// guideDays ahead are asked for, each day's pages once in a while (see
// catalogLife). The channels without Native EPG programmes take those of
// their catalog's XMLTV guide, when it has one (see guidePrograms); a
// channel of a catalog without Native EPG mapped to no XMLTV guide takes
// the programme its listing gives, kept as a Native EPG one
// (see listingprogrammes.go).
//
// Programmes of XMLTV guides are read from the guide each time and kept as
// no item: one opened by its identifier is found again from the guide (see
// unsavedProgram). Native EPG programmes, which only their addon gives
// again, are kept as items once listed.
//
// A listing waits for the addons to give the pages of the catalogs and
// days Polyfin does not keep yet, unless q.Kept.
func (s *Service) Guide(ctx context.Context, user accounts.User, q GuideQuery) ([]Item, error) {
	if q.Now.IsZero() {
		q.Now = s.now()
	}
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	read := ctx
	if q.Kept {
		read = withKeptOrLater(ctx)
	}
	// The channels asked for, all of them without q.Channels, order and
	// keep the programmes by their identifiers and numbers alone: those
	// whose programmes are listed are described once the listing is done
	// (see lineup.fill), a search finding the programmes of a few among
	// thousands. A listing of each programme once tells twins apart by
	// their items, and one by channel reads the first channels' alone:
	// both describe the channels first.
	return s.guide(ctx, read, v, user, s.lineup(read, v, false), q)
}

func nativeEPG(src source) bool {
	return src.addon.addon.Manifest.BehaviorHints.EpgProvider &&
		slices.ContainsFunc(src.catalog.Extra, func(extra stremio.Extra) bool { return extra.Name == "date" })
}

// guide lists the programmes of q among the channels of l, the lineup of
// v, read on read (see Guide).
func (s *Service) guide(ctx, read context.Context, v view, user accounts.User, l *lineup, q GuideQuery) ([]Item, error) {
	var err error
	var wanted map[accounts.ID]bool
	if q.Channels != nil {
		wanted = make(map[accounts.ID]bool, len(q.Channels))
		for _, id := range q.Channels {
			wanted[id] = true
		}
	}
	indexes := make([]int, 0, len(l.entries))
	for i, e := range l.entries {
		if wanted == nil || wanted[e.id] {
			indexes = append(indexes, i)
		}
	}
	// The channels by Stremio identifier, each item held once: their
	// programmes share it, and the steps below look it up, thousands of
	// channels for a search, without copying it.
	var described []Item
	var channelRecords []record
	if q.OneTwin || q.ByChannel {
		described, channelRecords = l.describe(read, indexes)
	} else {
		described = make([]Item, len(indexes))
		for n, i := range indexes {
			described[n] = l.outline(i)
		}
	}
	byStremioID := make(map[string]*Item, len(described))
	for i := range described {
		byStremioID[described[i].StremioID] = &described[i]
	}
	keep := func(p Item) bool { return q.Keep == nil || q.Keep(p) }
	from, to, now := q.From, q.To, q.Now
	today := now.UTC().Truncate(24 * time.Hour)
	type guideDay struct {
		src      source
		sections []string
	}
	var guides []guideDay
	first, last := from.UTC().Truncate(24*time.Hour), to.UTC()
	if earliest := today.AddDate(0, 0, -1); first.Before(earliest) {
		first = earliest
	}
	if latest := today.AddDate(0, 0, guideDays+1); last.After(latest) {
		last = latest
	}
	// epg marks the catalogs of v.channels with Native EPG.
	epg := make([]bool, len(v.channels))
	for i, src := range v.channels {
		if !nativeEPG(src) {
			continue
		}
		epg[i] = true
		// On a cold home request, prefetch the guide alongside the channel
		// list. Once known, only ask sections listing a requested channel.
		cold := q.Kept && q.Channels == nil && len(l.lists[i]) == 0
		var sections []string
		for _, section := range l.guideSections[i] {
			if cold || slices.ContainsFunc(section.ids, func(id string) bool { return byStremioID[id] != nil }) {
				sections = append(sections, section.genre)
			}
		}
		if !cold && len(byStremioID) == 0 || len(l.guideSections[i]) > 0 && len(sections) == 0 {
			continue
		}
		for day := first; day.Before(last); day = day.AddDate(0, 0, 1) {
			dated := src
			dated.date = day.Format(time.DateOnly)
			guides = append(guides, guideDay{dated, sections})
		}
	}
	var mu sync.Mutex
	var natives []Item
	var records []record
	seen := map[accounts.ID]bool{}
	// native are the channels with Native EPG programmes, aired or not.
	native := map[string]bool{}
	var group errgroup.Group
	group.SetLimit(catalogFetches)
	for _, day := range guides {
		group.Go(func() error {
			src := day.src
			var metas []stremio.Meta
			var err error
			if len(day.sections) > 0 {
				metas, _, err = s.sectionChannels(read, v, src, day.sections, v.limit(src), nil)
			} else {
				metas, _, err = s.window(read, v, src, 0, v.limit(src))
			}
			if err != nil && ctx.Err() == nil {
				s.logger.Warn("A live TV guide could not be read", "addon", src.addon.addon.LogName(), "catalog", src.catalog.ID, "date", src.date, "error", err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, meta := range metas {
				channel, ok := byStremioID[meta.ID]
				if !ok {
					continue
				}
				for _, video := range meta.Videos {
					program, ok := programItem(channel, video, "")
					if ok {
						native[meta.ID] = true
					}
					// A programme over midnight is on the guide of both days.
					if !ok || seen[program.ID] || !program.EndDate.After(from) || !program.StartDate.Before(to) || !keep(program) {
						continue
					}
					seen[program.ID] = true
					natives = append(natives, program)
					records = append(records, record{ID: program.ID, Key: programKey(channel.StremioID, programmeID(video)), Kind: KindProgram,
						Parent: &channel.ID, Channel: channel.StremioID, Video: &video, Confined: src.addon.confined})
				}
			}
			return nil
		})
	}
	_ = group.Wait()
	// The listings of the catalogs without Native EPG that give a start,
	// within the days the guide reads, as Native EPG programmes are: one
	// long past, far ahead or misread shows nothing. They fill only the
	// channels mapped to no XMLTV guide (see listed).
	daysEnd := last.Truncate(24 * time.Hour)
	if daysEnd.Before(last) {
		daysEnd = daysEnd.AddDate(0, 0, 1)
	}
	var listings []Item
	for n, i := range indexes {
		e := l.entries[i]
		if e.src < 0 || epg[e.src] {
			continue
		}
		meta := &l.lists[e.src][e.at]
		video, ok := listingVideo(*meta, now, time.Local)
		if !ok {
			continue
		}
		channel := &described[n]
		program, ok := programItem(channel, video, "")
		if !ok || !program.EndDate.After(first) || !program.StartDate.Before(daysEnd) || seen[program.ID] ||
			!program.EndDate.After(from) || !program.StartDate.Before(to) || !keep(program) {
			continue
		}
		seen[program.ID] = true
		listings = append(listings, program)
		records = append(records, record{ID: program.ID, Key: programKey(channel.StremioID, programmeID(video)), Kind: KindProgram,
			Parent: &channel.ID, Channel: channel.StremioID, Video: &video, Confined: v.channels[e.src].addon.confined})
	}
	// The twins of a listing of each programme once (see livetwins.go):
	// which of them carries its guide channel's programmes is decided for
	// the channels a part of the listing reads only.
	var shared *twins
	if q.OneTwin {
		if shared, err = s.twinsOf(ctx, v, user, byStremioID, native, q.First); err != nil {
			return nil, err
		}
	}
	// The channels Polyfin airs have programmes over the days the guides
	// span.
	airsFrom, airsTo := from, to
	if airsFrom.Before(first) {
		airsFrom = first
	}
	if airsTo.After(last) {
		airsTo = last
	}
	// listed lists the programmes of channels, a part of byStremioID: their
	// Native EPG programmes, then those of their XMLTV guides, then those of
	// their listings for the channels mapped to no XMLTV guide, then those
	// of the channels Polyfin airs. The XMLTV programmes of the channels
	// with Native EPG programmes, and of twins that leave theirs to
	// another, are not listed.
	listed := func(channels map[string]*Item, guideQuery GuideQuery) ([]Item, error) {
		var programs []Item
		for _, program := range natives {
			if _, ok := channels[program.Channel.StremioID]; ok {
				programs = append(programs, program)
			}
		}
		skip, err := shared.skip(ctx, channels, native)
		if err != nil {
			return nil, err
		}
		mapped, byID, err := s.guideMappings(ctx, v, channels, skip)
		if err != nil {
			return nil, err
		}
		var guided []Item
		if guideQuery.Limit <= 0 && to.Sub(from) <= airingSpan {
			guided, err = s.airingGuidePrograms(ctx, mapped, byID, guideQuery, keep)
		} else {
			guided, err = s.guidePrograms(ctx, mapped, byID, guideQuery, keep)
		}
		if err != nil {
			return nil, err
		}
		if !from.After(now) && to.After(now) && slices.ContainsFunc(v.channels, func(src source) bool { return src.guides > 1 }) {
			guided, err = s.fillGuideGaps(ctx, v, mapped, byID, guideQuery, guided, now, keep)
			if err != nil {
				return nil, err
			}
		}
		// A guide lists a programme once per channel and start: without
		// Native EPG programmes, a listing read in one go takes them as
		// they are, without copying them.
		if len(seen) == 0 && len(programs) == 0 && !(q.ByChannel && q.Limit > 0) {
			programs = guided
		} else {
			for _, program := range guided {
				if !seen[program.ID] {
					seen[program.ID] = true
					programs = append(programs, program)
				}
			}
		}
		if len(listings) > 0 {
			// A channel mapped to an XMLTV guide shows that guide, whatever
			// a limited read cut of it: its listing gives it no programme.
			for _, program := range listings {
				channel, ok := channels[program.Channel.StremioID]
				if !ok || skip[program.Channel.StremioID] {
					continue
				}
				if _, guided := mapped[channel.ID]; !guided {
					programs = append(programs, program)
				}
			}
		}
		return append(programs, s.virtualPrograms(v, channels, airsFrom, airsTo, keep)...), nil
	}
	var programs []Item
	if q.ByChannel && q.Limit > 0 {
		programs, err = firstChannelsPrograms(byStremioID, q, firstChannels, listed)
	} else {
		programs, err = listed(byStremioID, q)
	}
	if err != nil {
		return nil, err
	}
	sortPrograms(programs, q.ByChannel, q.First)
	if q.Limit > 0 && len(programs) > q.Limit {
		programs = programs[:q.Limit]
	}
	if !q.OneTwin && !q.ByChannel {
		channelRecords = l.fill(read, programs)
	}
	// Only the Native EPG programmes shown are kept, and the channels of
	// the programmes shown, which their programmes are found again by.
	shown := programs
	if q.Shown != nil {
		shown = q.Shown(programs)
	}
	// The identifiers of the programmes shown sort out the Native EPG
	// programmes to keep, when there are some.
	var listedIDs map[accounts.ID]bool
	if len(records) > 0 {
		listedIDs = make(map[accounts.ID]bool, len(shown))
	}
	channels := map[string]bool{}
	for i := range shown {
		if listedIDs != nil {
			listedIDs[shown[i].ID] = true
		}
		channels[shown[i].Channel.StremioID] = true
	}
	records = slices.DeleteFunc(records, func(r record) bool { return !listedIDs[r.ID] })
	for _, r := range channelRecords {
		if r.Meta != nil && channels[r.Meta.ID] {
			records = append(records, r)
		}
	}
	return s.overridden(programs), s.save(ctx, records)
}

// CompareChannelNumbers orders channel numbers, a tuner's "5.1" or a
// list's "104.5" after "5" or "104" and before "5.2" or "105".
func CompareChannelNumbers(a, b string) int {
	majorA, minorA, _ := strings.Cut(a, ".")
	majorB, minorB, _ := strings.Cut(b, ".")
	x, _ := strconv.Atoi(majorA)
	y, _ := strconv.Atoi(majorB)
	if x != y {
		return x - y
	}
	x, _ = strconv.Atoi(minorA)
	y, _ = strconv.Atoi(minorB)
	return x - y
}

// programmeID identifies a programme within its channel: by the addon's
// identifier, which the Native EPG requires, else by its start.
func programmeID(video stremio.Video) string {
	return cmp.Or(video.ID, video.StartTime)
}

// programItem describes a programme of a channel's guide, with the title
// of its episode when the guide gives one. A video is a programme when it
// has a start and a later end. The programmes of a channel share its
// item, which nothing changes in place.
func programItem(channel *Item, video stremio.Video, episodeTitle string) (Item, bool) {
	start, end := parseDate(video.StartTime), parseDate(video.EndTime)
	return timedProgram(channel, video, episodeTitle, start, end)
}

// timedProgram also accepts XMLTV times already decoded by the database.
func timedProgram(channel *Item, video stremio.Video, episodeTitle string, start, end *time.Time) (Item, bool) {
	if start == nil || end == nil || !end.After(*start) {
		return Item{}, false
	}
	item := Item{
		ID:                itemID(programKey(channel.StremioID, programmeID(video))),
		Kind:              KindProgram,
		Name:              video.DisplayName(),
		ParentID:          channel.ID,
		Overview:          video.Overview,
		Genres:            slices.Clip(video.Genres),
		StartDate:         start,
		EndDate:           end,
		Runtime:           end.Sub(*start),
		Images:            Images{Primary: video.Thumbnail},
		IndexNumber:       video.EpisodeNumber(),
		ParentIndexNumber: int(video.Season),
		Available:         true,
		StremioType:       channel.StremioType,
		StremioID:         channel.StremioID,
		Channel:           channel,
		EpisodeTitle:      episodeTitle,
	}
	return item, true
}

// program describes a programme listed before, on one of the user's
// channels.
func (s *Service) program(ctx context.Context, v view, r record) (Item, error) {
	if r.Video == nil {
		return Item{}, ErrNotFound
	}
	stored, err := s.load(ctx, itemID(channelKey(r.Channel)))
	if err != nil {
		return Item{}, err
	}
	channel, err := s.channel(ctx, v, stored)
	if err != nil {
		return Item{}, err
	}
	program, ok := programItem(&channel, *r.Video, r.EpisodeTitle)
	if !ok {
		return Item{}, ErrNotFound
	}
	return program, nil
}

// programRef finds an XMLTV programme again: its channel's Stremio
// identifier, and the guide channel and start it has in the guide.
type programRef struct {
	channel string
	guide   accounts.ID
	xmltvID string
	start   time.Time
	gap     *guideGap
}

// rememberProgram keeps where the programme id listed is in its guide,
// for apps that open it (see programRefs).
func (s *Service) rememberProgram(id accounts.ID, ref programRef) { s.programRefs.Put(id, ref) }

// guideState sums up what an identifier is searched in among the guides'
// programmes: each guide's current download, and the channels mapped to
// them, which a mapping made or changed moves.
func (s *Service) guideState(ctx context.Context) (string, error) {
	var state string
	err := s.db.QueryRow(ctx, `SELECT (SELECT count(*) || ':' || coalesce(string_agg(id::text || '@' || generation, ',' ORDER BY id), '')
		FROM live_guides) || '|' || (SELECT count(*) || ':' || coalesce(max(xmin::text::bigint), 0) FROM live_guide_maps)`).Scan(&state)
	return state, err
}

// unsavedProgram describes an XMLTV programme of one of the user's
// channels by its identifier, which no item keeps: from the programmes
// listed lately, else from the index of the guides' programmes of the
// channels mapped to one, built again once a download or a mapping
// changed them (see programIndex). An identifier of no programme is
// ErrNotFound.
func (s *Service) unsavedProgram(ctx context.Context, v view, id accounts.ID) (Item, error) {
	ref, ok := s.programRefs.Get(id)
	if !ok {
		state, err := s.guideState(ctx)
		if err != nil {
			return Item{}, err
		}
		table, err := s.programTable(ctx, state)
		if err != nil {
			return Item{}, err
		}
		if ref, ok = table.find(id); !ok {
			return Item{}, ErrNotFound
		}
	}
	stored, err := s.load(ctx, itemID(channelKey(ref.channel)))
	if err != nil {
		return Item{}, err
	}
	channel, err := s.channel(ctx, v, stored)
	if err != nil {
		return Item{}, err
	}
	p, err := s.guideProgramme(ctx, ref)
	if err != nil {
		return Item{}, err
	}
	program, ok := guideItem(&channel, p)
	if !ok || program.ID != id {
		return Item{}, ErrNotFound
	}
	s.rememberProgram(id, ref)
	return s.overriddenItem(program), nil
}

// ProgramArtwork returns the image of an XMLTV programme listed lately,
// which no item keeps, and whether downloading it is confined, as its
// channel's addon or its guide is (see guideConfined); that of a programme
// of a channel Polyfin airs is its title's. Other programmes are not
// searched for: images are served without credentials, and apps list the
// programmes they show.
func (s *Service) ProgramArtwork(ctx context.Context, id accounts.ID, imageType string) (string, bool, error) {
	if artwork, ok, err := s.virtualArtwork(ctx, id, imageType); ok {
		return artwork.URL, artwork.Confined, err
	}
	ref, ok := s.programRefs.Get(id)
	if !ok || !strings.EqualFold(imageType, "Primary") {
		return "", false, ErrNotFound
	}
	p, err := s.guideProgramme(ctx, ref)
	if err != nil {
		return "", false, err
	}
	if p.Icon == "" {
		return "", false, ErrNotFound
	}
	channel, err := s.load(ctx, itemID(channelKey(ref.channel)))
	confined := err != nil || channel.Confined
	if !confined {
		if confined, err = s.guideConfined(ctx, ref.guide); err != nil {
			return "", false, err
		}
	}
	return p.Icon, confined, nil
}

// guideProgramme reads the programme ref names in its guide's current
// download; none is ErrNotFound.
func (s *Service) guideProgramme(ctx context.Context, ref programRef) (xmltv.Programme, error) {
	var p xmltv.Programme
	err := s.db.QueryRow(ctx, `SELECT p.starts_at, p.ends_at, p.title, p.subtitle, p.description, p.categories, coalesce(p.season, 0),
		coalesce(p.episode, 0), p.icon, p.is_new, p.previously_shown
		FROM live_guide_programmes p JOIN live_guides g ON g.id = p.guide_id AND p.generation = g.generation
		WHERE p.guide_id = $1 AND p.xmltv_id = $2 AND p.starts_at = $3 LIMIT 1`, ref.guide, ref.xmltvID, ref.start).
		Scan(&p.Start, &p.Stop, &p.Title, &p.SubTitle, &p.Description, &p.Categories, &p.Season, &p.Episode, &p.Icon, &p.New, &p.PreviouslyShown)
	if errors.Is(err, pgx.ErrNoRows) {
		return xmltv.Programme{}, ErrNotFound
	}
	if ref.gap != nil {
		p.Start, p.Stop = ref.gap.start, ref.gap.end
	}
	return p, err
}

// SweepPrograms deletes the programmes kept as items that ended more than
// two days ago and that no timer or recording names: Native EPG programmes
// listed, and those of guides kept before they no longer were; and the
// Replay programmes no archive keeps any more, past maxReplayDays. Without
// any programme kept, as on a server without Live TV, it reads only the
// index of programmes. The kinds are written in the statements, so that
// the planner uses that index (see migration items_programmes).
func (s *Service) SweepPrograms(ctx context.Context) (int64, error) {
	var kept bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM items WHERE kind IN ('program', 'replay'))").Scan(&kept); err != nil || !kept {
		return 0, err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM items WHERE kind = 'program'
		AND CASE WHEN data->'video'->>'endTime' ~ '^\d{4}-\d\d-\d\dT\d\d:\d\d' THEN (data->'video'->>'endTime')::timestamptz < $1 ELSE false END
		AND id NOT IN (SELECT program_id FROM live_timers WHERE program_id IS NOT NULL
			UNION SELECT program_id FROM live_series_timers WHERE program_id IS NOT NULL
			UNION SELECT program_id FROM live_recordings WHERE program_id IS NOT NULL)`, s.now().Add(-48*time.Hour))
	if err != nil {
		return 0, err
	}
	replays, err := s.db.Exec(ctx, `DELETE FROM items WHERE kind = 'replay'
		AND CASE WHEN data->'video'->>'endTime' ~ '^\d{4}-\d\d-\d\dT\d\d:\d\d' THEN (data->'video'->>'endTime')::timestamptz < $1 ELSE true END`,
		s.now().AddDate(0, 0, -maxReplayDays))
	return tag.RowsAffected() + replays.RowsAffected(), err
}
