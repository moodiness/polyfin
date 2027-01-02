package iptv

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/drm"
	"github.com/moodiness/polyfin/internal/serverfile"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Codes of the reasons a list could not be fetched, which the admin app
// shows.
const (
	errorUnreachable    = "unreachable"
	errorPrivateNetwork = "private_network"
	errorTooLarge       = "too_large"
	errorMalformed      = "malformed"
	errorRateLimited    = "rate_limited"
	// A list that is a file of the server is missing or unreadable, or is
	// a member's (see ErrLocalFile).
	errorFileUnreadable = "file_unreadable"
	errorFileRefused    = "file_refused"
)

// Backoff is how long after its failures-th failure in a row a list or a
// guide is tried again: 5 minutes, 15 minutes, then every hour, never later
// than interval (LiveTvRefreshHours), and not before after (what the
// provider asked, through Retry-After).
func Backoff(failures int, interval, after time.Duration) time.Duration {
	steps := []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour}
	wait := steps[min(max(failures, 1), len(steps))-1]
	return max(min(wait, interval), after)
}

// failureCode is the code the admin app shows for a failed download.
func failureCode(err error) string {
	switch {
	case errors.Is(err, stremio.ErrPrivateNetwork):
		return errorPrivateNetwork
	case errors.Is(err, ErrTooLarge):
		return errorTooLarge
	case errors.Is(err, ErrInvalidList), errors.Is(err, ErrLoginRefused):
		return errorMalformed
	case errors.Is(err, ErrRateLimited):
		return errorRateLimited
	case errors.Is(err, serverfile.ErrMissing), errors.Is(err, serverfile.ErrUnreadable):
		return errorFileUnreadable
	case errors.Is(err, ErrLocalFile):
		return errorFileRefused
	default:
		return errorUnreachable
	}
}

// listFailureDetail adds only a status number or a fixed label to the
// warning. A network error's text can include account or server details.
func listFailureDetail(err error) slog.Attr {
	if status, ok := errors.AsType[downloadStatus](err); ok {
		return slog.Int("http_status", int(status))
	}
	if limited, ok := errors.AsType[*RateLimitError](err); ok && limited.Status != 0 {
		return slog.Int("http_status", limited.Status)
	}
	switch {
	case errors.Is(err, ErrLoginRefused):
		return slog.String("cause", "login_refused")
	case stremio.FailureOf(err) == stremio.FailureTimeout:
		return slog.String("cause", "timeout")
	case errors.Is(err, syscall.ECONNREFUSED):
		return slog.String("cause", "connection_refused")
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return slog.String("cause", "dns")
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return slog.String("cause", "certificate")
	}
	return slog.Attr{}
}

// Service stores the IPTV sources of the server and of each user, their
// line-ups, and answers the library's catalog, meta and stream requests for
// them.
type Service struct {
	db       *pgxpool.Pool
	addons   *addons.Store
	client   *stremio.Client
	logger   *slog.Logger
	settings func() accounts.Settings
	now      func() time.Time
	flight   singleflight.Group
	// limited tells, by source, whether its movies and episodes count
	// against its connections, as its last download or a read of it
	// told (see holdConnections).
	limited sync.Map
	// changed is told when a source's line-up changed (see OnChange).
	changed func(ctx context.Context, source accounts.ID)
	// retry is told of a channel whose streams an administrator asked to
	// try again (see UseRetry), nil until set.
	retry func(source, channel accounts.ID)
	// describe is told of a source whose titles are to be described with
	// the metadata addons once it changed (see UseDescribe), nil until
	// set.
	describe func(source accounts.ID)

	mu sync.Mutex
	// shown holds the channels each source shows, until its line-up
	// changes, and shownAt the index of each among them, by identifier.
	shown   map[accounts.ID][]stremio.Meta
	shownAt map[accounts.ID]map[string]int
	// groupDefs holds the channel groups until they change, groupGen
	// counting their changes; arranged holds where they put the server's
	// channels until a line-up, a group or the server's sources change,
	// arrangeGen counting those changes; unplaced holds the channels the
	// server's sources show as read, until their line-up changes (see
	// channelgroups.go).
	groupDefs  *groupSettings
	groupGen   uint64
	arranged   *arrangement
	arrangeGen uint64
	unplaced   map[accounts.ID][]stremio.Meta
	// agents holds each source's User-Agent (see streamAgent), until its
	// options change.
	agents map[accounts.ID]streamAgent
	// archives holds the days of the archive of each source's channels
	// that show and have one (see Archives), until its line-up changes.
	archives map[accounts.ID]map[string]int
	// lists holds the lists previews of new accounts downloaded, for
	// listCache, so that previewing again or adding the source does not
	// download the list again.
	lists map[string]cachedList
	// described holds each source's counts of its titles described, for
	// DescribedLately, until its titles or options change.
	described map[accounts.ID]countedDescriptions

	// pacer spaces the requests to each provider host: lists and
	// details (see Pacer).
	pacer *Pacer

	// descriptions keeps titles' descriptions decoded (see
	// descriptions.go).
	descriptions descriptions
	// groups keeps each source's groups of titles, under mu, while its
	// version stays the same, and groupReads the read of them under way
	// for each source, while one is (see groupOf).
	groups     map[accounts.ID]*sourceGroups
	groupReads map[accounts.ID]*groupRead
	// confirming asks in the background the details the copies of the
	// other libraries' titles need (see copies.go).
	confirming confirming

	// scans are the tuners' channel scans under way, followed every
	// scanPoll (see Scan); tunerPort and tunerAddresses are where
	// discovery asks (see UseTunerDiscovery).
	scans          scans
	scanPoll       time.Duration
	tunerPort      int
	tunerAddresses []string
}

// listCache is how long the list a preview downloaded is kept, at most
// maxCachedLists of them.
const (
	listCache      = 5 * time.Minute
	maxCachedLists = 4
)

type cachedList struct {
	list downloaded
	at   time.Time
}

// fetchCached downloads the parts want names of an account, where it is
// (see located), taking those a preview downloaded within listCache; keep
// caches what it downloads.
func (s *Service) fetchCached(ctx context.Context, account Account, confined bool, known addons.Network, want parts, keep bool) (downloaded, error) {
	key := fmt.Sprint(account.Kind, "\x00", account.URL, "\x00", account.Server, "\x00", account.Username, "\x00", account.Password, "\x00",
		account.UserAgent, "\x00", confined)
	s.mu.Lock()
	for k, list := range s.lists {
		if s.now().Sub(list.at) > listCache {
			delete(s.lists, k)
		}
	}
	cached, ok := s.lists[key]
	s.mu.Unlock()
	missing := want
	if ok {
		missing = want.missing(cached.list.got)
	}
	if !missing.any() {
		return cached.list, nil
	}
	fetched, err := s.located(ctx, account, confined, known, missing)
	if err != nil {
		return downloaded{}, err
	}
	if ok {
		fetched.merge(cached.list)
	}
	if !keep {
		return fetched, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.lists[key]; !ok && len(s.lists) >= maxCachedLists {
		oldest := ""
		for k, list := range s.lists {
			if oldest == "" || list.at.Before(s.lists[oldest].at) {
				oldest = k
			}
		}
		delete(s.lists, oldest)
	}
	s.lists[key] = cachedList{list: fetched, at: s.now()}
	return fetched, nil
}

// New returns the IPTV service. settings gives LiveTvRefreshHours, read
// whenever lists due are looked for.
func New(db *pgxpool.Pool, store *addons.Store, client *stremio.Client, logger *slog.Logger, settings func() accounts.Settings) *Service {
	return &Service{db: db, addons: store, client: client, logger: logger, settings: settings, now: time.Now,
		shown: map[accounts.ID][]stremio.Meta{}, shownAt: map[accounts.ID]map[string]int{}, unplaced: map[accounts.ID][]stremio.Meta{},
		agents: map[accounts.ID]streamAgent{}, archives: map[accounts.ID]map[string]int{}, lists: map[string]cachedList{}, pacer: Hosts,
		described: map[accounts.ID]countedDescriptions{}}
}

// OnChange sets what is told, after the change, that a source's line-up
// changed its channels: a refresh, new options. The library maps the
// line-up's channels to its guides again. It is called before the service
// is used.
func (s *Service) OnChange(changed func(ctx context.Context, source accounts.ID)) {
	s.changed = changed
}

// UseRetry sets what is told of a channel of a source, by its item
// identifier, whose streams an administrator asked to try again (see
// ForgetStreamHealth), so that those that failed to play are tried again
// at once (see playback.Service.RetryItem). It is called before the
// service is used.
func (s *Service) UseRetry(retry func(source, channel accounts.ID)) { s.retry = retry }

// UseDescribe sets what is told of a source that describes its titles
// with the metadata addons after each download (see
// Options.DescribeAfterDownload), once its list was downloaded, or its
// options or groups changed: the library describes those that need it,
// in the background (see library.Service.QueueTitleDescriptions). It is
// called before the service is used.
func (s *Service) UseDescribe(describe func(source accounts.ID)) { s.describe = describe }

// NewSource is an IPTV source to add: its name, its account, the XMLTV
// guide of its catalog (empty for none), its import options (nil for the
// defaults), and, for a server source, who uses it (see addons.UsedBy).
type NewSource struct {
	Name    string
	Account Account
	Guide   string
	Options *OptionsPatch
	UsedBy  addons.UsedBy
}

// OptionsPatch changes import options: nil fields keep their values.
type OptionsPatch struct {
	Categories   *string   `json:"categories"`
	Channels     *string   `json:"channels"`
	Excluded     *[]string `json:"excluded"`
	NewChannels  *bool     `json:"newChannels"`
	Numbering    *string   `json:"numbering"`
	LiveTv       *bool     `json:"liveTv"`
	Movies       *bool     `json:"movies"`
	Series       *bool     `json:"series"`
	VODExcluded  *[]string `json:"vodExcluded"`
	VODLibraries *string   `json:"vodLibraries"`
	Enrichment   *bool     `json:"enrichment"`
	// MetadataNames names the titles after the metadata addons that
	// describe them (see titlenames.go).
	MetadataNames *bool `json:"metadataNames"`
	// DescribeAfterDownload describes, after each successful download,
	// the titles that need it with the metadata addons, in the background
	// (see titledescriptions.go).
	DescribeAfterDownload *bool `json:"describeAfterDownload"`
	// TitleVersions groups an Xtream account's titles of the same TMDB id
	// (see groups.go).
	TitleVersions *bool `json:"titleVersions"`
	// LibraryVersions offers an Xtream account's movies and episodes as
	// versions of the same titles in the other libraries (see copies.go).
	LibraryVersions *bool `json:"libraryVersions"`
	// FavoritesOnly keeps only the channels marked favorite on a tuner.
	FavoritesOnly *bool `json:"favoritesOnly"`
	// NewChannelGroups are the patterns of the provider groups whose new
	// channels and categories arrive turned on, all of them while empty
	// (see groupPattern).
	NewChannelGroups *[]string `json:"newChannelGroups"`
}

// apply returns options with patch applied, checked.
func (o Options) apply(patch *OptionsPatch) (Options, error) {
	if patch != nil {
		set := func(field *string, value *string) {
			if value != nil {
				*field = *value
			}
		}
		turn := func(field *bool, value *bool) {
			if value != nil {
				*field = *value
			}
		}
		set(&o.Categories, patch.Categories)
		set(&o.Channels, patch.Channels)
		set(&o.Numbering, patch.Numbering)
		set(&o.VODLibraries, patch.VODLibraries)
		if patch.Excluded != nil {
			o.Excluded = *patch.Excluded
		}
		if patch.VODExcluded != nil {
			o.VODExcluded = *patch.VODExcluded
		}
		if patch.NewChannelGroups != nil {
			o.NewChannelGroups = *patch.NewChannelGroups
		}
		turn(&o.NewChannels, patch.NewChannels)
		turn(&o.LiveTv, patch.LiveTv)
		turn(&o.Movies, patch.Movies)
		turn(&o.Series, patch.Series)
		turn(&o.Enrichment, patch.Enrichment)
		turn(&o.MetadataNames, patch.MetadataNames)
		turn(&o.DescribeAfterDownload, patch.DescribeAfterDownload)
		turn(&o.TitleVersions, patch.TitleVersions)
		turn(&o.LibraryVersions, patch.LibraryVersions)
		turn(&o.FavoritesOnly, patch.FavoritesOnly)
	}
	if o.Excluded == nil {
		o.Excluded = []string{}
	}
	if o.VODExcluded == nil {
		o.VODExcluded = []string{}
	}
	if o.NewChannelGroups == nil {
		o.NewChannelGroups = []string{}
	}
	return o, o.check()
}

// LineupCounts count a source's line-up: its categories, those enabled;
// its channels, those enabled, those apps show (enabled, in an enabled
// category, with an enabled stream, Show in apps on); those mapped to a
// guide channel or not; and those apps show that have an archive (see
// Archives).
type LineupCounts struct {
	Categories, EnabledCategories            int
	Channels, EnabledChannels, ShownChannels int
	Mapped, Unmapped                         int
	Archived                                 int
}

// Source describes an IPTV source: its addon, how many entries its list
// has, how its last fetch went (FetchedAt is the last success, CheckedAt
// the last attempt, Error the code of the last failure, Failures the
// number of consecutive failures and NextAt the next try), its import
// options and its line-up's counts.
type Source struct {
	Addon     addons.Addon
	Channels  int
	CheckedAt *time.Time
	FetchedAt *time.Time
	NextAt    *time.Time
	Failures  int
	Error     string
	// MaxConnections is how many streams the account may play at once,
	// as an Xtream server says; nil when unknown, 0 for no limit.
	MaxConnections *int
	// UserAgent is the one its administrator set for its list and
	// streams, empty for the default (see Account).
	UserAgent string
	Options   Options
	Lineup    LineupCounts
	VOD       VODCounts
	// Tuner describes a tuner, nil for another source.
	Tuner *TunerState
}

// Add fetches an account's channel list and adds it to the scope as an
// IPTV source, its live TV catalog enabled, with its guide and its line-up
// made by its options. confined tells a member's source, of a user's own
// scope when the user is no administrator: it is kept on public
// addresses, for good. Any other is read where it is, which the source
// keeps (see located). A tuner named nothing takes the name it gives
// itself.
func (s *Service) Add(ctx context.Context, scope addons.Scope, source NewSource, confined bool) (addons.Addon, error) {
	tuner := source.Account.Kind == addons.KindHDHomeRun
	name, err := validName(source.Name)
	if err != nil && !(tuner && strings.TrimSpace(source.Name) == "") {
		return addons.Addon{}, err
	}
	address, err := source.Account.address()
	if err != nil {
		return addons.Addon{}, err
	}
	agent, err := validUserAgent(source.Account.UserAgent)
	if err != nil || tuner && agent != "" {
		return addons.Addon{}, ErrInvalidUserAgent
	}
	guide := strings.TrimSpace(source.Guide)
	if guide != "" {
		if _, file := serverfile.Path(guide); file && confined {
			return addons.Addon{}, ErrLocalFile
		}
		if guide, err = addons.GuideSource(guide); err != nil {
			return addons.Addon{}, err
		}
	}
	options, err := DefaultOptions().apply(source.Options)
	if err == nil {
		err = options.checkKind(source.Account.Kind)
	}
	if err != nil {
		return addons.Addon{}, err
	}
	account := accountOf(source.Account.Kind, address)
	account.UserAgent = agent
	list, err := s.fetchCached(ctx, account, confined, "", partsOf(options), false)
	if err != nil {
		return addons.Addon{}, err
	}
	if tuner {
		if name == "" {
			name, _ = validName(cmp.Or(list.tuner.FriendlyName, list.tuner.ModelNumber, "HDHomeRun"))
		}
		if err := s.tunerTaken(ctx, list.tuner.DeviceID, nil); err != nil {
			return addons.Addon{}, err
		}
	}
	if source.UsedBy.Listed && scope.Owner != nil {
		return addons.Addon{}, addons.ErrInvalidUsedBy
	}
	usedBy := addons.UsedBy{Groups: []accounts.ID{}, Users: []accounts.ID{}}
	at := s.now()
	addon, err := s.addons.Create(ctx, scope, source.Account.Kind, address,
		func(id accounts.ID) stremio.Manifest { return manifest(id, source.Account.Kind, name, options, nil) },
		func(tx pgx.Tx, addon addons.Addon) error {
			if _, err := tx.Exec(ctx, "INSERT INTO iptv_sources (addon_id, "+optionColumns+", user_agent) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)",
				append(append([]any{addon.ID}, options.values()...), agent)...); err != nil {
				return err
			}
			if guide != "" {
				if _, err := tx.Exec(ctx, `INSERT INTO live_guides (addon_id, catalog_type, catalog_id, position, url)
					SELECT addon_id, catalog_type, catalog_id, 1, $2 FROM libraries WHERE addon_id = $1 AND catalog_type = 'tv'`, addon.ID,
					s.addons.SealGuide(guide)); err != nil {
					return err
				}
			}
			if err := s.stored(ctx, tx, addon, list, at); err != nil {
				return err
			}
			if err := s.reconcile(ctx, tx, addon.ID, at); err != nil || !source.UsedBy.Listed {
				return err
			}
			stored, err := addons.WriteUsedBy(ctx, tx, addon.ID, source.UsedBy)
			usedBy = stored
			return err
		})
	if err != nil {
		return addons.Addon{}, err
	}
	addon.UsedBy, addon.Network = usedBy, list.network
	s.analyzeTitles(ctx)
	s.forget(addon.ID)
	// Its titles are known: a source that describes them after each
	// download describes them now.
	s.describeChanged(ctx, addon.ID)
	return addon, nil
}

// Changes are what Update changes of a source: its name, its account, its
// User-Agent (Account's is not read) and its import options.
type Changes struct {
	Name      *string
	Account   *Account
	UserAgent *string
	Options   *OptionsPatch
}

// Update changes a source of the scope. A new account, or a new
// User-Agent, is fetched first, and kept only if its list could be read.
// New options, or a new list, reconcile the line-up at once.
func (s *Service) Update(ctx context.Context, scope addons.Scope, id accounts.ID, changes Changes, confined bool) error {
	current, err := s.source(ctx, scope, id)
	if err != nil {
		return err
	}
	addon := current.Addon
	name, address := addon.Manifest.Name, addon.ManifestURL
	if changes.Name != nil {
		if name, err = validName(*changes.Name); err != nil {
			return err
		}
	}
	options, err := current.Options.apply(changes.Options)
	if err == nil {
		err = options.checkKind(addon.Kind)
	}
	if err != nil {
		return err
	}
	agent := current.UserAgent
	if changes.UserAgent != nil {
		agent, err = validUserAgent(*changes.UserAgent)
		if err != nil || addon.Tuner() && agent != "" {
			return ErrInvalidUserAgent
		}
	}
	var list downloaded
	refetched := changes.Account != nil || agent != current.UserAgent
	if refetched {
		account, known := accountOf(addon.Kind, address), addon.Network
		if changes.Account != nil {
			account = *changes.Account
			account.Kind = addon.Kind
			// What an Xtream account's edit leaves out keeps its current
			// value: the server, the username and the password, each. An
			// address alone is a playlist's, and gives an account nothing.
			if account.Kind == addons.KindXtream {
				left := func(value string) bool { return strings.TrimSpace(value) == "" }
				if left(account.Server) && left(account.Username) && left(account.Password) {
					return ErrInvalidAddress
				}
				kept := accountOf(addon.Kind, addon.ManifestURL)
				if left(account.Server) {
					account.Server = kept.Server
				}
				if left(account.Username) {
					account.Username = kept.Username
				}
				if left(account.Password) {
					account.Password = kept.Password
				}
			}
			if address, err = account.address(); err != nil {
				return err
			}
			account, known = accountOf(addon.Kind, address), ""
		}
		account.UserAgent = agent
		if list, err = s.located(ctx, account, confined, known, partsOf(options)); err != nil {
			return err
		}
		if list.tuner != nil {
			if err := s.tunerTaken(ctx, list.tuner.DeviceID, &id); err != nil {
				return err
			}
		}
	} else if addon.Kind == addons.KindXtream {
		// The parts of an Xtream account turned on are downloaded first;
		// those of an M3U playlist were stored with it. Turning library
		// versions on downloads the movies and series again, for what
		// matching reads of their names (see copies.go).
		need := partsOf(options).missing(partsOf(current.Options))
		if options.LibraryVersions && !current.Options.LibraryVersions {
			need.movies, need.series = options.Movies, options.Series
		}
		if need.any() {
			account := accountOf(addon.Kind, address)
			account.UserAgent = agent
			if list, err = s.fetchCached(ctx, account, confined, addon.Network, need, false); err != nil {
				return err
			}
		}
	}
	at := s.now()
	_, err = s.addons.Update(ctx, scope, id, addon.Kind, address, renamed(addon.Manifest, name), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE iptv_sources SET ("+optionColumns+", user_agent) = ($2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19) WHERE addon_id = $1",
			append(append([]any{id}, options.values()...), agent)...); err != nil {
			return err
		}
		if err := s.stored(ctx, tx, addon, list, at); err != nil {
			return err
		}
		if refetched || changes.Options != nil {
			return s.reconcile(ctx, tx, id, at)
		}
		return nil
	})
	if err == nil && (refetched || changes.Options != nil) {
		s.analyzeTitles(ctx)
		s.lineupChanged(ctx, id)
	}
	s.forget(id)
	return err
}

// checkKind checks options against the kind of source they are of: a tuner
// has live channels only, only a tuner keeps its favorites alone, and only
// an Xtream account's titles give the TMDB ids versions are grouped by,
// the TMDB or IMDb ids its titles are described by in the background,
// and the details that confirm a copy of another library's title.
func (o Options) checkKind(kind string) error {
	tuner := kind == addons.KindHDHomeRun
	if tuner && (o.Movies || o.Series || !o.LiveTv) || !tuner && o.FavoritesOnly ||
		kind != addons.KindXtream && (o.TitleVersions || o.DescribeAfterDownload || o.LibraryVersions) {
		return ErrInvalidOptions
	}
	return nil
}

// ErrTunerAdded reports a tuner that is a source already.
var ErrTunerAdded = errors.New("the tuner is a source already")

// tunerTaken reports ErrTunerAdded when another source than self is the
// tuner of device: its tuners would be counted twice.
func (s *Service) tunerTaken(ctx context.Context, device string, self *accounts.ID) error {
	if device == "" {
		return nil
	}
	var taken bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM iptv_sources i JOIN addons a ON a.id = i.addon_id
		WHERE a.kind = $1 AND i.tuner_device = $2 AND a.id IS DISTINCT FROM $3)`, addons.KindHDHomeRun, device, self).Scan(&taken)
	if err == nil && taken {
		err = ErrTunerAdded
	}
	return err
}

// interval is how long a list or guide fetched is kept: the settings'
// LiveTvRefreshHours.
func (s *Service) interval() time.Duration {
	return time.Duration(s.settings().LiveTvRefreshHours) * time.Hour
}

// Due reports whether a list or guide last tried at checked is due at now:
// at retry after a failure, else once interval passed.
func Due(checked, retry *time.Time, interval time.Duration, now time.Time) bool {
	switch {
	case retry != nil:
		return !now.Before(*retry)
	case checked != nil:
		return now.Sub(*checked) >= interval
	}
	return true
}

// lineupChanged forgets a source's shown channels and tells OnChange,
// then UseDescribe while the source describes its titles after each
// download.
func (s *Service) lineupChanged(ctx context.Context, source accounts.ID) {
	s.forget(source)
	if s.changed != nil {
		s.changed(ctx, source)
	}
	s.describeChanged(ctx, source)
}

// Refresh fetches a source's list again now and reconciles its line-up.
// How it went is stored with the source; the error is only for an
// unknown source or the database.
func (s *Service) Refresh(ctx context.Context, scope addons.Scope, id accounts.ID, confined bool) error {
	// Check ownership before joining a download. The counts for the
	// source page are only needed once the download has finished.
	addon, err := s.addons.InScope(ctx, scope, id)
	if err != nil {
		return err
	}
	if !addon.IPTV() {
		return addons.ErrNotFound
	}
	return s.refresh(ctx, addon, confined, nil)
}

// listCheck identifies the last attempt seen by a scheduled check. While
// it works through the list, another refresh may finish for this source.
type listCheck struct {
	checked  *time.Time
	failures int
}

// RefreshDue fetches the lists not fetched for the settings'
// LiveTvRefreshHours, or whose failure's backoff ended (see Backoff), or
// every list when all is set, one after the other, of the enabled sources
// of every scope. A list that is a file of the server is read again as
// soon as it changed, or became unreadable (see serverfile.Changed). A
// source that does not tell yet where it is (see addons.Network) is due
// too, unless its last fetch failed: its list tells it.
func (s *Service) RefreshDue(ctx context.Context, all bool) error {
	rows, err := s.db.Query(ctx, `SELECT a.id, a.kind, a.manifest_url, coalesce(a.manifest->>'name', ''), a.refreshed_at,
		coalesce(a.name, ''), coalesce(a.network, ''), i.checked_at, i.failures, i.next_try_at, i.error
		FROM iptv_sources i JOIN addons a ON a.id = i.addon_id WHERE a.enabled`)
	if err != nil {
		return err
	}
	type due struct {
		addon   addons.Addon
		check   listCheck
		failure string
		now     bool
	}
	var list []due
	var d due
	var retry, checked *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&d.addon.ID, &d.addon.Kind, &d.addon.ManifestURL, &d.addon.Manifest.Name,
		&d.addon.RefreshedAt, &d.addon.ChosenName, &d.addon.Network, &checked, &d.check.failures, &retry, &d.failure}, func() error {
		// A list whose address the key cannot decrypt is not fetched: it
		// counts as not set (see addons.Sealing).
		if d.addon.ManifestURL = s.addons.OpenAddress(d.addon.ManifestURL); d.addon.ManifestURL == "" {
			return nil
		}
		d.now = all || Due(checked, retry, s.interval(), s.now()) || d.addon.Network == "" && retry == nil
		if _, file := serverfile.Path(d.addon.ManifestURL); !d.now && !file {
			return nil
		}
		// The time is copied: the next row is scanned where it is.
		d.check.checked = nil
		if checked != nil {
			d.check.checked = new(*checked)
		}
		list = append(list, d)
		return nil
	}); err != nil {
		return err
	}
	for _, d := range list {
		if !d.now && !serverfile.Changed(d.addon.ManifestURL, d.check.checked, d.failure == errorFileUnreadable) {
			continue
		}
		if err := s.refresh(ctx, d.addon, false, &d.check); err != nil {
			return err
		}
	}
	return nil
}

// refresh fetches a source's list, stores it and reconciles the line-up,
// once at a time for each source; a failure keeps the last list. confined
// tells a member's source; any other is read where it is, which the list
// tells again (see located).
func (s *Service) refresh(ctx context.Context, addon addons.Addon, confined bool, queued *listCheck) error {
	_, err, _ := s.flight.Do(addon.ID.String(), func() (any, error) {
		// Read just the parts to import, the User-Agent and the current
		// schedule. An edit changes refreshed_at, even on a new account
		// with the same source ID.
		account := accountOf(addon.Kind, addon.ManifestURL)
		var want parts
		var member, enabled bool
		var last listCheck
		err := s.db.QueryRow(ctx, `SELECT i.live_tv, i.movies, i.series, i.user_agent, i.checked_at, i.failures,
			a.enabled, `+addons.MemberSQL("a")+` FROM iptv_sources i JOIN addons a ON a.id = i.addon_id
			WHERE a.id = $1 AND a.refreshed_at = $2`, addon.ID, addon.RefreshedAt).
			Scan(&want.live, &want.movies, &want.series, &account.UserAgent, &last.checked, &last.failures, &enabled, &member)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if queued != nil && (!enabled || queued.failures != last.failures || !sameCheck(queued.checked, last.checked)) {
			return nil, nil
		}
		at := s.now()
		list, err := s.located(ctx, account, confined || member, addon.Network, want)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		recordFailure := func(err error) error {
			code := failureCode(err)
			var after time.Duration
			if limited, ok := errors.AsType[*RateLimitError](err); ok {
				after = limited.RetryAfter
			}
			failed := s.now()
			wait := Backoff(last.failures+1, s.interval(), after)
			// Lock the addon first, as Update does. A plain join would
			// still see the old account if its edit committed while this
			// statement waited to write the source.
			tag, saveErr := s.db.Exec(ctx, `UPDATE iptv_sources SET checked_at = $2, error = $3, failures = failures + 1, next_try_at = $4
				WHERE addon_id = (SELECT id FROM addons WHERE id = $1 AND refreshed_at = $5 FOR UPDATE)`,
				addon.ID, failed, code, failed.Add(wait), addon.RefreshedAt)
			if saveErr == nil && tag.RowsAffected() != 0 {
				s.logger.Warn("An IPTV channel list could not be fetched", "source", addon.LogName(), "reason", code,
					listFailureDetail(err), "retry", wait.Round(time.Second))
			}
			return saveErr
		}
		if err != nil {
			return nil, recordFailure(err)
		}
		// A provider may answer after the source has been edited. Lock
		// in the same order as Update and keep the new account's list.
		var current bool
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM addons WHERE id = $1 AND refreshed_at = $2 FOR UPDATE)",
				addon.ID, addon.RefreshedAt).Scan(&current); err != nil || !current {
				return err
			}
			if err := s.stored(ctx, tx, addon, list, at); err != nil {
				return err
			}
			return s.reconcile(ctx, tx, addon.ID, at)
		})
		// A list rejected on import has rolled back. Give that source
		// the usual retry without interrupting the rest of RefreshDue.
		if errors.Is(err, ErrInvalidList) {
			return nil, recordFailure(err)
		}
		if err == nil && current {
			s.analyzeTitles(ctx)
			s.lineupChanged(ctx, addon.ID)
		}
		return nil, err
	})
	return err
}

func sameCheck(a, b *time.Time) bool {
	return a == b || a != nil && b != nil && a.Equal(*b)
}

// storeDownload stores the parts a download brought: its list's entries,
// an Xtream account's movies and series.
func storeDownload(ctx context.Context, tx pgx.Tx, source accounts.ID, list downloaded, at time.Time) error {
	if list.got.live {
		if err := storeList(ctx, tx, source, list.entries); err != nil {
			return err
		}
	}
	if list.got.any() {
		// Enabling another part of an Xtream account can fetch just that
		// part. Only a download covering all enabled lists can clear a
		// pending retry or postpone their next refresh.
		if _, err := tx.Exec(ctx, `UPDATE iptv_sources SET checked_at = $2, fetched_at = $2, error = '', failures = 0, next_try_at = NULL
			WHERE addon_id = $1 AND (NOT live_tv OR $3) AND (NOT movies OR $4) AND (NOT series OR $5)`,
			source, at, list.got.live, list.got.movies, list.got.series); err != nil {
			return err
		}
	}
	if list.tuner != nil {
		if err := storeTuner(ctx, tx, source, *list.tuner); err != nil {
			return err
		}
	}
	if !list.xtream {
		return nil
	}
	if list.connections != nil {
		if _, err := tx.Exec(ctx, "UPDATE iptv_sources SET max_connections = $2 WHERE addon_id = $1", source, *list.connections); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE iptv_sources SET timezone = $2 WHERE addon_id = $1", source, list.timezone); err != nil {
		return err
	}
	if list.got.movies {
		if err := storeTitles(ctx, tx, source, typeMovie, list.movies, nil); err != nil {
			return err
		}
	}
	if list.got.series {
		if err := storeTitles(ctx, tx, source, typeSeries, list.series, nil); err != nil {
			return err
		}
	}
	return nil
}

// storeList stores a source's list in place of the last,
// writing only the entries that changed (see writeChanged), each keeping
// its place among the others when it can (see keptOrder).
func storeList(ctx context.Context, tx pgx.Tx, source accounts.ID, entries []Entry) error {
	stored, err := formerPositions(ctx, tx, "SELECT key, position FROM iptv_entries WHERE addon_id = $1", source)
	if err != nil {
		return err
	}
	keys := make([]string, len(entries))
	former := make([]float64, len(entries))
	seen := make(entryKeys, len(entries))
	for i, e := range entries {
		key := seen.unique(entryKey(e))
		keys[i], former[i] = key, stored[key]
	}
	positions := keptOrder(former)
	rows := make([][]any, 0, len(entries))
	for i, e := range entries {
		headers := e.Headers
		if headers == nil {
			headers = map[string]string{}
		}
		var number *int
		if e.Number > 0 {
			number = &e.Number
		}
		kind := cmp.Or(e.Kind, kindLive)
		var season, episode *int
		if kind == KindEpisode {
			season, episode = &e.Season, &e.Episode
		}
		rows = append(rows, []any{source, keys[i], positions[i], e.Name, number, e.Logo, e.Group, e.GuideID, e.URL, headers, kind, e.Series, season, episode,
			e.Catchup.Type, e.Catchup.Days, e.Catchup.Source, e.GuideNumber, e.Favorite, e.Protection})
	}
	return writeChanged(ctx, tx, "iptv_entries", 2, []string{"addon_id", "key", "position", "name", "number", "logo", "group_title", "guide_id", "url",
		"headers", "kind", "series_name", "season", "episode", "catchup", "catchup_days", "catchup_source", "guide_number", "favorite", "protection"},
		rows, len(stored), "t.addon_id = $1", source)
}

// entryKeys remembers the last suffix assigned to each key. A provider
// can also supply a suffixed key, so skip any already in use.
type entryKeys map[string]int

func (keys entryKeys) unique(base string) string {
	n := keys[base]
	if n == 0 {
		keys[base] = 1
		return base
	}
	for {
		n++
		key := base + "-" + strconv.Itoa(n)
		if keys[key] == 0 {
			keys[base], keys[key] = n, 1
			return key
		}
	}
}

// entryKey identifies an entry within its source: by the provider's own
// identifier, else by its name, group and guide identifier, which keep an
// entry's identity when its address, holding credentials, changes.
func entryKey(e Entry) string {
	if e.ID != "" {
		return e.ID
	}
	sum := sha256.Sum256([]byte(e.Name + "\x00" + e.Group + "\x00" + e.GuideID))
	return hex.EncodeToString(sum[:8])
}

// ensureLineup reconciles a source's line-up once, for a source added
// before line-ups existed.
func (s *Service) ensureLineup(ctx context.Context, source accounts.ID) error {
	var pending bool
	err := s.db.QueryRow(ctx, "SELECT lineup_at IS NULL FROM iptv_sources WHERE addon_id = $1", source).Scan(&pending)
	if errors.Is(err, pgx.ErrNoRows) {
		return addons.ErrNotFound
	}
	if err != nil || !pending {
		return err
	}
	_, err, _ = s.flight.Do("lineup "+source.String(), func() (any, error) {
		return nil, pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return s.reconcile(ctx, tx, source, s.now()) })
	})
	if err == nil {
		s.lineupChanged(ctx, source)
	}
	return err
}

// SourceHealth holds the status needed for the administrator's warnings.
type SourceHealth struct {
	Error, TunerFailure string
	NextTry             *time.Time
	HasVOD              bool
}

// SourceHealth reads every enabled source once for the server-wide health
// check. Counting channels, streams and titles belongs to the source page.
func (s *Service) SourceHealth(ctx context.Context) (map[accounts.ID]SourceHealth, error) {
	rows, err := s.db.Query(ctx, `SELECT i.addon_id, i.error, i.next_try_at, i.tuner_failure, i.movies OR i.series
		FROM iptv_sources i JOIN addons a ON a.id = i.addon_id WHERE a.enabled`)
	if err != nil {
		return nil, err
	}
	result := make(map[accounts.ID]SourceHealth)
	var id accounts.ID
	var status SourceHealth
	_, err = pgx.ForEachRow(rows, []any{&id, &status.Error, &status.NextTry, &status.TunerFailure, &status.HasVOD}, func() error {
		result[id] = status
		return nil
	})
	return result, err
}

// Source describes one of the scope's IPTV sources. While the channels of
// no group are left out, or channels are linked, the channels it shows
// are those of a server's source that apps list: placed by the groups,
// Show in apps on, and not left out as linked.
func (s *Service) Source(ctx context.Context, scope addons.Scope, id accounts.ID) (Source, error) {
	source, err := s.source(ctx, scope, id)
	if err != nil {
		return source, err
	}
	settings, err := s.channelGroupSettings(ctx)
	if err != nil || settings.ungrouped && !settings.linksActive() {
		return source, err
	}
	a, _, _, err := s.serverChannels(ctx)
	if err != nil {
		return Source{}, err
	}
	if a != nil && a.server[id] {
		shown := 0
		for i := range a.lists[id] {
			if !a.lists[id][i].Hidden {
				shown++
			}
		}
		source.Lineup.ShownChannels = shown
	}
	return source, nil
}

// shownSQL selects, joined as l with its category as c, the channels apps
// show: enabled, in an enabled category, with an enabled stream that Polyfin
// can play (see playableSQL). A channel whose every enabled stream names
// a DRM Polyfin does not support stays out of apps.
const shownSQL = `l.enabled AND c.enabled AND EXISTS (SELECT 1 FROM iptv_streams s
	LEFT JOIN iptv_entries e ON e.addon_id = s.addon_id AND e.key = s.key
	WHERE s.addon_id = l.addon_id AND s.channel_id = l.id AND s.enabled AND ` + playableSQL + `)`

// playableSQL tells a stream s, joined with its entry as e, whose list
// names no licence Polyfin cannot have (see drm.Protection.Unsupported). A
// custom stream has no entry, so names none.
const playableSQL = `coalesce(e.protection->>'license', '') IN ('', '` + drm.ClearKey + `')`

func (s *Service) source(ctx context.Context, scope addons.Scope, id accounts.ID) (Source, error) {
	list, err := s.addons.Addons(ctx, scope)
	if err != nil {
		return Source{}, err
	}
	index := slices.IndexFunc(list, func(a addons.Addon) bool { return a.ID == id && a.IPTV() })
	if index < 0 {
		return Source{}, addons.ErrNotFound
	}
	if err := s.ensureLineup(ctx, id); err != nil {
		return Source{}, err
	}
	source := Source{Addon: list[index]}
	o := &source.Options
	var retry *time.Time
	err = s.db.QueryRow(ctx, `SELECT checked_at, fetched_at, error, next_try_at, failures, max_connections, user_agent, `+optionColumns+`,
		(SELECT count(*) FROM iptv_entries WHERE addon_id = $1) FROM iptv_sources WHERE addon_id = $1`, id).
		Scan(append(append([]any{&source.CheckedAt, &source.FetchedAt, &source.Error, &retry, &source.Failures, &source.MaxConnections, &source.UserAgent}, o.fields()...),
			&source.Channels)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Source{}, addons.ErrNotFound
	}
	if err != nil {
		return Source{}, err
	}
	if retry != nil {
		source.NextAt = retry
	} else if source.CheckedAt != nil {
		next := source.CheckedAt.Add(s.interval())
		source.NextAt = &next
	}
	n := &source.Lineup
	// Count a channel once, even when different streams make it playable
	// and supply its archive. Only the channel page needs their order.
	const listed = `l.enabled AND c.enabled AND l.show_in_apps AND f.playable`
	err = s.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM iptv_categories WHERE addon_id = $1),
		(SELECT count(*) FROM iptv_categories WHERE addon_id = $1 AND enabled),
		count(*), count(*) FILTER (WHERE l.enabled), count(*) FILTER (WHERE `+listed+`),
		count(*) FILTER (WHERE m.guide_id IS NOT NULL), count(*) FILTER (WHERE `+listed+` AND f.archived)
		FROM iptv_lineup l JOIN iptv_categories c ON c.id = coalesce(l.moved_to, l.category_id)
		LEFT JOIN live_guide_maps m ON m.addon_id = l.addon_id AND m.catalog_type = 'tv' AND m.catalog_id = $2 AND m.channel_id = l.item_id
		LEFT JOIN (
			SELECT s.channel_id, bool_or(`+playableSQL+`) AS playable, bool_or(`+hasArchiveSQL+`) AS archived
			FROM iptv_streams s LEFT JOIN iptv_entries e ON e.addon_id = s.addon_id AND e.key = s.key
			WHERE s.addon_id = $1 AND s.enabled GROUP BY s.channel_id
		) f ON f.channel_id = l.id
		WHERE l.addon_id = $1`, id, catalogID).Scan(&n.Categories, &n.EnabledCategories, &n.Channels, &n.EnabledChannels, &n.ShownChannels, &n.Mapped,
		&n.Archived)
	n.Unmapped = n.Channels - n.Mapped
	if err != nil {
		return Source{}, err
	}
	source.VOD, err = s.vodCounts(ctx, id)
	if err == nil && source.Addon.Tuner() {
		t := &TunerState{Scan: s.scanState(id)}
		err = s.db.QueryRow(ctx, "SELECT tuner_device, tuner_model, tuner_failure, tuner_failed_at FROM iptv_sources WHERE addon_id = $1", id).
			Scan(&t.Device, &t.Model, &t.Failure, &t.FailedAt)
		source.Tuner = t
	}
	return source, err
}

// forget drops what is remembered of a source's channels and options,
// and the counts of its titles described (see DescribedLately), with
// where the channel groups put the server's channels.
func (s *Service) forget(source accounts.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.shown, source)
	delete(s.shownAt, source)
	delete(s.agents, source)
	delete(s.archives, source)
	delete(s.described, source)
	s.unarrange(source)
}

// channelColumns are what a channel's meta is made of, from l joined with
// its source as i and its category as c. A tuner's channel without a fixed
// number shows the tuner's ("5.1") while the source keeps the provider's.
const channelColumns = `l.id, coalesce(l.name, l.provider_name), coalesce(l.logo, l.provider_logo), l.description,
	coalesce(c.name, c.provider_name), coalesce(l.number, CASE WHEN i.numbering = 'provider' THEN l.provider_number END, 0), l.guide_id,
	CASE WHEN l.number IS NULL AND i.numbering = 'provider' THEN l.provider_guide_number ELSE '' END, c.key, l.show_in_apps`

const channelJoins = `FROM iptv_lineup l JOIN iptv_sources i ON i.addon_id = l.addon_id
	JOIN iptv_categories c ON c.id = coalesce(l.moved_to, l.category_id)`

type channelRow struct {
	id, name, logo, description, category, guide, guideNumber, group string
	number                                                           int
	show                                                             bool
}

func (c *channelRow) fields() []any {
	return []any{&c.id, &c.name, &c.logo, &c.description, &c.category, &c.number, &c.guide, &c.guideNumber, &c.group, &c.show}
}

func (c *channelRow) meta(prefix string) stremio.Meta {
	meta := stremio.Meta{ID: prefix + c.id, Type: "tv", Name: c.name, Logo: c.logo, Description: c.description, ChannelNumber: c.number, GuideID: c.guide,
		GuideNumber: c.guideNumber, ChannelGroup: c.group, ChannelGroupName: c.category, Hidden: !c.show}
	if c.category != "" {
		meta.Genres = stremio.Names{c.category}
	}
	return meta
}

// Only copy pointers as the list grows. A Meta is several times larger
// than a channelRow, so allocate the full catalog once its size is known.
func channelMetas(source accounts.ID, rows pgx.Rows) ([]stremio.Meta, error) {
	var row channelRow
	var channels []*channelRow
	_, err := pgx.ForEachRow(rows, row.fields(), func() error {
		channels = append(channels, new(row))
		return nil
	})
	if err != nil {
		return nil, err
	}
	p := prefix(source)
	metas := make([]stremio.Meta, len(channels))
	for i := range channels {
		metas[i] = channels[i].meta(p)
	}
	return metas, nil
}

// Channels lists the channels a source shows, in its line-up's order
// (category, then channel), as its live TV catalog's entries: their
// category is their genre, their number the fixed one, else the
// provider's unless the source numbers by place. The channels of the
// server's sources are placed by the channel groups, while there are some
// (see channelgroups.go): every enabled source of the server is then read
// at once.
func (s *Service) Channels(ctx context.Context, source accounts.ID) ([]stremio.Meta, error) {
	s.checkArrangement(ctx)
	s.mu.Lock()
	metas, ok := s.shown[source]
	s.mu.Unlock()
	if ok {
		return metas, nil
	}
	if err := s.ensureLineup(ctx, source); err != nil {
		return nil, err
	}
	settings, err := s.channelGroupSettings(ctx)
	if err != nil {
		return nil, err
	}
	if settings.active() {
		sources, _, err := s.serverSources(ctx)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(sources, func(a addons.Addon) bool { return a.ID == source }) {
			placed, err := s.arrange(ctx)
			if err != nil {
				return nil, err
			}
			if metas, ok := placed.lists[source]; ok {
				return metas, nil
			}
		}
	}
	result, err, _ := s.flight.Do("channels "+source.String(), func() (any, error) {
		s.mu.Lock()
		gen := s.arrangeGen
		metas, ok := s.unplaced[source]
		s.mu.Unlock()
		if !ok {
			var err error
			if metas, err = s.readChannels(ctx, source); err != nil {
				return nil, err
			}
		}
		s.mu.Lock()
		if s.arrangeGen == gen {
			s.keepShown(source, metas)
			s.unplaced[source] = metas
		}
		s.mu.Unlock()
		return metas, nil
	})
	if err != nil {
		return nil, err
	}
	return result.([]stremio.Meta), nil
}

// readChannels reads the channels a source shows, in line-up order, as no
// channel group places them.
func (s *Service) readChannels(ctx context.Context, source accounts.ID) ([]stremio.Meta, error) {
	rows, err := s.db.Query(ctx, "SELECT "+channelColumns+" "+channelJoins+" WHERE l.addon_id = $1 AND i.live_tv AND "+shownSQL+
		" ORDER BY c.position, l.sort, l.id", source)
	if err != nil {
		return nil, err
	}
	return channelMetas(source, rows)
}

// MappingChannels lists every channel of a source's line-up, shown or not,
// in line-up order, for mapping them to guide channels.
func (s *Service) MappingChannels(ctx context.Context, source accounts.ID) ([]stremio.Meta, error) {
	if err := s.ensureLineup(ctx, source); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, "SELECT "+channelColumns+" "+channelJoins+" WHERE l.addon_id = $1 ORDER BY c.position, l.sort, l.id", source)
	if err != nil {
		return nil, err
	}
	return channelMetas(source, rows)
}

// Logo finds the logo a line-up channel shows, by its item identifier,
// shown or not, so that the admin app shows every channel's: the
// administrator's, else the provider's. confined tells whether it is
// downloaded from public addresses only: the provider's as what its
// source names is (see addons.Addon.Confined); one chosen for the channel
// as who chose it may, a member's alone confined. A channel no line-up
// has is stremio.ErrNotFound.
func (s *Service) Logo(ctx context.Context, item accounts.ID) (string, bool, error) {
	var logo string
	var confined bool
	err := s.db.QueryRow(ctx, `SELECT coalesce(l.logo, l.provider_logo),
		CASE WHEN l.logo IS NOT NULL THEN `+addons.MemberSQL("a")+` ELSE `+addons.ConfinedSQL("a")+` END
		FROM iptv_lineup l JOIN addons a ON a.id = l.addon_id WHERE l.item_id = $1`, item).Scan(&logo, &confined)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, stremio.ErrNotFound
	}
	return logo, confined, err
}

// ChannelSource finds the source whose line-up has a channel, by its item
// identifier, shown or not. A channel no line-up has is
// stremio.ErrNotFound.
func (s *Service) ChannelSource(ctx context.Context, item accounts.ID) (accounts.ID, error) {
	var source accounts.ID
	err := s.db.QueryRow(ctx, "SELECT addon_id FROM iptv_lineup WHERE item_id = $1", item).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		return accounts.ID{}, stremio.ErrNotFound
	}
	return source, err
}

// Meta describes a channel, a movie or a series of a source by its
// Stremio identifier, while it shows: the others play no more than they
// are listed (see titleMeta for movies and series). While the channel
// groups place channels, a channel is found among those its source lists,
// placed.
func (s *Service) Meta(ctx context.Context, source accounts.ID, id string) (stremio.Meta, error) {
	key, ok := strings.CutPrefix(id, prefix(source))
	if !ok {
		return stremio.Meta{}, stremio.ErrNotFound
	}
	if movie, ok := strings.CutPrefix(key, "vod:"); ok {
		return s.titleMeta(ctx, source, typeMovie, movie)
	}
	if series, ok := strings.CutPrefix(key, "series:"); ok {
		return s.titleMeta(ctx, source, typeSeries, series)
	}
	// Once its channels are listed, a channel is found among them.
	s.mu.Lock()
	metas, listed := s.shown[source]
	at, found := s.shownAt[source][id]
	s.mu.Unlock()
	if listed && found {
		return metas[at], nil
	} else if listed {
		return stremio.Meta{}, stremio.ErrNotFound
	}
	if settings, err := s.channelGroupSettings(ctx); err != nil {
		return stremio.Meta{}, err
	} else if settings.active() {
		metas, err := s.Channels(ctx, source)
		if err != nil {
			return stremio.Meta{}, err
		}
		if at := slices.IndexFunc(metas, func(meta stremio.Meta) bool { return meta.ID == id }); at >= 0 {
			return metas[at], nil
		}
		return stremio.Meta{}, stremio.ErrNotFound
	}
	var row channelRow
	err := s.db.QueryRow(ctx, "SELECT "+channelColumns+" "+channelJoins+" WHERE l.addon_id = $1 AND l.id = $2 AND i.live_tv AND "+shownSQL,
		source, key).Scan(row.fields()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return stremio.Meta{}, stremio.ErrNotFound
	}
	if err != nil {
		return stremio.Meta{}, err
	}
	return row.meta(prefix(source)), nil
}

// streamOrder orders a channel's streams s: the administrator's order,
// then the provider's (best quality first).
const streamOrder = `(s.sort IS NULL), s.sort, s.rank, s.key`

// Streams lists the enabled streams of a channel that shows, best first:
// its entries' addresses, requested with the headers their list gives and
// the source's User-Agent (see streamAgent), with how their list says
// they are encrypted, and its custom streams. Each is labelled by its
// quality. Streams that failed last (see ReportStream) come after the
// others, and those found dead or silent are left out until their backoff
// ends (see hidden). A replay's stream is its programme's address in the
// provider's archive (see ReplayID). A CopyID lists the source's copies of
// another library's title (see copies.go). A movie's or an episode's
// stream, its own or a copy, is marked as holding one of the account's
// connections when it has a limit (see holdConnections).
func (s *Service) Streams(ctx context.Context, source accounts.ID, id string) ([]stremio.Stream, error) {
	var vod []stremio.Stream
	var err error
	if key, ok := strings.CutPrefix(id, prefix(source)); ok && playsAsVOD(key) {
		vod, err = s.vodStreams(ctx, source, key)
	} else if ok && strings.HasPrefix(key, replayKey) {
		return s.replayStreams(ctx, source, key)
	} else if wanted, ok := parseCopyID(id); ok {
		vod, err = s.copyStreams(ctx, source, wanted)
	} else {
		return s.channelStreams(ctx, source, id)
	}
	if err == nil {
		err = s.holdConnections(ctx, source, vod)
	}
	if err != nil {
		return nil, err
	}
	return vod, nil
}

// channelStreams is Streams of a channel.
func (s *Service) channelStreams(ctx context.Context, source accounts.ID, id string) ([]stremio.Stream, error) {
	meta, err := s.Meta(ctx, source, id)
	if errors.Is(err, stremio.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("IPTV channel: %w", err)
	}
	agent, err := s.streamAgent(ctx, source)
	if err != nil {
		return nil, err
	}
	// A custom stream's address is its owner's choice, not the source's:
	// it is reached as that owner may (see stremio.Stream.Confined).
	rows, err := s.db.Query(ctx, `SELECT s.label, coalesce(s.custom_url, e.url), coalesce(e.headers, '{}'), e.protection,
		coalesce(s.health_url, ''), s.ok_at, s.failure, s.failed_at, s.failures, s.custom_url IS NOT NULL,
		(SELECT `+addons.MemberSQL("a")+` FROM addons a WHERE a.id = s.addon_id) FROM iptv_streams s
		LEFT JOIN iptv_entries e ON e.addon_id = s.addon_id AND e.key = s.key
		WHERE s.addon_id = $1 AND s.channel_id = $2 AND s.enabled AND (s.custom_url IS NOT NULL OR e.url IS NOT NULL)
		ORDER BY `+streamOrder, source, strings.TrimPrefix(id, prefix(source)))
	if err != nil {
		return nil, err
	}
	var healthy, failing []stremio.Stream
	now := s.now()
	var label, address, checked string
	var headers map[string]string
	var protection *drm.Protection
	var h health
	var custom, member bool
	if _, err := pgx.ForEachRow(rows, []any{&label, &address, &headers, &protection, &checked, &h.okAt, &h.failure, &h.failedAt, &h.failures,
		&custom, &member}, func() error {
		stream := stremio.Stream{Name: meta.Name, Description: label, URL: address, Protection: protection}
		if custom {
			stream.Confined = new(member)
		}
		agent.apply(&stream, headers)
		switch {
		case checked != addressHash(address) || h.failure == nil:
			healthy = append(healthy, stream)
		case !h.hidden(now):
			failing = append(failing, stream)
		}
		// pgx decodes JSON into the map given: each row starts empty.
		headers, protection = nil, nil
		return nil
	}); err != nil {
		return nil, err
	}
	return append(healthy, failing...), nil
}
