package jellyfin

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"
)

// MaxStartDate includes the programme starting at that instant, both in
// a short listing and in a page of the grid. A tick earlier excludes it.
func TestXMLTVIncludesProgrammeAtMaxStartDate(t *testing.T) {
	t.Parallel()
	s, token, _ := guidedTV(t)
	var all QueryResult
	s.get(t, "/LiveTv/Programs?IsMovie=true", token, &all)
	i := slices.IndexFunc(all.Items, func(p BaseItemDto) bool { return p.Name == "Late Movie" })
	if i < 0 || all.Items[i].StartDate == nil || all.Items[i].ChannelId == nil {
		t.Fatalf("missing XMLTV movie in %v", programNames(all))
	}
	start, channel := time.Time(*all.Items[i].StartDate).UTC(), *all.Items[i].ChannelId
	for _, before := range []time.Duration{0, 100 * time.Nanosecond} {
		upper := start.Add(-before).Format(time.RFC3339Nano)
		want := []string{"Talk Show"}
		if before == 0 {
			want = append(want, "Late Movie")
		}
		var short, page QueryResult
		s.get(t, "/LiveTv/Programs?ChannelIds="+channel+"&MinEndDate="+start.Add(-time.Minute).Format(time.RFC3339)+
			"&MaxStartDate="+upper, token, &short)
		status, body := s.call(http.MethodPost, "/LiveTv/Programs", app("web", token), map[string]any{
			"ChannelIds": channel, "MinEndDate": start.Add(-2 * time.Hour).Format(time.RFC3339), "MaxStartDate": upper,
			"EnableImages": false, "EnableUserData": false, "EnableTotalRecordCount": false, "Limit": 2,
		})
		if status != http.StatusOK || json.Unmarshal(body, &page) != nil {
			t.Fatalf("grid: %d %s", status, body)
		}
		for name, result := range map[string]QueryResult{"short": short, "grid": page} {
			if got := programNames(result); !slices.Equal(got, want) || result.TotalRecordCount != len(want) {
				t.Errorf("%s at %s: %q (%d), want %q", name, upper, got, result.TotalRecordCount, want)
			}
		}
	}
}
