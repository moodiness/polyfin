package library

import (
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestReleaseGroupUsesOnlyRecognizableFilenameTags(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"Show.S01E02.1080p.WEB-DL.H.264-North7.mkv",
		"Show.S01E03.2160p.WEB-DL-NORTH7.MP4",
		"[north7] Show - 04 [1080p] [A8BE1234].mkv",
		"[North7] Show - 05.x265-north7.mkv",
		"Show.S01E06.720p-North7.avi",
	} {
		if got := releaseGroup(name); got != "north7" {
			t.Errorf("%q gives %q", name, got)
		}
	}
	for _, name := range []string{
		"Show.S01E01.WEB-DL.mkv", "Show.S01E02.Blu-ray.mkv", "Show.S01E03.Well-Known.mkv",
		"Show.S01E04.HEVC-ENG.mkv", "Show.S01E05.1080p-x265.mkv", "Show.720p-Repack.mkv",
		"[FR] Show.mkv", "[EN] Show.mkv", "[VOSTFR] Show.mkv", "[Subbed] Show.mkv",
		"Show.S01E05.x264-ES.mkv", "[Legendado] Show.mkv", "[VOSE] Show.mkv",
		"[MULTI] Show.mkv", "[1080p] Show.mkv", "[HDR] Show.mkv", "[A8BE1234] Show.mkv",
		"[North7] Show.S01E06.x264-South.mkv", "[S01E01] Show.mkv", "[12345] Show.mkv",
		"https://files.invalid/Show.x264-North7.mkv", "Show.x264-North7.mkv?key=private",
		"dir/Show.x264-North7.mkv", "dir\\Show.x264-North7.mkv", "Show.x264-North7.srt",
		"Show.1080p-" + strings.Repeat("x", 25) + ".mkv", "",
	} {
		if got := releaseGroup(name); got != "" {
			t.Errorf("%q gave spurious group %q", name, got)
		}
	}
	v := Version{SeriesID: accounts.ID{1}, Name: "[north7] Show.mkv", URL: "https://example.test/Show.x264-North7.mkv"}
	if v.ReleaseGroupID() != (accounts.ID{}) {
		t.Fatal("read the label or URL")
	}
	v.Filename = "Show.1080p-North7.mkv"
	group := v.ReleaseGroupID()
	v.SeriesID = accounts.ID{2}
	if group == (accounts.ID{}) || v.ReleaseGroupID() == group {
		t.Fatal("group is missing or not scoped to the series")
	}
	v.SeriesID = accounts.ID{}
	if v.ReleaseGroupID() != (accounts.ID{}) {
		t.Fatal("a movie supplied a group")
	}
}
