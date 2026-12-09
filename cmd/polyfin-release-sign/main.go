// Command polyfin-release-sign writes and renews the signed manifest of a
// release, which Polyfin Desktop checks before it installs an update (see
// internal/desktop/update and docs/desktop.md). The release workflow runs
// it with the ed25519 private key in POLYFIN_RELEASE_SIGNING_KEY and the
// ML-DSA-87 one in POLYFIN_RELEASE_MLDSA_KEY: each manifest is signed
// with both.
//
//	polyfin-release-sign keygen [-mldsa] -out FILE
//	    makes a key pair, ed25519, or ML-DSA-87 with -mldsa: the private
//	    key goes to FILE, readable by its owner only, and the public key
//	    is printed, for the keys the app carries. Nothing else ever prints
//	    the private key.
//	polyfin-release-sign manifest -version VERSION -out FILE PACKAGE...
//	    lists the size and SHA-256 of each package, issued now and valid
//	    for -valid, signed.
//	polyfin-release-sign renew -in FILE -out FILE
//	    checks the manifest's signatures against the keys the app
//	    carries, whatever its expiry, then issues it again, valid for
//	    -valid, signed as it was: both ways once both signatures check,
//	    or, for a manifest made before the ML-DSA signature, with ed25519
//	    alone once that signature checks. It never adds an ML-DSA
//	    signature.
//	polyfin-release-sign verify -in FILE [PACKAGE...]
//	    checks the manifest as the app does, and that each package given
//	    is listed with its size and SHA-256.
//	polyfin-release-sign key
//	    checks that each private key is one whose public key the app
//	    carries, and prints the public keys.
//
// manifest and renew refuse a private key whose public key the app does
// not carry: the packages they vouch for would never install.
package main

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/desktop/update"
)

// KeyVariable holds the ed25519 private key: the 32-byte seed in base64,
// as keygen writes it.
const KeyVariable = "POLYFIN_RELEASE_SIGNING_KEY"

// MLDSAKeyVariable holds the ML-DSA-87 private key: the 32-byte seed in
// base64, as keygen -mldsa writes it.
const MLDSAKeyVariable = "POLYFIN_RELEASE_MLDSA_KEY"

// defaultValidity is how long a manifest is valid: the scheduled renewal
// runs every week, so that three failed runs in a row still leave time.
const defaultValidity = 30 * 24 * time.Hour

func main() {
	keys, err := update.ReleaseKeys()
	if err == nil {
		err = run(os.Args[1:], os.Getenv, keys, time.Now().UTC().Truncate(time.Second), os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "polyfin-release-sign:", err)
		os.Exit(1)
	}
}

// usage is told for a missing or unknown command.
var usage = errors.New("usage: polyfin-release-sign keygen|manifest|renew|verify|key [flags], see -h of each")

// run runs the command of args, keys being those the app carries.
func run(args []string, env func(string) string, keys update.Keys, now time.Time, stdout io.Writer) error {
	if len(args) == 0 {
		return usage
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	out := flags.String("out", "", "the file to write")
	in := flags.String("in", "", "the manifest to read")
	version := flags.String("version", "", "the release's version, without the v")
	valid := flags.Duration("valid", defaultValidity, "how long the manifest is valid")
	pq := flags.Bool("mldsa", false, "keygen: make an ML-DSA-87 key pair rather than an ed25519 one")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "keygen":
		return keygen(*out, *pq, stdout)
	case "key":
		key, err := signingKeys(env, keys)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "Polyfin Desktop carries the public key of %s: %s\nPolyfin Desktop carries the public key of %s: %s\n",
			KeyVariable, update.EncodeKey(key.Ed25519.Public().(ed25519.PublicKey)), MLDSAKeyVariable, update.EncodeMLDSAKey(key.MLDSA.PublicKey()))
		return err
	case "manifest":
		key, err := signingKeys(env, keys)
		if err != nil {
			return err
		}
		if *version == "" || *out == "" || flags.NArg() == 0 {
			return errors.New("manifest needs -version, -out and the packages")
		}
		manifest := update.Manifest{Version: *version, Issued: now, Expires: now.Add(*valid)}
		for _, path := range flags.Args() {
			file, err := describe(path)
			if err != nil {
				return err
			}
			manifest.Files = append(manifest.Files, file)
		}
		return write(*out, manifest, key)
	case "renew":
		key, err := signingKeys(env, keys)
		if err != nil {
			return err
		}
		if *in == "" || *out == "" {
			return errors.New("renew needs -in and -out")
		}
		data, err := os.ReadFile(*in)
		if err != nil {
			return err
		}
		renewed, err := update.Renew(data, keys, key, now, now.Add(*valid))
		if err != nil {
			return fmt.Errorf("%s: %w", *in, err)
		}
		return os.WriteFile(*out, renewed, 0o644)
	case "verify":
		if *in == "" {
			return errors.New("verify needs -in")
		}
		data, err := os.ReadFile(*in)
		if err != nil {
			return err
		}
		manifest, err := update.Verify(data, keys, now)
		if err != nil {
			return fmt.Errorf("%s: %w", *in, err)
		}
		for _, path := range flags.Args() {
			file, err := describe(path)
			if err != nil {
				return err
			}
			if listed, ok := manifest.File(file.Name); !ok || listed != file {
				return fmt.Errorf("%s is not listed as it is", file.Name)
			}
		}
		fmt.Fprintf(stdout, "The manifest of %s lists %d files, and expires on %s.\n", manifest.Version, len(manifest.Files),
			manifest.Expires.Format(time.RFC3339))
		return nil
	}
	return usage
}

// keygen writes a new private key to path, which must not exist, in a
// folder it makes readable by its owner only when missing, and prints its
// public key: an ML-DSA-87 key when pq, else an ed25519 one.
func keygen(path string, pq bool, stdout io.Writer) error {
	if path == "" {
		return errors.New("keygen needs -out")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var seed []byte
	var public string
	if pq {
		key, err := mldsa.GenerateKey(mldsa.MLDSA87())
		if err != nil {
			return err
		}
		seed, public = key.Bytes(), update.EncodeMLDSAKey(key.PublicKey())
	} else {
		key, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		seed, public = private.Seed(), update.EncodeKey(key)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(file, base64.StdEncoding.EncodeToString(seed))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "The private key is in %s. Its public key:\n%s\n", path, public)
	return err
}

// signingKeys reads the private keys of KeyVariable and MLDSAKeyVariable,
// each of which must be one of keys'.
func signingKeys(env func(string) string, keys update.Keys) (update.SigningKeys, error) {
	for _, name := range []string{KeyVariable, MLDSAKeyVariable} {
		if env(name) == "" {
			return update.SigningKeys{}, fmt.Errorf("%s is not set", name)
		}
	}
	key, err := update.ParsePrivateKey(env(KeyVariable))
	if err != nil {
		return update.SigningKeys{}, err
	}
	public := key.Public().(ed25519.PublicKey)
	if !slices.ContainsFunc(keys.Ed25519, func(k ed25519.PublicKey) bool { return k.Equal(public) }) {
		return update.SigningKeys{}, fmt.Errorf("the public key of %s, %s, is not one of those Polyfin Desktop carries (internal/desktop/update/manifest.go)",
			KeyVariable, update.EncodeKey(public))
	}
	pqKey, err := update.ParseMLDSAPrivateKey(env(MLDSAKeyVariable))
	if err != nil {
		return update.SigningKeys{}, err
	}
	pqPublic := pqKey.PublicKey()
	if !slices.ContainsFunc(keys.MLDSA, func(k *mldsa.PublicKey) bool { return k.Equal(pqPublic) }) {
		return update.SigningKeys{}, fmt.Errorf("the public key of %s, %s, is not one of those Polyfin Desktop carries (internal/desktop/update/mldsakeys.go)",
			MLDSAKeyVariable, update.EncodeMLDSAKey(pqPublic))
	}
	return update.SigningKeys{Ed25519: key, MLDSA: pqKey}, nil
}

// describe is the manifest's entry of the file at path.
func describe(path string) (update.File, error) {
	file, err := os.Open(path)
	if err != nil {
		return update.File{}, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return update.File{}, err
	}
	return update.File{Name: filepath.Base(path), Size: size, SHA256: hex.EncodeToString(hash.Sum(nil))}, nil
}

// write signs manifest with keys into path.
func write(path string, manifest update.Manifest, keys update.SigningKeys) error {
	data, err := update.Sign(manifest, keys)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
