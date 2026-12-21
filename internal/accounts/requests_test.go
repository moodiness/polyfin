package accounts

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestContentRequestConflictsAndLimit(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := t.Context()
	user, err := s.CreateUser(ctx, NewUser{Name: "Lou", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	submit := func(name string) error {
		_, err := s.RequestContent(ctx, user.ID, RequestTitle{Title: name, Kind: "movie", Year: 2026})
		return err
	}
	var group sync.WaitGroup
	errs := make(chan error, 24)
	for range 8 {
		group.Go(func() { errs <- submit("  Three    lakes ") })
	}
	group.Wait()
	accepted := 0
	for range 8 {
		if err := <-errs; err == nil {
			accepted++
		} else if !errors.Is(err, ErrOpenRequest) {
			t.Fatal(err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d simultaneous copies", accepted)
	}
	if err := submit("three LAKES"); !errors.Is(err, ErrOpenRequest) {
		t.Fatalf("duplicate: %v", err)
	}
	for i := range 24 {
		group.Go(func() { errs <- submit(fmt.Sprintf("Title %d", i)) })
	}
	group.Wait()
	for range 24 {
		if err := <-errs; err == nil {
			accepted++
		} else if !errors.Is(err, ErrRequestLimit) {
			t.Fatal(err)
		}
	}
	if accepted != 20 {
		t.Fatalf("accepted %d requests in 24 hours", accepted)
	}
	if _, err := s.db.Exec(ctx, "UPDATE content_requests SET created_at=now()-interval '25 hours'"); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		if err := submit(fmt.Sprintf("New %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	first, more, err := s.ContentRequests(ctx, &user.ID, false, 0)
	if err != nil || !more || len(first) != RequestPageSize {
		t.Fatalf("first page: %d %v %v", len(first), more, err)
	}
	next, more, err := s.ContentRequests(ctx, &user.ID, false, RequestPageSize)
	if err != nil || more || len(next) != 1 {
		t.Fatalf("last page: %d %v %v", len(next), more, err)
	}
	for _, item := range first {
		if item.ID == next[0].ID {
			t.Fatal("request repeated across pages")
		}
	}
	if err := s.DeleteUser(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	if all, _, err := s.ContentRequests(ctx, nil, false, 0); err != nil || len(all) != 0 {
		t.Fatalf("account deletion: %v, %v", all, err)
	}
}

func TestContentRequestReviewIsAtomic(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := t.Context()
	user, err := s.CreateUser(ctx, NewUser{Name: "Robin", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.RequestContent(ctx, user.ID, RequestTitle{Kind: "series", Title: "Long summer"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := ParseID(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 2)
	for _, status := range []string{"approved", "declined"} {
		go func() { result <- s.ReviewRequest(ctx, id, "pending", status, "") }()
	}
	a, b := <-result, <-result
	if !(a == nil && errors.Is(b, ErrRequestChanged) || b == nil && errors.Is(a, ErrRequestChanged)) {
		t.Fatalf("concurrent results %v %v", a, b)
	}
}
