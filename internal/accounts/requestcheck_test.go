package accounts

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/localization"
)

func TestRequestCheckConcurrentExpiryAndCancellation(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := t.Context()
	user, err := s.CreateUser(ctx, NewUser{Name: "Léa", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	match := RequestMatch{ItemID: ID{7}.String(), AudioLanguage: "ja", SubtitleLanguage: "de", MinHeight: 2160, HDR: true, Season: 2, First: 2, Last: 5}
	if got := match.Summary("en"); got != "S02E02–E05 · Audio in Japanese · Subtitles in German · 4K · HDR" {
		t.Fatal(got)
	}
	calls := 0
	missing := func(_ context.Context, u User, m RequestMatch) (RequestTitle, RequestCheck, error) {
		calls++
		if u.ID != user.ID || m != match {
			t.Fatalf("wrong viewer or request: %v", m)
		}
		return RequestTitle{Title: "Mistral", Kind: "series"}, RequestCheck{State: RequestMissing, Waiting: []int{3, 5}}, nil
	}
	r, err := s.RequestFromCatalog(ctx, user, match, missing)
	if err != nil || r.Status != "pending" || r.CheckedAt == nil {
		t.Fatalf("submitted: %+v %v", r, err)
	}
	alias := match
	alias.AudioLanguage, alias.SubtitleLanguage = "jpn", "deu"
	if _, err := s.RequestFromCatalog(ctx, user, alias, missing); !errors.Is(err, ErrOpenRequest) || calls != 1 {
		t.Fatalf("duplicate: %d calls, %v", calls, err)
	}
	id, _ := ParseID(r.ID)
	if err := s.ReviewRequest(ctx, id, "pending", "fulfilled", ""); !errors.Is(err, ErrRequestChanged) {
		t.Fatalf("unverified fulfillment: %v", err)
	}
	if err := s.ReviewRequest(ctx, id, "pending", "approved", "Checking"); err != nil {
		t.Fatal(err)
	}
	before := time.Now().Add(time.Hour)
	var told atomic.Int32
	tell := func(_ context.Context, u User, m RequestMatch) {
		if u.ID != user.ID || m != match {
			t.Error("wrong recipient or criteria")
		}
		told.Add(1)
	}
	if err := s.CheckRequests(ctx, user, time.Now().Add(-time.Hour), missing, tell); err != nil || calls != 1 {
		t.Fatalf("too early: %v %d", err, calls)
	}
	refused := user
	refused.IsDisabled = true
	if err := s.CheckRequests(ctx, refused, before, missing, tell); err != nil || calls != 1 {
		t.Fatalf("disabled: %v %d", err, calls)
	}
	offline := errors.New("source offline")
	if err := s.CheckRequests(ctx, user, before, func(context.Context, User, RequestMatch) (RequestTitle, RequestCheck, error) {
		return RequestTitle{}, RequestCheck{}, offline
	}, tell); !errors.Is(err, offline) {
		t.Fatalf("offline: %v", err)
	}
	open, _, err := s.ContentRequests(ctx, &user.ID, false, 0)
	if err != nil || len(open) != 1 || open[0].Status != "approved" || open[0].Check.State != RequestUnknown || told.Load() != 0 {
		t.Fatalf("after outage: %+v %v", open, err)
	}

	// Make both checks read the same row before either writes.
	entered, release := make(chan struct{}, 2), make(chan struct{})
	found := func(ctx context.Context, _ User, _ RequestMatch) (RequestTitle, RequestCheck, error) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return RequestTitle{}, RequestCheck{}, ctx.Err()
		}
		return RequestTitle{Kind: "series", Title: "Mistral"}, RequestCheck{State: RequestAvailable}, nil
	}
	var wg sync.WaitGroup
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for range 2 {
		wg.Go(func() {
			if err := s.CheckRequests(work, user, before, found, tell); err != nil {
				t.Error(err)
			}
		})
	}
	for range 2 {
		select {
		case <-entered:
		case <-work.Done():
			t.Fatal(work.Err())
		}
	}
	close(release)
	wg.Wait()
	closed, _, err := s.ContentRequests(ctx, &user.ID, true, 0)
	if err != nil || len(closed) != 1 || closed[0].Status != "fulfilled" || closed[0].Reply != "Checking" || *closed[0].Match != match || told.Load() != 1 {
		t.Fatalf("after concurrent checks: %+v, %v, told %d", closed, err, told.Load())
	}

	next, err := s.RequestFromCatalog(ctx, user, match, missing)
	if err != nil {
		t.Fatal(err)
	}
	id, _ = ParseID(next.ID)
	cancelDuring := func(ctx context.Context, u User, m RequestMatch) (RequestTitle, RequestCheck, error) {
		if err := s.CancelRequest(ctx, u.ID, id); err != nil {
			t.Fatal(err)
		}
		return found(ctx, u, m)
	}
	if err := s.CheckRequests(ctx, user, before, cancelDuring, tell); err != nil || told.Load() != 1 {
		t.Fatalf("cancelled: %v told %d", err, told.Load())
	}
}

func TestRequestCheckBounds(t *testing.T) {
	t.Parallel()
	valid := ID{12}.String()
	for _, m := range []RequestMatch{
		{}, {ItemID: "bad"}, {ItemID: valid, First: -1}, {ItemID: valid, Season: 1}, {ItemID: valid, First: 3, Last: 2},
		{ItemID: valid, First: 1, Last: requestBudget + 1}, {ItemID: valid, AudioLanguage: "fr+en"}, {ItemID: valid, MinHeight: 123},
		{ItemID: valid, AudioLanguage: "und"}, {ItemID: valid, AudioLanguage: "es-nonsense"}, {ItemID: valid, AudioLanguage: "mul"},
		{ItemID: valid, SubtitleLanguage: "original"}, {ItemID: valid, SubtitleLanguage: "es-419"}, {ItemID: valid, SubtitleLanguage: "mis"},
	} {
		if m.valid() {
			t.Errorf("accepted %+v", m)
		}
	}
	for _, m := range []RequestMatch{{ItemID: valid}, {ItemID: valid, AudioLanguage: "original", SubtitleLanguage: "uk", First: 1, Last: requestBudget}, {ItemID: valid, AudioLanguage: "fr-CA", MinHeight: 1080}} {
		if !m.valid() {
			t.Errorf("rejected %+v", m)
		}
	}
}

func TestRequestCheckAllLanguages(t *testing.T) {
	t.Parallel()
	for _, lang := range localization.Languages() {
		if !FilterLanguage(lang.Bibliographic) {
			continue
		}
		tag := localization.LanguageTag(lang.Bibliographic)
		m := RequestMatch{ItemID: ID{1}.String(), AudioLanguage: tag, SubtitleLanguage: tag}
		if !m.valid() {
			t.Errorf("language not accepted: %s", tag)
		}
	}
	for _, region := range localization.AudioVariants {
		if !(RequestMatch{ItemID: ID{1}.String(), AudioLanguage: region}).valid() {
			t.Errorf("dub not accepted: %s", region)
		}
	}
	m := RequestMatch{AudioLanguage: "original", SubtitleLanguage: "ja"}
	if got := m.Summary("fr"); got != "Version originale · Sous-titres en japonais" {
		t.Error(got)
	}
}

func TestRequestCheckSkipsFullQuotaAndBoundsEpisodes(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := t.Context()
	u, err := s.CreateUser(ctx, NewUser{Name: "Viewer", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	find := func(context.Context, User, RequestMatch) (RequestTitle, RequestCheck, error) {
		calls++
		return RequestTitle{Kind: "series", Title: "A series"}, RequestCheck{State: RequestMissing}, nil
	}
	m := RequestMatch{ItemID: ID{1}.String(), First: 1, Last: requestBudget}
	for season := range 20 {
		m.Season = season
		if _, err := s.RequestFromCatalog(ctx, u, m, find); err != nil {
			t.Fatal(err)
		}
	}
	m.Season = 22
	if _, err := s.RequestFromCatalog(ctx, u, m, find); !errors.Is(err, ErrRequestLimit) || calls != 20 {
		t.Fatalf("quota %v calls %d", err, calls)
	}
	if err := s.CheckRequests(ctx, u, time.Now().Add(time.Hour), find, nil); err != nil || calls != 21 {
		t.Fatalf("budget %v calls %d", err, calls)
	}
}
