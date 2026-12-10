package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/watchlist"
)

// Keeping French, kept as fre, keeps the versions whose analysis tags
// their audio fre, fra, fr or fr-CA, and hides one in English. A track
// tagged with a code no ISO 639 language has, from the local range or a
// typo, is of an unknown language: its version is kept, alone or beside
// an English track.
func TestKeepingFrenchReadsTracksAsTheLanguageCriterion(t *testing.T) {
	t.Parallel()
	filters := newVersionFilters(accounts.VersionFilters{AudioLanguages: []string{"fre"}})
	hidden := func(tags ...string) bool {
		var streams []media.Stream
		for _, tag := range tags {
			streams = append(streams, media.Stream{Type: "audio", Codec: "aac", Language: tag})
		}
		languages, variants := audioLanguages(media.Analysis{Streams: streams})
		return filters.hidden(library.Version{}, versionFacts{languages: languages, variants: variants})
	}
	for _, tags := range [][]string{{"fre"}, {"fra"}, {"fr"}, {"fr-CA"}, {"eng", "fr"}, {"qaa"}, {"qtz"}, {"frnch"}, {"eng", "qaa"}} {
		if hidden(tags...) {
			t.Errorf("audio tagged %v is hidden", tags)
		}
	}
	for _, tags := range [][]string{{"eng"}, {"en-GB", "ita"}} {
		if !hidden(tags...) {
			t.Errorf("audio tagged %v is kept", tags)
		}
	}
}

// The watchlist check counts a title available only while a version is
// left by the user's filters, as by the server's rules.
func TestVersionFiltersLeaveAWatchlistTitleUnavailable(t *testing.T) {
	t.Parallel()
	p := filtersSetup(t)
	ctx := t.Context()
	movie := p.versions[0].Item
	if found, err := p.handler.FindWatchlistVersions(ctx, p.user, movie); err != nil || found != watchlist.Available {
		t.Fatalf("without filters: %v %v", found, err)
	}
	// Every file name holds the title's name.
	user, err := p.store.UpdateUser(ctx, p.user.ID, accounts.UserChanges{VersionFilters: &accounts.VersionFilters{Words: []string{"movie"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if found, err := p.handler.FindWatchlistVersions(ctx, user, movie); err != nil || found == watchlist.Available {
		t.Errorf("every version filtered: %v %v", found, err)
	}
}

// A pin does not bring back a version the user's filters hide, as it does
// not for the server's rules; it still comes first for the others.
func TestAPinnedVersionStaysFiltered(t *testing.T) {
	t.Parallel()
	p := filtersSetup(t)
	if err := p.library.PinVersion(t.Context(), p.user.ID, p.versions[5]); err != nil {
		t.Fatal(err)
	}
	french, frenchToken := p.another(t, "french", "")
	if _, err := p.store.UpdateUser(t.Context(), french.ID, accounts.UserChanges{
		VersionFilters: &accounts.VersionFilters{AudioLanguages: []string{"fre"}}}, nil); err != nil {
		t.Fatal(err)
	}
	if got := firstWords(p.detailed(t, french, frenchToken)); !slices.Equal(got, []string{"Source", "MULTI", "FRENCH", "Downloading"}) {
		t.Errorf("filtered: %v", got)
	}
	if got := firstWords(p.detailed(t, p.user, p.token)); len(got) != 6 || got[0] != "ITA" {
		t.Errorf("unfiltered: %v", got)
	}
}

// The Stremio and Nuvio addon lists a filtered user's streams as their
// details do.
func TestVersionFiltersInTheStremioAddon(t *testing.T) {
	t.Parallel()
	p := filtersSetup(t)
	ctx := t.Context()
	p.setting(t, func(settings *accounts.Settings) { settings.StremioAddon = true })
	user, err := p.store.UpdateUser(ctx, p.user.ID, accounts.UserChanges{StremioAddon: new(true),
		VersionFilters: &accounts.VersionFilters{AudioLanguages: []string{"fre"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, link, err := p.store.CreateAppLink(ctx, user.ID, accounts.AppLinkStremio, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/stremio/", p.handler.StremioAddon())
	mux.Handle("/", p.handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	response, body := getIPTV(t, server.URL+"/stremio/"+link+"/stream/movie/"+stremioPrefix+p.movie+".json", nil)
	var list stremioStreamList
	if err := json.Unmarshal(body, &list); response.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("streams: %d %v %s", response.StatusCode, err, body)
	}
	var files []string
	for _, stream := range list.Streams {
		files = append(files, stream.BehaviorHints.Filename)
	}
	slices.Sort(files)
	if want := []string{"Movie.1080p.mkv", "Movie.2160p.mkv", "Movie.720p.mkv", "Movie.mkv"}; !slices.Equal(files, want) {
		t.Errorf("streams: %v, want %v", files, want)
	}
}

// filtersSetup is the rules addon's movie with every version analyzed as
// its labels tell it, so that PlaybackInfo lists them all: English, H.264
// in English; Source, H.264 of unknown language; MULTI, HEVC, several
// languages unnamed; FRENCH, H.264 in French; Downloading, H.264 of
// unknown language; ITA, AV1 in Italian.
func filtersSetup(t *testing.T) rulesSetup {
	t.Helper()
	p := versionRulesOn(t, newTestServer(t, 10))
	for i, track := range []struct{ codec, language string }{
		{"h264", "eng"}, {"h264", ""}, {"hevc", ""}, {"h264", "fre"}, {"h264", ""}, {"av1", "ita"},
	} {
		p.storeAnalysis(t, p.versions[i], media.Analysis{Format: "matroska,webm", Duration: 2 * time.Hour, Remote: true, Size: 3e9,
			Streams: []media.Stream{
				{Index: 0, Type: "video", Codec: track.codec, Width: 1920, Height: 1080},
				{Index: 1, Type: "audio", Codec: "aac", Language: track.language, Channels: 2}}})
	}
	return p
}

// played names the versions PlaybackInfo lists for a user, in any order:
// the order is the app's to choose among them.
func (p rulesSetup) played(t *testing.T, token string) []string {
	t.Helper()
	got := firstWords(p.ask(t, token, p.movie, p.profile(t, "jellyfin-web-chrome"), nil).MediaSources)
	slices.Sort(got)
	return got
}

// Two users in different groups see different versions of the same
// title, in item details and PlaybackInfo, each through their group's
// filters on top of the server's rules: keeping only French keeps the
// versions of several languages unnamed and those of unknown language. A
// member who keeps the Versions section as their own sees every version,
// a user's own filters apply to them alone, and a hidden version named by
// its identifier is refused by PlaybackInfo and downloads.
func TestVersionFiltersPerGroupAndUser(t *testing.T) {
	t.Parallel()
	p := filtersSetup(t)
	ctx := t.Context()
	group := func(name string, filters accounts.VersionFilters) accounts.Group {
		t.Helper()
		created, err := p.store.CreateGroup(ctx, name, nil)
		if err != nil {
			t.Fatal(err)
		}
		if created, err = p.store.UpdateGroup(ctx, created.ID, accounts.GroupChanges{Limits: accounts.UserChanges{VersionFilters: &filters,
			ContentDownloading: new(true)}}); err != nil {
			t.Fatal(err)
		}
		return created
	}
	member := func(name string, group accounts.Group) (accounts.User, string) {
		t.Helper()
		user, token := p.another(t, name, "")
		if _, err := p.store.AddGroupMembers(ctx, group.ID, []accounts.ID{user.ID}); err != nil {
			t.Fatal(err)
		}
		return user, token
	}
	french := group("French", accounts.VersionFilters{AudioLanguages: []string{"fr"}})
	small := group("Small", accounts.VersionFilters{HiddenCodecs: []string{"hevc"}, Words: []string{"downloading"}})
	kid, kidToken := member("kid", french)
	teen, teenToken := member("teen", small)
	keeper, keeperToken := member("keeper", french)
	// Made own, the section keeps the group's filters until changed.
	if _, err := p.store.UpdateUser(ctx, keeper.ID, accounts.UserChanges{OwnSections: &[]string{accounts.SectionVersions},
		VersionFilters: &accounts.VersionFilters{}}, nil); err != nil {
		t.Fatal(err)
	}
	alone, aloneToken := p.another(t, "alone", "")
	if _, err := p.store.UpdateUser(ctx, alone.ID, accounts.UserChanges{VersionFilters: &accounts.VersionFilters{HiddenCodecs: []string{"av1"}}}, nil); err != nil {
		t.Fatal(err)
	}

	all := []string{"English", "Source", "MULTI", "FRENCH", "Downloading", "ITA"}
	for _, c := range []struct {
		name  string
		user  accounts.User
		token string
		want  []string
	}{
		{"keeping only French", kid, kidToken, []string{"Source", "MULTI", "FRENCH", "Downloading"}},
		{"hiding HEVC and a word", teen, teenToken, []string{"English", "Source", "FRENCH", "ITA"}},
		{"keeping Versions as their own", keeper, keeperToken, all},
		{"their own filter", alone, aloneToken, []string{"English", "Source", "MULTI", "FRENCH", "Downloading"}},
		{"no filter", p.user, p.token, all},
	} {
		if got := firstWords(p.detailed(t, c.user, c.token)); !slices.Equal(got, c.want) {
			t.Errorf("details, %s: %v, want %v", c.name, got, c.want)
		}
		if got := p.played(t, c.token); !slices.Equal(got, sorted(slices.Clone(c.want)...)) {
			t.Errorf("PlaybackInfo, %s: %v, want %v", c.name, got, c.want)
		}
	}

	english := p.versions[0].ID.String()
	if answer := p.ask(t, kidToken, p.movie, p.profile(t, "jellyfin-web-chrome"), map[string]any{"MediaSourceId": english}); !answer.refused() {
		t.Errorf("a version the group's filters hide, asked for: %+v", answer)
	}
	if response, _ := fetchURL(t, p.url+"/Items/"+english+"/Download?ApiKey="+kidToken, nil); response.StatusCode != http.StatusBadRequest {
		t.Errorf("download of a version the group's filters hide: %d", response.StatusCode)
	}
	if response, _ := fetchURL(t, p.url+"/Items/"+english+"/Download?ApiKey="+teenToken, nil); response.StatusCode != http.StatusOK {
		t.Errorf("download of the same version by another group's member: %d", response.StatusCode)
	}

	// The admin app's Versions page tells the filter hiding a version from
	// the server's rules.
	explained, err := p.handler.ExplainVersions(ctx, mustUser(t, p.testServer, "kid"), p.versions[0].Item)
	if err != nil {
		t.Fatal(err)
	}
	if got := explainedStream(explained, "English"); got.Step != StepHidden || !got.Filter || got.Rule != "language" || got.Detail != "eng" {
		t.Errorf("explained English: %+v", got)
	}
	if got := explainedStream(explained, "MULTI"); got.Step != StepOffered {
		t.Errorf("explained MULTI: %+v", got)
	}
}

// The server's rules hide first: their versions stay hidden even when the
// group's filters would hide every other version, which the filters then
// leave, as they would hide them all. The explanation tells both.
func TestVersionFiltersNeverHideEveryVersion(t *testing.T) {
	t.Parallel()
	p := filtersSetup(t)
	ctx := t.Context()
	group, err := p.store.CreateGroup(ctx, "Kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Every file name holds the title's name.
	if _, err := p.store.UpdateGroup(ctx, group.ID, accounts.GroupChanges{Limits: accounts.UserChanges{
		VersionFilters: &accounts.VersionFilters{Words: []string{"movie"}}}}); err != nil {
		t.Fatal(err)
	}
	kid, kidToken := p.another(t, "kid", "")
	if _, err := p.store.AddGroupMembers(ctx, group.ID, []accounts.ID{kid.ID}); err != nil {
		t.Fatal(err)
	}
	all := []string{"English", "Source", "MULTI", "FRENCH", "Downloading", "ITA"}
	if got := firstWords(p.detailed(t, kid, kidToken)); !slices.Equal(got, all) {
		t.Errorf("filters hiding every version: %v", got)
	}
	p.setting(t, func(s *accounts.Settings) { s.HiddenVersionWords = []string{"english"} })
	want := []string{"Source", "MULTI", "FRENCH", "Downloading", "ITA"}
	if got := firstWords(p.detailed(t, kid, kidToken)); !slices.Equal(got, want) {
		t.Errorf("details with a server rule: %v, want %v", got, want)
	}
	if got := p.played(t, kidToken); !slices.Equal(got, sorted(slices.Clone(want)...)) {
		t.Errorf("PlaybackInfo with a server rule: %v, want %v", got, want)
	}
	if answer := p.ask(t, kidToken, p.movie, p.profile(t, "jellyfin-web-chrome"),
		map[string]any{"MediaSourceId": p.versions[0].ID.String()}); !answer.refused() {
		t.Errorf("the version the server hides, asked for: %+v", answer)
	}
	if answer := p.ask(t, kidToken, p.movie, p.profile(t, "jellyfin-web-chrome"),
		map[string]any{"MediaSourceId": p.versions[3].ID.String()}); answer.refused() {
		t.Error("a version the filters would hide with every other was refused")
	}
	explained, err := p.handler.ExplainVersions(ctx, mustUser(t, p.testServer, "kid"), p.versions[0].Item)
	if err != nil {
		t.Fatal(err)
	}
	if got := explainedStream(explained, "English"); explained.KeptAll || !explained.FiltersKeptAll || got.Filter || got.Rule != "words" {
		t.Errorf("explained: kept all %v, filters kept all %v, English %+v", explained.KeptAll, explained.FiltersKeptAll, got)
	}
}

// The key a page keeps its versions' places under changes with the
// user's filters, so that a change applies at the next listing.
func TestVersionFiltersChangeTheOrderKey(t *testing.T) {
	t.Parallel()
	base := newVersionRules(accounts.Settings{})
	keys := map[string]string{}
	for name, filters := range map[string]accounts.VersionFilters{
		"none":      {},
		"releases":  {HiddenReleases: []string{"cam"}},
		"codecs":    {HiddenCodecs: []string{"hevc"}},
		"larger":    {LargerGB: 4},
		"words":     {Words: []string{"sample"}},
		"languages": {AudioLanguages: []string{"fre"}},
		"another":   {AudioLanguages: []string{"ita"}},
	} {
		rules := base
		rules.filters = newVersionFilters(filters)
		key := orderKey(rules, accounts.User{}, nil)
		for other, seen := range keys {
			if seen == key {
				t.Errorf("%s and %s give the same key", name, other)
			}
		}
		keys[name] = key
	}
}

func explainedStream(explained VersionsExplanation, name string) StreamExplanation {
	for _, source := range explained.Sources {
		for _, stream := range source.Streams {
			if words := firstWords([]MediaSourceInfo{{Name: stream.Name}}); words[0] == name {
				return stream
			}
		}
	}
	return StreamExplanation{}
}
