package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/desktop/update"
)

// keyPair makes a key with keygen, ML-DSA-87 when pq, in a folder keygen
// makes, and returns its private key's file contents and its public key
// as printed.
func keyPair(t *testing.T, pq bool) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "keys")
	path := filepath.Join(dir, "release.key")
	args := []string{"keygen", "-out", path}
	if pq {
		args = []string{"keygen", "-mldsa", "-out", path}
	}
	var out bytes.Buffer
	if err := run(args, os.Getenv, update.Keys{}, time.Now(), &out); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("the private key's file: %v, %v", info, err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 && os.PathSeparator == '/' {
		t.Errorf("the folder keygen made: %v, %v", info, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	size := ed25519.SeedSize
	if pq {
		size = mldsa.PrivateKeySize
	}
	if seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data))); err != nil || len(seed) != size {
		t.Errorf("the private key is not a 32-byte seed in base64: %d bytes, %v", len(seed), err)
	}
	if strings.Contains(out.String(), strings.TrimSpace(string(data))) {
		t.Error("keygen printed the private key")
	}
	fields := strings.Fields(out.String())
	public := fields[len(fields)-1]
	if pq {
		if keys, err := update.ParseMLDSAKeys(public); err != nil || len(keys) != 1 {
			t.Fatalf("the ML-DSA public key printed: %v, %v", keys, err)
		}
	} else if keys, err := update.ParseKeys(public); err != nil || len(keys) != 1 {
		t.Fatalf("the public key printed: %v, %v", keys, err)
	}
	if err := run(args, os.Getenv, update.Keys{}, time.Now(), &out); err == nil {
		t.Error("keygen replaced a key")
	}
	return string(data), public
}

// carried are the keys the app carries, as releaseKeys and
// releaseMLDSAKeys give them.
func carried(t *testing.T, ed25519Keys, mldsaKeys string) update.Keys {
	t.Helper()
	ed, err := update.ParseKeys(ed25519Keys)
	if err != nil {
		t.Fatal(err)
	}
	pq, err := update.ParseMLDSAKeys(mldsaKeys)
	if err != nil {
		t.Fatal(err)
	}
	return update.Keys{Ed25519: ed, MLDSA: pq}
}

// The workflow's manifest lists the packages, signed with the keys of the
// secrets, each of which must be one the app carries; verify checks it
// and the packages; renew re-dates it, signed as it was, only once its
// signatures check, even after it expired.
func TestManifestVerifyAndRenew(t *testing.T) {
	t.Parallel()
	private, public := keyPair(t, false)
	_, spare := keyPair(t, false)
	pqPrivate, pqPublic := keyPair(t, true)
	_, pqSpare := keyPair(t, true)
	keys := carried(t, spare+","+public, pqSpare+","+pqPublic)
	variables := map[string]string{KeyVariable: private, MLDSAKeyVariable: pqPrivate}
	env := func(name string) string { return variables[name] }
	dir := t.TempDir()
	packages := []string{filepath.Join(dir, "Polyfin-Desktop-1.4.0-macos-arm64.dmg"), filepath.Join(dir, "polyfin-desktop_1.4.0_amd64.deb")}
	for i, path := range packages {
		if err := os.WriteFile(path, bytes.Repeat([]byte{byte(i)}, 1000+i), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := filepath.Join(dir, update.ManifestName("1.4.0"))
	issued := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	args := append([]string{"manifest", "-version", "1.4.0", "-out", manifest}, packages...)
	if err := run(args, env, keys, issued, &out); err != nil {
		t.Fatal(err)
	}
	if err := run(append([]string{"verify", "-in", manifest}, packages...), env, keys, issued.Add(time.Hour), &out); err != nil {
		t.Errorf("verify: %v", err)
	}
	data, _ := os.ReadFile(manifest)
	m, err := update.Verify(data, keys, issued)
	if err != nil || len(m.Files) != 2 || m.Files[1].Size != 1001 || !m.Expires.Equal(issued.Add(defaultValidity)) {
		t.Fatalf("manifest = %+v, %v", m, err)
	}
	// The app needs the ML-DSA signature too.
	if _, err := update.Verify(data, update.Keys{Ed25519: keys.Ed25519}, issued); !errors.Is(err, update.ErrSignature) {
		t.Errorf("verified without ML-DSA keys: %v", err)
	}

	// Other keys than those the app carries sign nothing, and each
	// secret must be set.
	for name, c := range map[string]struct {
		keys update.Keys
		env  func(string) string
		want string
	}{
		"unknown ed25519 key": {carried(t, spare, pqPublic), env, "of " + KeyVariable},
		"unknown ML-DSA key":  {carried(t, public, pqSpare), env, "of " + MLDSAKeyVariable},
		"no ML-DSA key": {keys, func(name string) string {
			if name == KeyVariable {
				return private
			}
			return ""
		}, MLDSAKeyVariable + " is not set"},
		"keys swapped": {keys, func(name string) string {
			return map[string]string{KeyVariable: pqPrivate, MLDSAKeyVariable: private}[name]
		}, "of " + KeyVariable},
	} {
		for _, command := range [][]string{args, {"key"}} {
			if err := run(command, c.env, c.keys, issued, &out); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s, %s: %v", name, command[0], err)
			}
		}
	}
	out.Reset()
	if err := run([]string{"key"}, env, keys, issued, &out); err != nil {
		t.Errorf("key: %v", err)
	}
	if text := out.String(); !strings.Contains(text, public) || !strings.Contains(text, pqPublic) ||
		strings.Contains(text, strings.TrimSpace(private)) || strings.Contains(text, strings.TrimSpace(pqPrivate)) {
		t.Errorf("key printed:\n%s", text)
	}
	// A package changed since is caught.
	if err := os.WriteFile(packages[0], []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(append([]string{"verify", "-in", manifest}, packages...), env, keys, issued, &out); err == nil {
		t.Error("verify accepted a changed package")
	}

	// Expired, it is renewed for another 30 days from now.
	later := issued.Add(40 * 24 * time.Hour)
	if err := run([]string{"verify", "-in", manifest}, env, keys, later, &out); !errors.Is(err, update.ErrExpired) {
		t.Errorf("verify once expired: %v", err)
	}
	renewed := filepath.Join(dir, "renewed.json")
	if err := run([]string{"renew", "-in", manifest, "-out", renewed}, env, keys, later, &out); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(renewed)
	if again, err := update.Verify(data, keys, later); err != nil || !again.Issued.Equal(later) || len(again.Files) != 2 ||
		again.Files[0] != m.Files[0] {
		t.Errorf("renewed = %+v, %v", again, err)
	}

	// A manifest of a release before the ML-DSA signature, as the
	// release workflow signed them then, is renewed with ed25519 alone,
	// in that format, once its signature checks.
	edKey, err := update.ParsePrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	before := m
	before.SignedMLDSA = false
	payload, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	ed25519Only, err := json.MarshalIndent(struct {
		Manifest  json.RawMessage `json:"manifest"`
		Signature []byte          `json:"signature"`
	}{payload, ed25519.Sign(edKey, append([]byte("polyfin release manifest v1\n"), payload...))}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(dir, "previous.json")
	if err := os.WriteFile(previous, ed25519Only, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"verify", "-in", previous}, env, keys, issued, &out); !errors.Is(err, update.ErrSignature) {
		t.Errorf("verify of a manifest without an ML-DSA signature: %v", err)
	}
	// Renewed twice: the renewed manifest's signature checks too.
	for _, in := range []string{previous, renewed} {
		if err := run([]string{"renew", "-in", in, "-out", renewed}, env, keys, later.Add(time.Hour), &out); err != nil {
			t.Fatalf("renew of a manifest without an ML-DSA signature: %v", err)
		}
		data, _ = os.ReadFile(renewed)
		var file struct {
			Manifest update.Manifest `json:"manifest"`
		}
		if err := json.Unmarshal(data, &file); err != nil || bytes.Contains(data, []byte("mldsa")) || !file.Manifest.Issued.Equal(later.Add(time.Hour)) ||
			len(file.Manifest.Files) != 2 {
			t.Errorf("renewed without an ML-DSA signature: %v\n%s", err, data)
		}
		if _, err := update.Verify(data, keys, later); !errors.Is(err, update.ErrSignature) {
			t.Errorf("verify of the renewed manifest without an ML-DSA signature: %v", err)
		}
	}

	// A manifest edited since it was signed is not renewed, with or
	// without its ML-DSA signature, nor one signed both ways stripped of
	// its ML-DSA signature, or whose ML-DSA signature does not check.
	original, _ := os.ReadFile(manifest)
	var file map[string]json.RawMessage
	if err := json.Unmarshal(original, &file); err != nil {
		t.Fatal(err)
	}
	var signature []byte
	if err := json.Unmarshal(file["mldsa87_signature"], &signature); err != nil || len(signature) == 0 {
		t.Fatalf("the ML-DSA signature: %v", err)
	}
	delete(file, "mldsa87_signature")
	stripped, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	signature[0] ^= 1
	if file["mldsa87_signature"], err = json.Marshal(signature); err != nil {
		t.Fatal(err)
	}
	broken, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"tampered":                  bytes.Replace(original, []byte(`1001`), []byte(`1002`), 1),
		"tampered, ed25519 only":    bytes.Replace(ed25519Only, []byte(`1001`), []byte(`1002`), 1),
		"stripped of its ML-DSA":    stripped,
		"a broken ML-DSA signature": broken,
	} {
		tampered := filepath.Join(dir, "tampered.json")
		if err := os.WriteFile(tampered, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := run([]string{"renew", "-in", tampered, "-out", renewed}, env, keys, later, &out); !errors.Is(err, update.ErrSignature) {
			t.Errorf("renew of %s: %v", name, err)
		}
	}
}
