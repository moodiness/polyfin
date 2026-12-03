package library

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// searchedGuide installs a catalog of n channels whose guide gives each
// perChannel programmes, an hour long and an hour apart, the channels'
// programmes starting together, and fetches it. The guide lists them from
// the last channel to the first, so that the order the database reads a
// start's programmes in is not the channels'. It returns the statements
// the service runs from then on.
func (e *env) searchedGuide(t *testing.T, n, perChannel int, now time.Time) *statements {
	t.Helper()
	var metas []stremio.Meta
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?><tv>`)
	for i := range n {
		id := fmt.Sprintf("ch%03d", i)
		metas = append(metas, stremio.Meta{ID: "tv:" + id, Type: "tv", Name: "Channel " + id, ChannelNumber: i + 1})
	}
	for i := n - 1; i >= 0; i-- {
		id := fmt.Sprintf("ch%03d", i)
		fmt.Fprintf(&body, `<channel id="%s"><display-name>Channel %s</display-name></channel>`, "tv:"+id, id)
		for k := range perChannel {
			start := now.Add(time.Duration(k-1)*time.Hour + 30*time.Minute)
			body.WriteString(programme("tv:"+id, start, start.Add(time.Hour), fmt.Sprintf("Show %d of %s", k, id)))
		}
	}
	body.WriteString(`</tv>`)
	key := e.tvCatalog(addons.Shared(), metas...)
	guide := newGuideServer(t, body.String())
	if _, err := e.addons.SetGuide(t.Context(), addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	if channels, err := e.service.Channels(t.Context(), e.member); err != nil || len(channels) != n {
		t.Fatalf("channels: %d %v", len(channels), err)
	}
	traced := &statements{}
	config := e.service.db.Config()
	config.ConnConfig.Tracer = traced
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	e.service.db = pool
	return traced
}

// searchReads returns the reads of searched programmes among run.
func searchReads(run []statement) []statement {
	return slices.DeleteFunc(run, func(s statement) bool { return !strings.Contains(s.sql, "p.search LIKE") })
}

// A programme search with a limit lists what the whole search lists first,
// in the same order, when it reads the guide a page at a time: a page cut
// within the programmes of one start, and a page all of one start, which
// 300 channels whose programmes start together give.
func TestProgrammeSearchesPageThroughTheGuide(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	e.searchedGuide(t, 300, 3, now)
	ctx := WithProgrammeNames(t.Context(), "show")
	whole := GuideQuery{From: now, To: now.Add(24 * time.Hour)}
	all, err := e.service.Guide(ctx, e.member, whole)
	if err != nil || len(all) != 900 {
		t.Fatalf("the whole search: %d programmes, %v", len(all), err)
	}
	second := func(p Item) bool { return strings.HasPrefix(p.Name, "Show 1 ") }
	last := func(p Item) bool { return strings.HasPrefix(p.Name, "Show 2 ") }
	for _, tc := range []struct {
		name  string
		limit int
		keep  func(Item) bool
	}{
		{"a page of one start", 64, nil},
		{"a page cut within the start kept", 64, second},
		{"pages cut within a start", 70, last},
	} {
		q := whole
		q.Limit, q.Keep = tc.limit, tc.keep
		got, err := e.service.Guide(ctx, e.member, q)
		if err != nil {
			t.Fatal(err)
		}
		want := all
		if tc.keep != nil {
			want = slices.DeleteFunc(slices.Clone(all), func(p Item) bool { return !tc.keep(p) })
		}
		want = want[:tc.limit]
		if !slices.Equal(programTitles(got), programTitles(want)) {
			t.Errorf("%s: %q, want %q", tc.name, programTitles(got), programTitles(want))
		}
	}
}

// A search whose filter keeps few of the programmes it reads, as a
// programme category does, reads the guide in a few pages, each twice the
// last, rather than every match again for each page of the same size.
func TestSelectiveProgrammeSearchesReadFewPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	traced := e.searchedGuide(t, 100, 24, now)
	ctx := WithProgrammeNames(t.Context(), "show")
	var found []Item
	reads := searchReads(traced.run(func() {
		var err error
		found, err = e.service.Guide(ctx, e.member, GuideQuery{From: now, To: now.Add(24 * time.Hour), Limit: 20,
			Keep: func(p Item) bool { return p.Channel.StremioID == "tv:ch042" }})
		if err != nil {
			t.Fatal(err)
		}
	}))
	if len(found) != 20 || found[0].Name != "Show 0 of ch042" {
		t.Errorf("found %q", programTitles(found))
	}
	if len(reads) > 5 {
		t.Errorf("%d reads of the guide, want 5 at most", len(reads))
	}
}

// A user whose channel rule shows few channels reads the programmes of
// their guide channels alone, and finds those only.
func TestChannelLimitedSearchesReadTheirChannels(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	traced := e.searchedGuide(t, 100, 3, now)
	limited := e.member
	limited.LiveTvChannels = accounts.ChannelRule{Mode: accounts.ChannelsOnly, Channels: []string{"tv:ch007", "tv:ch050"}}
	ctx := WithProgrammeNames(t.Context(), "show")
	var found []Item
	reads := searchReads(traced.run(func() {
		var err error
		found, err = e.service.Guide(ctx, limited, GuideQuery{From: now, To: now.Add(24 * time.Hour), Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
	}))
	want := []string{"Channel ch007: Show 0 of ch007", "Channel ch050: Show 0 of ch050", "Channel ch007: Show 1 of ch007",
		"Channel ch050: Show 1 of ch050", "Channel ch007: Show 2 of ch007", "Channel ch050: Show 2 of ch050"}
	if got := programTitles(found); !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	if len(reads) != 1 {
		t.Fatalf("%d reads of the guide", len(reads))
	}
	if named, _ := reads[0].args[len(reads[0].args)-1].([]string); len(named) != 2 {
		t.Errorf("the read names the guide channels %v, want the user's two", reads[0].args[len(reads[0].args)-1])
	}
}
