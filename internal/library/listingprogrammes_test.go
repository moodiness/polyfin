package library

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/stremio"
)

// The listings of event addons give a programme its start as ISO times,
// as a time of day with a date, year or day first, read in the server's
// time zone unless they say UTC, or as LIVE, which starts now; a runtime
// gives its length, else it lasts listingLength. A date alone, a year, or
// a time of day without a date gives none.
func TestListingsGiveTheirProgramme(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 5, 18, 0, 30, 0, time.UTC)
	zone := time.FixedZone("CET", 3600)
	utc := func(text string) time.Time {
		at, _ := time.Parse(time.RFC3339, text)
		return at
	}
	for _, c := range []struct {
		name       string
		meta       stremio.Meta
		start, end time.Time
	}{
		{"ISO start", stremio.Meta{Released: "2026-12-05T19:45:00.000Z"}, utc("2026-12-05T19:45:00Z"), utc("2026-12-05T21:45:00Z")},
		{"ISO start with an offset and a runtime", stremio.Meta{Released: "2026-12-05T20:45:00+01:00", Runtime: "1h 50min"},
			utc("2026-12-05T19:45:00Z"), utc("2026-12-05T21:35:00Z")},
		{"ISO start in releaseInfo", stremio.Meta{ReleaseInfo: "2026-12-06T02:00:00Z", Runtime: "90 min"},
			utc("2026-12-06T02:00:00Z"), utc("2026-12-06T03:30:00Z")},
		{"date and time", stremio.Meta{ReleaseInfo: "2026-12-05 20:00"}, utc("2026-12-05T19:00:00Z"), utc("2026-12-05T21:00:00Z")},
		{"day first without a year", stremio.Meta{ReleaseInfo: "05/12 21:30"}, utc("2026-12-05T20:30:00Z"), utc("2026-12-05T22:30:00Z")},
		{"time first, then the day", stremio.Meta{ReleaseInfo: "21h30 - 06.12.2026"}, utc("2026-12-06T20:30:00Z"), utc("2026-12-06T22:30:00Z")},
		{"in UTC", stremio.Meta{ReleaseInfo: "05.12.26 21:30 UTC"}, utc("2026-12-05T21:30:00Z"), utc("2026-12-05T23:30:00Z")},
		{"next year's first day", stremio.Meta{ReleaseInfo: "01/01 20:00"}, utc("2027-01-01T19:00:00Z"), utc("2027-01-01T21:00:00Z")},
		{"live", stremio.Meta{ReleaseInfo: "LIVE"}, utc("2026-12-05T18:00:00Z"), utc("2026-12-05T20:00:00Z")},
		{"live, marked", stremio.Meta{ReleaseInfo: "🔴 Live now", Runtime: "45 min"}, utc("2026-12-05T18:00:00Z"), utc("2026-12-05T18:45:00Z")},
		{"a start wins over live", stremio.Meta{Released: "2026-12-05T17:30:00Z", ReleaseInfo: "LIVE"},
			utc("2026-12-05T17:30:00Z"), utc("2026-12-05T19:30:00Z")},
		{"UTC with an offset", stremio.Meta{ReleaseInfo: "2026-12-05 20:00 UTC+1"}, utc("2026-12-05T19:00:00Z"), utc("2026-12-05T21:00:00Z")},
		{"GMT with an offset, then the day", stremio.Meta{ReleaseInfo: "Kick-off 20:00 (GMT+2) 05/12"},
			utc("2026-12-05T18:00:00Z"), utc("2026-12-05T20:00:00Z")},
		{"GMT behind", stremio.Meta{ReleaseInfo: "2026-12-05 20:00 GMT-5"}, utc("2026-12-06T01:00:00Z"), utc("2026-12-06T03:00:00Z")},
		{"ISO offset without a colon", stremio.Meta{Released: "2026-12-05T20:00:00+0300"}, utc("2026-12-05T17:00:00Z"), utc("2026-12-05T19:00:00Z")},
		{"12-hour clock", stremio.Meta{ReleaseInfo: "2026-12-05 7:45 PM"}, utc("2026-12-05T18:45:00Z"), utc("2026-12-05T20:45:00Z")},
	} {
		video, ok := listingVideo(c.meta, now, zone)
		if !ok || video.StartTime != c.start.Format(time.RFC3339) || video.EndTime != c.end.Format(time.RFC3339) || video.ID != listingProgramme {
			t.Errorf("%s: %v %+v, want %v to %v", c.name, ok, video, c.start, c.end)
		}
	}
	for _, meta := range []stremio.Meta{
		{ReleaseInfo: "2026"},
		{ReleaseInfo: "2019-2024"},
		{Released: "2026-12-05"},
		{ReleaseInfo: "20:00"},
		{ReleaseInfo: "31/02 20:00"},
		{ReleaseInfo: "Live at the Harbor 2024"},
		{ReleaseInfo: "20:00 CET 05.12.2026"},
		{ReleaseInfo: "2026-12-05 9:30 PM EST"},
		{ReleaseInfo: "2026-12-05 13:30 PM"},
		{},
	} {
		if video, ok := listingVideo(meta, now, zone); ok {
			t.Errorf("%+v gave a programme: %+v", meta, video)
		}
	}
}
