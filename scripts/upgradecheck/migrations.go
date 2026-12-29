package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// migration is a migration the candidate ships, or one a database
// applied: its version, name and checksum, the SHA-256 of its file, as
// internal/database records it in schema_migrations.
type migration struct {
	version  int
	name     string
	checksum string
}

func (m migration) String() string { return fmt.Sprintf("%04d_%s", m.version, m.name) }

var migrationFile = regexp.MustCompile(`^([0-9]{4})_([a-z0-9_]+)\.sql$`)

// shippedMigrations checks the same sequence of *.sql files as the
// server before the first image starts. ReadDir sorts the four-digit
// versions in order, so a duplicate cannot replace an earlier file.
func shippedMigrations(folder string) ([]migration, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	var shipped []migration
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationFile.FindStringSubmatch(entry.Name())
		if match == nil || entry.IsDir() {
			return nil, fmt.Errorf("migration %q is not named NNNN_name.sql", entry.Name())
		}
		version, _ := strconv.Atoi(match[1])
		if version != len(shipped)+1 {
			return nil, fmt.Errorf("expected migration %04d, found %s", len(shipped)+1, entry.Name())
		}
		body, err := os.ReadFile(filepath.Join(folder, entry.Name()))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(body)
		shipped = append(shipped, migration{version: version, name: match[2], checksum: hex.EncodeToString(sum[:])})
	}
	if len(shipped) == 0 {
		return nil, fmt.Errorf("%s holds no migration", folder)
	}
	return shipped, nil
}

// compareMigrations reads schema_migrations in version order, one row
// per line. Report every difference. A stray high version must not
// make the check visit every integer between it and the last file.
func compareMigrations(rows string, shipped []migration) error {
	var lines []string
	last := 0
	missingThrough := func(version int) {
		for last < min(version, len(shipped)) {
			lines = append(lines, fmt.Sprintf("%s: shipped, not applied", shipped[last]))
			last++
		}
	}
	row := 0
	for line := range strings.Lines(rows) {
		row++
		number, rest, _ := strings.Cut(strings.TrimRight(line, "\r\n"), "|")
		name, checksum, ok := strings.Cut(rest, "|")
		version, err := strconv.Atoi(number)
		if err != nil || !ok || name == "" || checksum == "" || strings.Contains(checksum, "|") {
			lines = append(lines, fmt.Sprintf("row %d: expected version, name and checksum", row))
			continue
		}
		if version <= last {
			lines = append(lines, fmt.Sprintf("row %d: version %d must follow %d", row, version, last))
			continue
		}
		missingThrough(version - 1)
		last = version
		a := migration{version: version, name: name, checksum: checksum}
		if version > len(shipped) {
			lines = append(lines, fmt.Sprintf("%s: applied, not shipped", a))
			continue
		}
		s := shipped[version-1]
		if a.name != s.name {
			lines = append(lines, fmt.Sprintf("%s: applied as %s", s, a))
		} else if a.checksum != s.checksum {
			lines = append(lines, fmt.Sprintf("%s: applied with checksum %s, shipped with %s", s, a.checksum, s.checksum))
		}
	}
	missingThrough(len(shipped))
	if len(lines) == 0 {
		return nil
	}
	return &stepError{check: "schema_migrations", err: errors.New(strings.Join(lines, "\n"))}
}
