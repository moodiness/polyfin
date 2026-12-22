package admin

import (
	"context"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

type rememberedVersions map[accounts.ID]bool

func (m rememberedVersions) RememberVersions(_ context.Context, user accounts.ID) (bool, error) {
	return m[user], nil
}

func (m rememberedVersions) SetRememberVersions(_ context.Context, user accounts.ID, enabled bool) error {
	m[user] = enabled
	return nil
}

func TestRememberVersionsIsPrivate(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) {
		o.VersionChoices = rememberedVersions{}
	})
	const path = "/account/version-choice"
	alex, other := api.signedIn("Alex", false), api.signedIn("Other", false)
	expectRequest(t, api.browser(), "GET", path, nil, 401)
	expectRequest(t, api.browser(), "PUT", path, map[string]bool{"enabled": true}, 401)
	expectRequest(t, alex, "PUT", path, map[string]bool{"enabled": true}, 200)
	expectRequest(t, alex, "PUT", path, map[string]any{"enabled": nil}, 400)
	if expectRequest(t, alex, "GET", path, nil, 200)["enabled"] != true ||
		expectRequest(t, other, "GET", path, nil, 200)["enabled"] != false {
		t.Fatal("account setting was lost or shared")
	}
	expectRequest(t, alex, "PUT", path, map[string]bool{"enabled": false}, 200)
	if expectRequest(t, alex, "GET", path, nil, 200)["enabled"] != false {
		t.Fatal("setting still enabled")
	}
}
