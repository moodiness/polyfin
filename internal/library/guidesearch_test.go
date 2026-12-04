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
// start's programmes in is not the channels'. category, when set, gives
// programme k of channel i its category, if any. It returns the
// statements the service runs from then on.
func (e *env) searchedGuide(t *testing.T, n, perChannel int, now time.Time, category func(i, k int) string) *statements {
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
			p := programme("tv:"+id, start, start.Add(time.Hour), fmt.Sprintf("Show %d of %s", k, id))
			if category != nil && category(i, k) != "" {
				p = strings.Replace(p, "</programme>", "<category>"+category(i, k)+"</category></programme>", 1)
			}
			body.WriteString(p)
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

// sendsCategories reports whether a read of searched programmes sends
// categories (see categoriesPattern), its last argument.
func sendsCategories(read statement) bool {
	pattern, _ := read.args[len(read.args)-1].(*string)
	return pattern != nil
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
	e.searchedGuide(t, 300, 3, now, nil)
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
// programme category does, reads the guide twice at most: a first page,
// then as many programmes as the share it kept promises, or the rest of
// the guide when it kept none, rather than every match again for each
// page.
func TestSelectiveProgrammeSearchesReadFewPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	traced := e.searchedGuide(t, 100, 24, now, nil)
	ctx := WithProgrammeNames(t.Context(), "show")
	for _, tc := range []struct {
		name  string
		keep  func(Item) bool
		found int
	}{
		{"a channel's", func(p Item) bool { return p.Channel.StremioID == "tv:ch042" }, 20},
		{"none", func(Item) bool { return false }, 0},
	} {
		var found []Item
		reads := searchReads(traced.run(func() {
			var err error
			found, err = e.service.Guide(ctx, e.member, GuideQuery{From: now, To: now.Add(24 * time.Hour), Limit: 20, Keep: tc.keep})
			if err != nil {
				t.Fatal(err)
			}
		}))
		if len(found) != tc.found || tc.found > 0 && found[0].Name != "Show 0 of ch042" {
			t.Errorf("%s: found %q", tc.name, programTitles(found))
		}
		if len(reads) > 2 {
			t.Errorf("%s: %d reads of the guide, want 2 at most", tc.name, len(reads))
		}
	}
}

// A search with programme categories whose first page keeps too few reads
// the rest of the guide for the programmes one of whose categories holds
// one of them, whatever its case and the spaces around it, alone, and
// lists what it lists without.
func TestCategorySearchesReadTheirCategories(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	traced := e.searchedGuide(t, 100, 24, now, func(i, k int) string {
		if k%4 != 0 {
			return "News"
		}
		return map[int]string{0: " Movies ", 25: "MOVIES", 50: "movie", 75: "Movie night", 99: "FİLM"}[i]
	})
	ctx := WithProgrammeNames(t.Context(), "show")
	movies := []string{"movie", "movies", "film"}
	keep := func(p Item) bool {
		return slices.ContainsFunc(p.Genres, func(g string) bool { return slices.Contains(movies, strings.ToLower(strings.TrimSpace(g))) })
	}
	q := GuideQuery{From: now, To: now.Add(24 * time.Hour), Limit: 20, Keep: keep}
	want, err := e.service.Guide(ctx, e.member, q)
	if err != nil || len(want) != 20 {
		t.Fatalf("without categories: %q, %v", programTitles(want), err)
	}
	q.Categories = movies
	var got []Item
	reads := searchReads(traced.run(func() {
		if got, err = e.service.Guide(ctx, e.member, q); err != nil {
			t.Fatal(err)
		}
	}))
	if !slices.Equal(programTitles(got), programTitles(want)) {
		t.Errorf("found %q, want %q", programTitles(got), programTitles(want))
	}
	if len(reads) != 2 || sendsCategories(reads[0]) || !sendsCategories(reads[1]) {
		t.Errorf("%d reads of the guide, want a first page then the categorised rest", len(reads))
	}
}

// A search with a programme category that most of the guide's programmes
// have reads its first page as a search without, in one read, rather
// than test the categories of every match.
func TestCommonCategorySearchesReadOnePage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	traced := e.searchedGuide(t, 100, 24, now, func(i, _ int) string {
		if i%3 == 0 {
			return "News"
		}
		return "Movie"
	})
	ctx := WithProgrammeNames(t.Context(), "show")
	keep := func(p Item) bool { return slices.Contains(p.Genres, "Movie") }
	var found []Item
	reads := searchReads(traced.run(func() {
		var err error
		found, err = e.service.Guide(ctx, e.member, GuideQuery{From: now, To: now.Add(24 * time.Hour), Limit: 24, Keep: keep,
			Categories: []string{"movie"}})
		if err != nil {
			t.Fatal(err)
		}
	}))
	if len(found) != 24 || found[0].Name != "Show 0 of ch001" {
		t.Errorf("found %q", programTitles(found))
	}
	if len(reads) != 1 || sendsCategories(reads[0]) {
		t.Errorf("%d reads of the guide, want one without categories", len(reads))
	}
}

// Once a search found a guide's programmes without categories, the next
// searches with categories read that guide once, for the programmes that
// have them, rather than a first page that keeps none.
func TestBareGuideCategorySearchesReadOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	traced := e.searchedGuide(t, 100, 24, now, nil)
	ctx := WithProgrammeNames(t.Context(), "show")
	q := GuideQuery{From: now, To: now.Add(24 * time.Hour), Limit: 24, Keep: func(Item) bool { return false }, Categories: []string{"movie"}}
	for _, want := range []int{2, 1} {
		reads := searchReads(traced.run(func() {
			if found, err := e.service.Guide(ctx, e.member, q); err != nil || len(found) != 0 {
				t.Fatalf("found %q, %v", programTitles(found), err)
			}
		}))
		if len(reads) != want || !sendsCategories(reads[len(reads)-1]) {
			t.Errorf("%d reads of the guide, want %d, the last with categories", len(reads), want)
		}
	}
}

// A user whose channel rule shows few channels reads the programmes of
// their guide channels alone, and finds those only.
func TestChannelLimitedSearchesReadTheirChannels(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	traced := e.searchedGuide(t, 100, 3, now, nil)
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
	named := slices.IndexFunc(reads[0].args, func(arg any) bool { _, ok := arg.([]string); return ok })
	if named < 0 || len(reads[0].args[named].([]string)) != 2 {
		t.Errorf("the read names the guide channels %v, want the user's two", reads[0].args)
	}
}
