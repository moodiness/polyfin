package admin

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

type familyCatalog struct {
	waiting func()
}

func (f familyCatalog) WatchlistWaiting(_ context.Context, u accounts.User, _, _ int, _ bool) (library.Page, error) {
	return library.Page{Items: []library.Item{{ID: accounts.ID{5}, Kind: library.KindMovie, Name: u.Name + " waiting"}}}, nil
}

func (f familyCatalog) FamilyCandidates(_ context.Context, u accounts.User) ([]library.Item, error) {
	if f.waiting != nil {
		f.waiting()
	}
	return []library.Item{
		{ID: accounts.ID{1}, Kind: library.KindMovie, Name: u.Name + " shared"},
		{ID: u.ID, Kind: library.KindMovie, Name: "Private"},
	}, nil
}

func TestFamilyInvitationAndPrivateResults(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { o.Discovery = familyCatalog{} })
	host := api.signedIn("June", false)
	guest := api.signedIn("May", false)
	const path = "/account/family"
	expectRequest(t, api.browser(), "GET", path, nil, 401)
	expectRequest(t, guest, "POST", path, map[string]string{"code": " "}, 400)
	expectRequest(t, guest, "POST", path, map[string]string{"code": "no-such-code"}, 409)
	room := expectRequest(t, host, "POST", path, map[string]bool{"create": true}, 200)["room"].(map[string]any)
	code := room["code"].(string)
	if len(code) != 12 {
		t.Fatalf("code length %d", len(code))
	}
	expectRequest(t, host, "GET", path+"/picks", nil, 409)
	expectRequest(t, guest, "GET", path+"/picks", nil, 409)
	joined := expectRequest(t, guest, "POST", path, map[string]string{"code": code}, 200)["room"].(map[string]any)
	if joined["code"] != "" || joined["members"] != float64(2) || room["revision"] == joined["revision"] {
		t.Fatal(joined)
	}
	expectRequest(t, guest, "POST", path, map[string]bool{"create": true}, 409)
	for _, test := range []struct {
		b    browser
		name string
	}{{host, "June"}, {guest, "May"}} {
		picks := expectRequest(t, test.b, "GET", path+"/picks", nil, 200)["items"].([]any)
		if len(picks) != 1 || picks[0].(map[string]any)["name"] != test.name+" shared" {
			t.Fatal(picks)
		}
		waiting := expectRequest(t, test.b, "GET", "/account/waiting", nil, 200)["items"].([]any)
		if waiting[0].(map[string]any)["name"] != test.name+" waiting" {
			t.Fatal(waiting)
		}
	}
	expectRequest(t, guest, "DELETE", path, nil, 204)
	expectRequest(t, host, "GET", path+"/picks", nil, 409)
	expectRequest(t, guest, "POST", path, map[string]string{"code": code}, 200)
	expectRequest(t, host, "DELETE", path, nil, 204)
	if state := expectRequest(t, guest, "GET", path, nil, 200); state["room"] != nil {
		t.Fatal(state)
	}
	expectRequest(t, guest, "POST", path, map[string]string{"code": code}, 409)
}

func TestFamilyRechecksEachAccount(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { o.Discovery = familyCatalog{} })
	host := api.signedIn("June", false)
	guest := api.signedIn("May", false)
	const path = "/account/family"
	room := expectRequest(t, host, "POST", path, map[string]bool{"create": true}, 200)["room"].(map[string]any)
	expectRequest(t, guest, "POST", path, map[string]any{"code": room["code"]}, 200)
	expectRequest(t, host, "GET", path+"/picks", nil, 200)
	guestID := api.userID("May")
	if _, err := api.store.UpdateUser(t.Context(), guestID, accounts.UserChanges{IsDisabled: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	expectRequest(t, host, "GET", path+"/picks", nil, 409)
	if err := api.store.DeleteUser(t.Context(), guestID); err != nil {
		t.Fatal(err)
	}
	expectRequest(t, host, "GET", path+"/picks", nil, 409)
	expectRequest(t, host, "DELETE", path, nil, 204)
}

func TestFamilyConsentExpiresDuringCalculation(t *testing.T) {
	t.Parallel()
	gate := make(chan struct{}, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) {
		o.Discovery = familyCatalog{waiting: func() {
			select {
			case gate <- struct{}{}:
			default:
			}
			<-release
		}}
	})
	host := api.signedIn("June", false)
	guest := api.signedIn("May", false)
	const path = "/account/family"
	room := expectRequest(t, host, "POST", path, map[string]bool{"create": true}, 200)["room"].(map[string]any)
	expectRequest(t, guest, "POST", path, map[string]any{"code": room["code"]}, 200)
	result := make(chan int, 1)
	go func() { status, _, _ := host.call("GET", path+"/picks", nil); result <- status }()
	select {
	case <-gate:
		expectRequest(t, guest, "DELETE", path, nil, 204)
		unblock()
	case <-time.After(5 * time.Second):
		t.Fatal("catalog not read")
	}
	if status := <-result; status != 409 {
		t.Fatalf("picks returned after departure: %d", status)
	}
}

func TestFamilyLimitAndExpiration(t *testing.T) {
	t.Parallel()
	var rooms familyRooms
	now := time.Now()
	id := accounts.ID{1}
	rooms.join(id, "", now)
	code := rooms.snapshot(id, now).code
	for i := 2; i <= familySize; i++ {
		if result := rooms.join(accounts.ID{byte(i)}, code, now); result != "" {
			t.Fatal(result)
		}
	}
	if result := rooms.join(accounts.ID{99}, code, now); result == "" {
		t.Fatal("too many participants")
	}
	if got := rooms.snapshot(id, now.Add(2*time.Hour)); len(got.members) != 0 || len(rooms.byUser) != 0 || len(rooms.byCode) != 0 {
		t.Fatal("expired invitation still usable")
	}
}
