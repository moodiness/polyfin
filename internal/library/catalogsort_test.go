package library

import (
	"context"
	"testing"

	"github.com/moodiness/polyfin/internal/addons"
)

// A sorted listing can keep the order of a whole catalog until its
// version changes. It must not see a new page before the dates it sorts
// by, even when another reader is still saving that page.
func TestCatalogPoolWaitsForArrivalDatesBeforeListingAPage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.install(addons.Shared(), pagedAddon(2, 2))
	top := e.library(e.member, "Top").ID
	ctx := t.Context()
	hold, err := e.service.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := hold.Exec(ctx, "LOCK TABLE catalog_arrivals IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	read := make(chan error, 1)
	go func() {
		_, err := e.service.Children(ctx, e.member, top, 0, 1, "")
		read <- err
	}()
	eventually(t, "the page's dates to wait for the lock", func() bool {
		var waiting bool
		if err := hold.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks
			WHERE NOT granted AND relation = 'catalog_arrivals'::regclass
			AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		return waiting
	})
	for _, service := range []*Service{e.service, e.restarted().service} {
		page, _, ok, err := service.CatalogPool(ctx, e.member, top, "", 0)
		if err != nil || !ok || len(page.Items) != 0 || !page.More {
			t.Errorf("before the dates were saved: %d titles, more %t, ok %t, %v", len(page.Items), page.More, ok, err)
		}
	}
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	page, _, ok, err := e.service.CatalogPool(ctx, e.member, top, "", 0)
	if err != nil || !ok || len(page.Items) != 2 || page.Items[0].Added == nil || page.Items[1].Added == nil {
		t.Errorf("after the dates were saved: %d titles, ok %t, %v", len(page.Items), ok, err)
	}
}

// The titles a sorted listing of an addon's library sorts are those read
// of its catalog, asking the addon nothing beyond the first titles the
// listing needs, while the rest of the catalog is read in the background:
// the next pools hold all of it, each title with when it was first seen
// in the catalog, and the catalog's version tells the pools apart.
func TestACatalogPoolGrowsAsTheCatalogIsReadThrough(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.service.readAhead = true
	addon := pagedAddon(300, 100)
	e.install(addons.Shared(), addon)
	top := e.library(e.member, "Top").ID
	gate := make(chan struct{})
	addon.mu.Lock()
	addon.catalogGate = gate
	addon.mu.Unlock()

	first, version, ok, err := e.service.CatalogPool(t.Context(), e.member, top, "", 0)
	if err != nil || !ok {
		t.Fatalf("pool: %v, %v", ok, err)
	}
	if len(first.Items) != 0 || !first.More {
		t.Errorf("first pool, nothing read: %d titles, more %t", len(first.Items), first.More)
	}
	close(gate)
	// A listing of 120 titles reads them first.
	if needed, _, _, err := e.service.CatalogPool(t.Context(), e.member, top, "", 120); err != nil || len(needed.Items) < 120 {
		t.Errorf("a pool for 120 titles: %d titles, %v", len(needed.Items), err)
	}
	eventually(t, "reading the catalog through", func() bool { return requestsTo(addon, "catalog/movie/top/skip=300") == 1 })
	eventually(t, "pooling every title", func() bool {
		page, _, _, err := e.service.CatalogPool(t.Context(), e.member, top, "", 0)
		return err == nil && len(page.Items) == 300 && !page.More
	})
	page, later, _, _ := e.service.CatalogPool(t.Context(), e.member, top, "", 0)
	if later == version {
		t.Errorf("the catalog's version did not change as it was read: %s", later)
	}
	for _, item := range page.Items {
		if item.Added == nil {
			t.Fatalf("%s has no date added", item.Name)
		}
	}
	if again, ok, _ := e.service.CatalogVersion(t.Context(), e.member, top, ""); !ok || again != later {
		t.Errorf("version %s, %t, want %s", again, ok, later)
	}
}
