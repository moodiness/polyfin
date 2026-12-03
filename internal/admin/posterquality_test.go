package admin

import (
	"maps"
	"net/http"
	"slices"
	"testing"
)

// The quality badges over posters: which, where and how, none by
// default; a save keeps what it leaves out, and refuses a badge, a place
// or a style the server does not draw, as the preview does.
func TestSettingsPosterQuality(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	administrator := api.signedIn("administrator", true)
	_, body, _ := administrator.call(http.MethodGet, "/settings", nil)
	if quality := names(body["posterQuality"]); len(quality) != 0 || body["posterQualityPlace"] != "bottom-left" || body["posterQualityStyle"] != "pills" {
		t.Errorf("default: %v %v %v", quality, body["posterQualityPlace"], body["posterQualityStyle"])
	}

	base := map[string]any{"serverName": "Polyfin", "quickConnectEnabled": true, "language": "en"}
	set := maps.Clone(base)
	set["posterQuality"] = []string{"atmos", "4k"}
	set["posterQualityPlace"], set["posterQualityStyle"] = "bottom-right", "band"
	if status, body, _ := administrator.call(http.MethodPut, "/settings", set); status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, body)
	} else if quality := names(body["posterQuality"]); !slices.Equal(quality, []string{"4k", "atmos"}) ||
		body["posterQualityPlace"] != "bottom-right" || body["posterQualityStyle"] != "band" {
		t.Errorf("saved: %v %v %v", quality, body["posterQualityPlace"], body["posterQualityStyle"])
	}
	if status, _, _ := administrator.call(http.MethodPut, "/settings", base); status != http.StatusOK {
		t.Fatalf("saving without them: %d", status)
	}
	if got := api.store.Settings(); !slices.Equal(got.PosterQuality, []string{"4k", "atmos"}) || got.PosterQualityPlace != "bottom-right" ||
		got.PosterQualityStyle != "band" {
		t.Errorf("kept: %v %q %q", got.PosterQuality, got.PosterQualityPlace, got.PosterQualityStyle)
	}

	for field, c := range map[string]struct {
		value any
		code  string
	}{
		"posterQuality":      {[]string{"4k", "4k"}, "invalid_poster_quality"},
		"posterQualityPlace": {"top", "invalid_poster_quality_place"},
		"posterQualityStyle": {"ribbon", "invalid_poster_quality_style"},
	} {
		bad := maps.Clone(base)
		bad[field] = c.value
		if status, body, _ := administrator.call(http.MethodPut, "/settings", bad); status != http.StatusBadRequest || body["error"] != c.code {
			t.Errorf("%s %v: %d %v", field, c.value, status, body)
		}
	}

	for query, code := range map[string]string{
		"size=medium&quality=4k&quality=hdr&qualityPlace=bottom-center&qualityStyle=band": "",
		"size=medium":                         "",
		"size=medium&quality=8k":              "invalid_poster_quality",
		"size=medium&quality=hdr&quality=hdr": "invalid_poster_quality",
		"size=medium&qualityPlace=top":        "invalid_poster_quality_place",
		"size=medium&qualityStyle=ribbon":     "invalid_poster_quality_style",
		"size=huge&quality=4k":                "invalid_poster_badge_size",
	} {
		status, body, _ := administrator.call(http.MethodGet, "/settings/poster-previews?"+query, nil)
		switch {
		case code == "" && status != http.StatusOK:
			t.Errorf("%s: %d %v", query, status, body)
		case code != "" && (status != http.StatusBadRequest || body["error"] != code):
			t.Errorf("%s: %d %v, want %s", query, status, body, code)
		}
	}
}
