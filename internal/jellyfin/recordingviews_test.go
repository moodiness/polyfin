package jellyfin

import (
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestRecordingsInUserViews(t *testing.T) {
	t.Parallel()
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, member := recordingMember(t, s, newTVAddon(t, false, "").url, false)
	folder := recordingsFolderID.String()
	check := func(route, auth string, count int) {
		t.Helper()
		var views QueryResult
		s.get(t, route, auth, &views)
		seen := 0
		for _, v := range views.Items {
			if v.Id == folder {
				seen++
				if v.Name != "Recordings" || v.ParentId != rootFolderID.String() || v.ImageTags["Primary"] == "" ||
					v.CollectionType != "homevideos" || v.Type != "CollectionFolder" || v.ChildCount == nil || *v.ChildCount != count {
					t.Fatalf("unexpected recordings view: %+v", v)
				}
			}
		}
		if seen > 1 || (seen == 1) != (count > 0) {
			t.Fatalf("%s returned %d recordings views for %d visible recordings", route, seen, count)
		}
	}
	check("/UserViews", token, 0)
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	add := func(name string) string {
		t.Helper()
		var id accounts.ID
		if err := s.pool.QueryRow(t.Context(), `INSERT INTO live_recordings (channel_id, name, overview, start_at, end_at, started_at, ended_at, status)
           VALUES ($1,$2,'A match',now()-interval '2 hours',now(),now()-interval '2 hours',now(),'Completed') RETURNING id`,
			channels.Items[0].Id, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id.String()
	}
	first, last := add("Game one"), add("Game two")
	check("/UserViews", token, 2)
	user := "/Users/" + member.ID.String()
	check(user+"/Views", token, 2)
	latest := "/Items/Latest?ParentId=" + folder + "&Limit=1&Fields=ParentId,Overview,DateCreated"
	var row []BaseItemDto
	s.get(t, latest+"&IncludeItemTypes=Video", token, &row)
	if len(row) != 1 || row[0].Id != last || row[0].ParentId != folder || row[0].Type != "Video" || row[0].Overview == nil ||
		*row[0].Overview != "A match" || row[0].DateCreated == nil {
		t.Fatalf("latest recording: %+v", row)
	}
	var ancestors []BaseItemDto
	s.get(t, "/Items/"+last+"/Ancestors", token, &ancestors)
	if len(ancestors) != 1 || ancestors[0].Id != folder {
		t.Fatalf("recording parents: %+v", ancestors)
	}
	s.get(t, latest+"&IncludeItemTypes=Movie", token, &row)
	if len(row) != 0 {
		t.Fatal("a recording appeared among movies")
	}
	if status, _ := s.call(http.MethodPost, user+"/PlayedItems/"+last, app("tv", token), nil); status != http.StatusOK {
		t.Fatalf("mark played: %d", status)
	}
	s.get(t, latest, token, &row)
	if len(row) != 1 || row[0].Id != first {
		t.Fatalf("unplayed before limit: %+v", row)
	}
	s.get(t, latest+"&IsPlayed=true", token, &row)
	if len(row) != 1 || row[0].Id != last {
		t.Fatalf("latest played: %+v", row)
	}
	var page QueryResult
	s.get(t, "/Items?ParentId="+folder+"&SearchTerm=one", token, &page)
	if len(page.Items) != 1 || page.Items[0].Id != first || page.TotalRecordCount != 1 {
		t.Fatalf("folder search: %+v", page)
	}
	// Apps can open a sorted library from the same home row. A played
	// recording should use neither a slot nor a place in its total.
	third := add("Game three")
	page = QueryResult{}
	if status := s.get(t, "/Items?ParentId="+folder+"&SortBy=SortName&SortOrder=Descending&IsPlayed=false&StartIndex=1&Limit=1", token, &page); status != http.StatusOK ||
		len(page.Items) != 1 || page.Items[0].Id != first || page.TotalRecordCount != 2 || page.StartIndex != 1 {
		t.Errorf("second unplayed recording after %s: %d %+v", third, status, page)
	}
	if status := s.get(t, "/Items/"+folder+"/Ancestors", token, &ancestors); status != http.StatusOK || len(ancestors) != 0 {
		t.Errorf("recordings folder ancestors: %d %+v", status, ancestors)
	}
	s.limit(t, member, func(c *accounts.UserChanges) { c.LiveTv = new(false) })
	check("/UserViews", token, 0)
	s.get(t, latest, token, &row)
	if len(row) != 0 {
		t.Fatal("the latest included recordings without Live TV access")
	}
}

func TestRecordingsWithPaddingAndGenreFilters(t *testing.T) {
	t.Parallel()
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, viewer := recordingMember(t, s, newTVAddon(t, false, "").url, false)
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	channel := channels.Items[0].Id
	// The first recording has already started in its pre-padding, the
	// second is still running in its post-padding.
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO live_recordings (channel_id, name, genres, start_at, end_at, started_at)
		VALUES ($1,'Game','{Sports,Family}',now()+interval '5 minutes',now()+interval '1 hour',now()),
		       ($1,'Results','{Sports,News}',now()-interval '1 hour',now()-interval '1 minute',now()-interval '1 hour')`, channel); err != nil {
		t.Fatal(err)
	}
	url := "/LiveTv/Recordings?IsSports=true&IsInProgress=true&ChannelId=" + channel + "&Fields=ChannelInfo,DateCreated,CanDelete"
	check := func(extra, name string, percent float64) {
		t.Helper()
		var page QueryResult
		if status := s.get(t, url+extra, token, &page); status != http.StatusOK || len(page.Items) != 1 || page.TotalRecordCount != 1 {
			t.Fatalf("%s: %d %+v", extra, status, page)
		}
		dto := page.Items[0]
		if dto.Name != name || dto.ChannelName != channels.Items[0].Name || dto.DateCreated == nil || dto.CanDelete == nil || *dto.CanDelete ||
			dto.CompletionPercentage == nil {
			t.Fatalf("%s: unexpected recording: %+v", extra, dto)
		}
		if got := *dto.CompletionPercentage; got != percent {
			t.Errorf("%s: %.2f%% complete, want %.0f%%", name, got, percent)
		}
	}
	check("&IsKids=true", "Game", 0)
	check("&IsNews=true", "Results", 100)
	s.limit(t, viewer, func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"Family"} })
	check("&Limit=1", "Results", 100)
}
