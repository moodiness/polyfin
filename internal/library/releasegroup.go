package library

import (
	"path"
	"regexp"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/episodename"
	"github.com/moodiness/polyfin/internal/localization"
)

// ReleaseGroupID identifies a file's release group within this series.
// Use only the file name, never a URL, a display label or an addon's
// binge group (which may be the same for every file of the addon).
func (v *Version) ReleaseGroupID() accounts.ID {
	if v.SeriesID != (accounts.ID{}) {
		if group := releaseGroup(v.Filename); group != "" {
			return itemID("release-group|" + v.SeriesID.String() + "|" + group)
		}
	}
	return accounts.ID{}
}

// A trailing group follows a video or source tag. Requiring that tag
// keeps a hyphen in an episode title from naming a group. Some releases
// put the group in brackets before the title instead.
func releaseGroup(filename string) string {
	if len(filename) > 1024 || strings.ContainsAny(filename, "/\\:?#\r\n") || !episodename.Video(filename) {
		return ""
	}
	name := strings.TrimSuffix(filename, path.Ext(filename))
	var group string
	if rest, ok := strings.CutPrefix(name, "["); ok {
		if tag, title, found := strings.Cut(rest, "]"); found && strings.TrimSpace(title) != "" {
			group = groupTag(tag)
		}
	}
	dash := strings.LastIndexByte(name, '-')
	if dash <= 0 {
		return group
	}
	before := name[:dash]
	tag := strings.ToLower(before[strings.LastIndexAny(before, " ._-")+1:])
	if labelCodecs[tag] == "" && tierWords[tag] == "" && LabelHeight(tag) == 0 &&
		tag != "264" && tag != "265" && tag != "dl" && tag != "rip" {
		return group
	}
	suffix := groupTag(name[dash+1:])
	if suffix == "" {
		return group
	}
	if group != "" && group != suffix {
		return ""
	}
	return suffix
}

var (
	groupName   = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{1,23}$`)
	checksumTag = regexp.MustCompile(`^[0-9a-f]{8}$`)
)

// Ignore common quality, language and checksum tags in either position.
func groupTag(tag string) string {
	tag = strings.ToLower(tag)
	if !groupName.MatchString(tag) || !strings.ContainsAny(tag, "abcdefghijklmnopqrstuvwxyz") ||
		checksumTag.MatchString(tag) || releaseMark(tag) || LabelHeight(tag) != 0 ||
		labelLanguages[tag] != "" || localization.KnownLanguage(tag) || multiWords[tag] ||
		subtitleMarkers[tag] || strings.HasPrefix(tag, "vost") ||
		labelCodecs[tag] != "" || highRangeWords[tag] || tierWords[tag] != "" ||
		formatWords[tag] != "" || losslessWords[tag] || editionWords[tag] != "" {
		return ""
	}
	switch tag {
	case "dl", "rip", "ray", "sdr", "aac", "ac3", "dts", "10bit", "8bit", "proper", "repack", "complete", "dub", "dubbed":
		return ""
	}
	return tag
}
