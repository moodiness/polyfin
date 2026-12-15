package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A download keeps a guide's channels within its memory: a guide whose
// channels take more fails as too large. A programme's title is folded
// for searches from its start only, however long it is and however much
// longer folding makes it.
func TestAGuideDownloadKeepsWithinItsMemory(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	e.service.now = func() time.Time { return now }
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	// U+FDFA folds to 18 characters.
	long := strings.Repeat("\uFDFA", 100_000)
	guide := newGuideServer(t, `<tv><channel id="1"><display-name>One</display-name></channel>`+
		programme("1", now.Add(-time.Hour), now.Add(time.Hour), long)+`</tv>`)
	if _, err := e.addons.SetGuide(ctx, addons.Shared(), key, guide.url); err != nil {
		t.Fatal(err)
	}
	if err := e.service.RefreshGuide(ctx, addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	if status := e.guideOf(addons.Shared(), key); status.Error != "" || status.Programmes != 1 {
		t.Fatalf("a guide of one long title: %+v", status)
	}
	var folded int
	if err := e.service.db.QueryRow(ctx, "SELECT max(octet_length(search)) FROM live_guide_programmes").Scan(&folded); err != nil {
		t.Fatal(err)
	}
	if folded > 64<<10 {
		t.Errorf("a title folded into %d bytes", folded)
	}

	e.service.guideChannelMemory = 16 << 10
	var many strings.Builder
	many.WriteString(`<tv>`)
	for i := range 100 {
		fmt.Fprintf(&many, `<channel id="%d"><display-name>Channel %d</display-name></channel>`, i, i)
	}
	many.WriteString(programme("1", now.Add(-time.Hour), now.Add(time.Hour), "News") + `</tv>`)
	guide.set(many.String(), 0)
	if err := e.service.RefreshGuide(ctx, addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	if status := e.guideOf(addons.Shared(), key); status.Error != guideTooLarge {
		t.Errorf("a guide of channels past the memory: %+v", status)
	}
}

// heldGuide serves an XMLTV guide once open is called, telling each
// download as it begins.
type heldGuide struct {
	started chan struct{}
	open    func()
	url     string
}

func newHeldGuide(t *testing.T, body string) *heldGuide {
	t.Helper()
	release := make(chan struct{})
	g := &heldGuide{started: make(chan struct{}, 8), open: sync.OnceFunc(func() { close(release) })}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.started <- struct{}{}
		select {
		case <-release:
			_, _ = io.WriteString(w, body)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(g.open)
	g.url = server.URL + "/guide.xml"
	return g
}

// A user's own guides download one at a time, and never hold back the
// server's: while one of theirs downloads, their other waits for it, and
// the server's downloads at once.
func TestUsersGuidesDownloadOneAtATime(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	// (Users' addons on the local network, as the test's, are an
	// administrator's.)
	own := addons.Personal(e.admin.ID)
	first := e.tvCatalog(own, stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	second := e.tvCatalog(own, stremio.Meta{ID: "tv:two", Type: "tv", Name: "Two"})
	shared := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:three", Type: "tv", Name: "Three"})
	body := `<tv><channel id="1"><display-name>One</display-name></channel></tv>`
	held, waiting, server := newHeldGuide(t, body), newHeldGuide(t, body), newGuideServer(t, body)
	for _, guide := range []struct {
		scope addons.Scope
		key   addons.LibraryKey
		url   string
	}{{own, first, held.url}, {own, second, waiting.url}, {addons.Shared(), shared, server.url}} {
		if _, err := e.addons.SetGuide(ctx, guide.scope, guide.key, guide.url); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- e.service.RefreshGuide(ctx, own, first) }()
	<-held.started
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if err := e.service.RefreshGuide(short, own, second); !errors.Is(err, context.DeadlineExceeded) || len(waiting.started) != 0 {
		t.Errorf("a user's other guide while one downloads: %v, %d downloads", err, len(waiting.started))
	}
	if err := e.service.RefreshGuide(ctx, addons.Shared(), shared); err != nil || server.downloads.Load() != 1 {
		t.Errorf("the server's guide while a user's downloads: %v, %d downloads", err, server.downloads.Load())
	}
	held.open()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if status := e.guideOf(own, first); status.Error != "" || status.Channels != 1 {
		t.Errorf("the user's guide once answered: %+v", status)
	}
}
