package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLatestReleaseLeavesOutPrereleasesTheCandidateAndUnpublishedImages(t *testing.T) {
	t.Parallel()
	tags := []string{"v0.9.1", "v0.90.0", "v0.89.2", "v0.91.0-rc.1", "v0.91.0"}
	published := func(string) bool { return true }
	for except, want := range map[string]string{"dev": "0.91.0", "0.91.0": "0.90.0"} {
		if got, err := latestRelease(tags, except, published); err != nil || got != want {
			t.Errorf("latestRelease(tags, %q) = %q, %v; want %q", except, got, err, want)
		}
	}
	// A release tagged before its image is published is passed over for
	// the one before it, the newest asked first.
	var asked []string
	notYet := func(version string) bool {
		asked = append(asked, version)
		return version != "0.91.0"
	}
	if got, err := latestRelease(tags, "dev", notYet); err != nil || got != "0.90.0" || !slices.Equal(asked, []string{"0.91.0", "0.90.0"}) {
		t.Errorf("with 0.91.0's image unpublished: %q, %v, asked %v; want 0.90.0, asked 0.91.0 then 0.90.0", got, err, asked)
	}
	if _, err := latestRelease(tags, "dev", func(string) bool { return false }); err == nil {
		t.Error("releases none of whose images is published have a latest release")
	}
	if _, err := latestRelease([]string{"v0.91.0-rc.1"}, "dev", published); err == nil {
		t.Error("a list of prereleases has a latest release")
	}
}

// The tags before a commit are those of its history: not the commit's own,
// which a release has before its image is published, nor another branch's.
func TestTagsBeforeACommitAreThoseOfItsHistory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.org"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "first")
	git("tag", "v0.1.0")
	git("commit", "-q", "--allow-empty", "-m", "second")
	git("tag", "-a", "v0.2.0", "-m", "Polyfin 0.2.0")
	git("switch", "-q", "-c", "other", "HEAD~1")
	git("commit", "-q", "--allow-empty", "-m", "elsewhere")
	git("tag", "v0.9.0")
	git("switch", "-q", "main")
	git("commit", "-q", "--allow-empty", "-m", "third")
	git("tag", "-a", "v0.3.0", "-m", "Polyfin 0.3.0")
	tags, err := tagsBefore(t.Context(), dir, "HEAD")
	if slices.Sort(tags); err != nil || !slices.Equal(tags, []string{"v0.1.0", "v0.2.0"}) {
		t.Errorf("tagsBefore = %v, %v; want v0.1.0 and v0.2.0", tags, err)
	}
}

func TestReleaseImageRunsTheEmbeddedDatabaseOfEarlyReleasesFromTheirAioTags(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ version, database, want string }{
		{"0.71.0", embedded, "r:0.71.0-aio"},
		{"0.72.3", embedded, "r:0.72.3-aio"},
		{"0.71.0", external, "r:0.71.0"},
		{"0.73.0", embedded, "r:0.73.0"},
		{"0.90.0", embedded, "r:0.90.0"},
	} {
		if got := releaseImage("r", c.version, c.database); got != c.want {
			t.Errorf("releaseImage(%s, %s) = %s, want %s", c.version, c.database, got, c.want)
		}
	}
}

func TestShippedMigrationsRequireTheServerSequence(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"0000_zero.sql", "0001_duplicate.sql", "0003_gap.sql", "2_bad.sql"} {
		folder := t.TempDir()
		for _, name := range []string{"0001_accounts.sql", file} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte("SELECT 1;"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := shippedMigrations(folder); err == nil {
			t.Errorf("accepted %s beside 0001_accounts.sql", file)
		}
	}
}

func TestMigrationRowsCannotBeSilentlyIgnored(t *testing.T) {
	t.Parallel()
	shipped := []migration{{1, "accounts", "aa"}}
	for _, row := range []string{"0|zero|cc", "-1|negative|dd", "1|duplicate|ee", "oops|broken|ff", "2|truncated", "2|newer|aa|extra"} {
		if err := compareMigrations(row+"\n1|accounts|aa\n", shipped); err == nil {
			t.Errorf("accepted an extra migration row %q", row)
		}
	}
	err := compareMigrations("1|accounts|aa\n2147483647|newer|ff", shipped)
	if err == nil || !strings.Contains(err.Error(), "2147483647_newer: applied, not shipped") {
		t.Errorf("unexpected migration with a high version: %v", err)
	}
}

func TestCompareMigrationsNamesEachDifference(t *testing.T) {
	t.Parallel()
	shipped := []migration{
		{1, "accounts", "aa"}, {2, "items", "bb"}, {3, "playlists", "cc"}, {4, "rows", "dd"},
	}
	if err := compareMigrations("1|accounts|aa\n2|items|bb\n3|playlists|cc\n4|rows|dd\n", shipped); err != nil {
		t.Fatalf("the same migrations differ: %v", err)
	}
	err := compareMigrations("1|accounts|aa\n2|items|b0\n3|lists|cc\n5|newer|ee\n", shipped)
	var failed *stepError
	if !errors.As(err, &failed) || failed.check != "schema_migrations" {
		t.Fatalf("compareMigrations = %v, want a failed check of schema_migrations", err)
	}
	for _, want := range []string{
		"0002_items: applied with checksum b0, shipped with bb",
		"0003_playlists: applied as 0003_lists",
		"0004_rows: shipped, not applied",
		"0005_newer: applied, not shipped",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the failure lacks %q:\n%v", want, err)
		}
	}
}

func TestCompareObservationsNamesWhatDifferedAndLeavesOutWhatIsNew(t *testing.T) {
	t.Parallel()
	before := observations{"settings": {"serverName": "Maison", "playedPercent": "85"}, "user data": {"alice: Beach Day": "played"}}
	after := observations{"settings": {"serverName": "Polyfin", "playedPercent": "85", "added": "yes"}, "user data": {}}
	err := compareObservations(before, after)
	var failed *stepError
	if !errors.As(err, &failed) || failed.check != "settings, user data" {
		t.Fatalf("compareObservations = %v, want failed checks of settings and user data", err)
	}
	for _, want := range []string{`serverName: was "Maison", now "Polyfin"`, `alice: Beach Day: was "played", now absent`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the failure lacks %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "playedPercent") || strings.Contains(err.Error(), "added") {
		t.Errorf("the failure names a fact that did not change:\n%v", err)
	}
	if err := compareObservations(before, before); err != nil {
		t.Errorf("the same facts differ: %v", err)
	}
}
