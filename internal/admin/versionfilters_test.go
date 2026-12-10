package admin

import (
	"net/http"
	"slices"
	"testing"
)

// A group's and a user's version filters go through the admin API as they
// are kept: languages by their ISO 639-2/B code, each once, kinds and
// codecs in their lists' order. A language that is not one is refused
// with invalid_version_languages, and a member following the group cannot
// change the filters without making the section their own.
func TestVersionFiltersThroughTheAdminAPI(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	admin := api.signedIn("admin", true)
	group := createdID(t, admin, "/groups", map[string]any{"name": "Kids"})
	sam := createdID(t, admin, "/users", map[string]any{"name": "sam", "password": "correct horse"})
	if status, body, _ := admin.call(http.MethodPost, "/groups/"+group+"/members", map[string]any{"userIds": []string{sam}}); status != http.StatusOK {
		t.Fatalf("joining: %d %v", status, body)
	}

	status, kids, _ := admin.call(http.MethodPatch, "/groups/"+group, map[string]any{"versionFilters": map[string]any{
		"hiddenReleases": []string{"early", "cam"}, "hiddenCodecs": []string{"hevc"}, "largerGb": 40,
		"words": []string{" Sample ", "sample"}, "audioLanguages": []string{"fr", "fra", "it-IT"}}})
	want := map[string]any{"hiddenReleases": []any{"cam", "early"}, "hiddenCodecs": []any{"hevc"}, "largerGb": 40.0,
		"words": []any{"Sample"}, "audioLanguages": []any{"fre", "ita"}}
	if status != http.StatusOK || !sameFilters(kids["versionFilters"], want) {
		t.Fatalf("the group's filters: %d %v", status, kids["versionFilters"])
	}
	users := api.users(t, admin)
	at := slices.IndexFunc(users, func(user map[string]any) bool { return user["id"] == sam })
	if at < 0 || !sameFilters(users[at]["versionFilters"], want) {
		t.Errorf("the member's filters: %v", users)
	}

	if status, body, _ := admin.call(http.MethodPatch, "/groups/"+group, map[string]any{"versionFilters": map[string]any{
		"audioLanguages": []string{"mul"}}}); status != http.StatusBadRequest || body["error"] != "invalid_version_languages" {
		t.Errorf("several languages kept: %d %v", status, body)
	}
	own := map[string]any{"versionFilters": map[string]any{"largerGb": 4}}
	if status, body, _ := admin.call(http.MethodPatch, "/users/"+sam, own); status != http.StatusConflict || body["error"] != "follows_group" {
		t.Errorf("a follower's filters: %d %v", status, body)
	}
	own["ownSections"] = []string{"versions"}
	status, member, _ := admin.call(http.MethodPatch, "/users/"+sam, own)
	if status != http.StatusOK || !sameFilters(member["versionFilters"], map[string]any{"hiddenReleases": []any{}, "hiddenCodecs": []any{},
		"largerGb": 4.0, "words": []any{}, "audioLanguages": []any{}}) || !slices.Equal(member["ownSections"].([]any), []any{"versions"}) {
		t.Errorf("filters made own: %d %v %v", status, member["versionFilters"], member["ownSections"])
	}
}

// The languages offered to version filters are those they keep: none
// that states no language, several or an undetermined one, nor the
// uncoded languages.
func TestVersionFiltersOfferOnlyLanguagesTheyKeep(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	admin := api.signedIn("admin", true)
	status, choices, _ := admin.call(http.MethodGet, "/user-content-choices", nil)
	if status != http.StatusOK {
		t.Fatalf("choices: %d %v", status, choices)
	}
	codes := map[string]bool{}
	for _, language := range choices["languages"].([]any) {
		codes[language.(map[string]any)["code"].(string)] = true
	}
	for _, code := range []string{"mul", "und", "zxx", "mis"} {
		if codes[code] {
			t.Errorf("%s is offered", code)
		}
	}
	if !codes["fre"] || !codes["eng"] {
		t.Errorf("French or English missing among %d languages", len(codes))
	}
}

// sameFilters compares a versionFilters answer with want, field by field.
func sameFilters(got any, want map[string]any) bool {
	filters, ok := got.(map[string]any)
	if !ok || len(filters) != len(want) {
		return false
	}
	for key, value := range want {
		if list, isList := value.([]any); isList {
			if answer, ok := filters[key].([]any); !ok || !slices.Equal(answer, list) {
				return false
			}
		} else if filters[key] != value {
			return false
		}
	}
	return true
}
