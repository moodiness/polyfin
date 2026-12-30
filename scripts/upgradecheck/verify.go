package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// releaseFiles are the expectations shared by the Docker upgrades and
// the read-only check on a running installation. Take both from the same
// checkout so a new release needs no list of checksums in the script.
type releaseFiles struct {
	migrations []migration
	script     [sha256.Size]byte
}

func readRelease(folder string) (releaseFiles, error) {
	migrations, err := shippedMigrations(folder)
	if err != nil {
		return releaseFiles{}, err
	}
	script, err := os.ReadFile("internal/server/webclient.min.js")
	if err != nil {
		return releaseFiles{}, err
	}
	return releaseFiles{migrations, sha256.Sum256(script)}, nil
}

func verifyInstalled(ctx context.Context, address, version, folder string, input io.Reader) error {
	base, err := url.Parse(address)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || version == "" {
		return errors.New("give the server's base URL without credentials, query or fragment, and the expected version")
	}
	files, err := readRelease(folder)
	if err != nil {
		return err
	}
	rows, err := readLimited(input)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errors.New("expected migration rows on standard input")
	}
	if err := files.verify(ctx, newAPI(strings.TrimRight(address, "/")), version, string(rows)); err != nil {
		return err
	}
	fmt.Printf("Verified Polyfin %s, %d migrations and the web player script\n", version, len(files.migrations))
	return nil
}

func (f releaseFiles) verify(ctx context.Context, a *api, version, rows string) error {
	if err := compareMigrations(rows, f.migrations); err != nil {
		return err
	}
	// A proxy can answer 200 with a sign-in page or an older script.
	// Keep response bodies, which may contain local details, out of errors.
	get := func(path string) ([]byte, error) {
		body, status, err := a.send(ctx, nobody, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("GET %s answered %d, want 200", path, status)
		}
		return body, nil
	}
	body, err := get("/admin/api/status")
	if err != nil {
		return err
	}
	var status struct {
		Version, Database string
		SetupRequired     *bool
		WebClient         bool
	}
	if json.Unmarshal(body, &status) != nil || status.Database != "ready" || status.SetupRequired == nil || *status.SetupRequired || !status.WebClient {
		return errors.New("expected a configured server with a ready database and web player at /admin/api/status")
	}
	if version == "" || status.Version != version {
		return fmt.Errorf("server reports version %q, want %q", status.Version, version)
	}
	page, err := get("/web/index.html")
	if err != nil {
		return err
	}
	// internal/server versions polyfin.js with the first eight bytes
	// of its SHA-256. Follow the same URL that the web player loads.
	src := fmt.Sprintf("polyfin.js?v=%x", f.script[:8])
	if !bytes.Contains(page, []byte(`<script src="`+src+`"`)) {
		return fmt.Errorf("web player does not link %s", src)
	}
	script, err := get("/web/" + src)
	if err != nil {
		return err
	}
	if sha256.Sum256(script) != f.script {
		return fmt.Errorf("served %s differs from internal/server/webclient.min.js", src)
	}
	return nil
}
