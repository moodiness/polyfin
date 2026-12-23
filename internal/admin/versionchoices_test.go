package admin

import (
	"context"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/preferences"
)

type rememberedVersions map[accounts.ID]preferences.VersionSettings

func (m rememberedVersions) VersionSettings(_ context.Context, user accounts.ID) (preferences.VersionSettings, error) {
	return m[user], nil
}

func (m rememberedVersions) SetVersionSettings(_ context.Context, user accounts.ID, enabled bool, groups *bool) (preferences.VersionSettings, error) {
	set := m[user]
	set.Enabled = enabled
	if !enabled {
		set.SeriesGroups = false
	} else if groups != nil {
		set.SeriesGroups = *groups
	}
	m[user] = set
	return set, nil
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
	expectRequest(t, alex, "PUT", path, map[string]bool{"enabled": false, "seriesGroups": true}, 400)
	expectRequest(t, alex, "PUT", path, map[string]any{"enabled": true, "seriesGroups": "yes"}, 400)
	if expectRequest(t, alex, "GET", path, nil, 200)["seriesGroups"] != false {
		t.Fatal("enabled series preferences without opting in")
	}
	expectRequest(t, alex, "PUT", path, map[string]bool{"enabled": true, "seriesGroups": true}, 200)
	if expectRequest(t, alex, "PUT", path, map[string]bool{"enabled": true}, 200)["seriesGroups"] != true ||
		expectRequest(t, other, "GET", path, nil, 200)["seriesGroups"] != false {
		t.Fatal("lost or shared series preferences")
	}
	if expectRequest(t, alex, "PUT", path, map[string]bool{"enabled": false}, 200)["seriesGroups"] != false {
		t.Fatal("disabling version choices kept the series preference on")
	}
	if expectRequest(t, alex, "GET", path, nil, 200)["enabled"] != false {
		t.Fatal("setting still enabled")
	}
}
