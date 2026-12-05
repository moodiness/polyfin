package library

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/stremio"
)

// Programmes from the listings of live TV catalogs without Native EPG.
//
// Sports and event addons list each event as an entry of a TV catalog
// that takes no date: its start in `released`, ISO 8601, or in
// `releaseInfo`, as a time of day with a date ("2026-12-05 19:45",
// "05/12 19:45") or as "LIVE". Such an entry gives its channel one
// programme (see listingVideo), shown as a Native EPG programme is: in the
// guide, in what airs now and among the channel's programmes. A date
// alone, a year, or a time of day without a date gives none.

const (
	// listingLength is the length of a programme whose listing gives no
	// runtime: about that of a match or an event.
	listingLength = 2 * time.Hour
	// listingProgramme identifies the programme of a listing within its
	// channel (see programmeID): one per entry, which keeps its
	// identifier when the event moves, and when it is live.
	listingProgramme = "listing"
)

var (
	// listingClock finds a time of day, "19:45" or "19h45", and the AM or
	// PM of a 12-hour clock after it, "7:45 PM".
	listingClock = regexp.MustCompile(`(?i)(?:^|[^\d])([01]?\d|2[0-3])[:h]([0-5]\d)(?::[0-5]\d)?(?:\s*([ap])\.?m\b\.?)?(?:[^\d]|$)`)
	// listingYearFirst finds a date written year first, "2026-12-05",
	// and listingDayFirst one written day first, "05/12/2026",
	// "05.12.26" or "05/12".
	listingYearFirst = regexp.MustCompile(`(?:^|[^\d])(\d{4})-(\d{1,2})-(\d{1,2})(?:[^\d]|$)`)
	listingDayFirst  = regexp.MustCompile(`(?:^|[^\d:])(\d{1,2})[./](\d{1,2})(?:[./](\d{4}|\d{2}))?(?:[^\d:]|$)`)
	// listingUTC marks a time given in UTC or GMT, and the offset that may
	// follow: "UTC", "GMT+1", "UTC-05:00".
	listingUTC = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:utc|gmt)(?:\s*([+-])(\d{1,2})(?::?([0-5]\d))?)?(?:[^a-z\d:]|$)`)
	// listingZoneName finds a time zone written by its abbreviation, other
	// than UTC and GMT: a listing in it cannot be placed in time.
	listingZoneName = regexp.MustCompile(`\b(?:CES?T|EES?T|WES?T|BST|IST|MSK|[ECMP][SD]?T|AK[SD]T|HST|AES?T|AEDT|JST)\b`)
	// listingLive is a listing that says it is on now.
	listingLive = regexp.MustCompile(`(?i)^[^a-z0-9]*live(?:\s+now)?[^a-z0-9]*$`)
)

// listingVideo makes the programme of a channel's listing, at now: from
// the start its `released` or its `releaseInfo` gives (see listingStart),
// for its runtime, else for listingLength; a listing that says LIVE
// starts now, to the minute. ok is false for a listing that gives no
// start.
func listingVideo(meta stremio.Meta, now time.Time, zone *time.Location) (video stremio.Video, ok bool) {
	if meta.Released == "" && meta.ReleaseInfo == "" {
		return stremio.Video{}, false
	}
	start, ok := listingStart(meta.Released, now, zone)
	if !ok {
		start, ok = listingStart(string(meta.ReleaseInfo), now, zone)
	}
	if !ok {
		if !listingLive.MatchString(string(meta.ReleaseInfo)) && !listingLive.MatchString(meta.Released) {
			return stremio.Video{}, false
		}
		start = now.Truncate(time.Minute)
	}
	length := parseRuntime(string(meta.Runtime))
	if length <= 0 {
		length = listingLength
	}
	return stremio.Video{ID: listingProgramme, Title: meta.Name, Overview: meta.Description, Genres: meta.Genres,
		Thumbnail: cmp.Or(meta.Background, meta.Poster), StartTime: start.UTC().Format(time.RFC3339),
		EndTime: start.Add(length).UTC().Format(time.RFC3339)}, true
}

// listingStart reads the start a listing's text gives: an ISO 8601 time,
// its offset with or without a colon, or a time of day with a date, year
// first or day first, on a 24-hour clock or with AM or PM, read in zone
// unless it says UTC or GMT, with or without an offset. A time in
// another named zone, such as CET, is no start. A date without a year is
// the one of the years around now closest to it. A date alone, or a
// year, is no start.
func listingStart(text string, now time.Time, zone *time.Location) (time.Time, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, false
	}
	// ISO 8601 with its offset, which may lack its colon or the seconds.
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700", "2006-01-02T15:04Z07:00", "2006-01-02T15:04Z0700"} {
		if start, err := time.Parse(layout, text); err == nil {
			return start, true
		}
	}
	clock := listingClock.FindStringSubmatch(text)
	if clock == nil {
		return time.Time{}, false
	}
	hour, _ := strconv.Atoi(clock[1])
	minute, _ := strconv.Atoi(clock[2])
	if meridiem := strings.ToLower(clock[3]); meridiem != "" {
		if hour == 0 || hour > 12 {
			return time.Time{}, false
		}
		hour %= 12
		if meridiem == "p" {
			hour += 12
		}
	}
	if utc := listingUTC.FindStringSubmatch(text); utc != nil {
		hours, _ := strconv.Atoi(utc[2])
		minutes, _ := strconv.Atoi(utc[3])
		if hours > 14 {
			return time.Time{}, false
		}
		offset := hours*3600 + minutes*60
		if utc[1] == "-" {
			offset = -offset
		}
		zone = time.FixedZone("", offset)
	} else if listingZoneName.MatchString(text) {
		return time.Time{}, false
	}
	var year, month, day int
	if date := listingYearFirst.FindStringSubmatch(text); date != nil {
		year, _ = strconv.Atoi(date[1])
		month, _ = strconv.Atoi(date[2])
		day, _ = strconv.Atoi(date[3])
	} else if date := listingDayFirst.FindStringSubmatch(text); date != nil {
		day, _ = strconv.Atoi(date[1])
		month, _ = strconv.Atoi(date[2])
		year, _ = strconv.Atoi(date[3])
		if year > 0 && year < 100 {
			year += 2000
		}
	} else {
		return time.Time{}, false
	}
	at := func(year int) (time.Time, bool) {
		start := time.Date(year, time.Month(month), day, hour, minute, 0, 0, zone)
		return start, start.Month() == time.Month(month) && start.Day() == day
	}
	if year > 0 {
		return at(year)
	}
	var best time.Time
	found := false
	for _, y := range []int{now.Year() - 1, now.Year(), now.Year() + 1} {
		if start, ok := at(y); ok && (!found || start.Sub(now).Abs() < best.Sub(now).Abs()) {
			best, found = start, true
		}
	}
	return best, found
}
