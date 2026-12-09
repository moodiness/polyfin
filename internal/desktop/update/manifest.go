package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The release's manifest lists the size and SHA-256 of each package of
// a release, with when it was issued and when it expires, signed twice by
// the release workflow (cmd/polyfin-release-sign): with ed25519 and with
// ML-DSA-87. The app installs no package whose manifest is not signed
// both ways by keys it carries, has expired, or gives another size or
// checksum than GitHub's.
//
// The file is JSON: "manifest", the manifest itself; "signature", base64,
// the ed25519 signature of the manifest's JSON without its insignificant
// whitespace, after manifestContext: the file may be indented; and
// "mldsa87_signature", base64, the ML-DSA-87 signature of the same bytes,
// with mldsaContext as ML-DSA's context. Versions of the app before the
// ML-DSA signature ignore it, and check the ed25519 one alone. A manifest
// signed both ways says so in what both sign ("mldsa87"), so that it
// never passes without its ML-DSA signature, even for the renewal.

// releaseKeys are the public keys a manifest's ed25519 signature is
// checked against: base64 ed25519 keys, separated by commas. Two are
// carried, so that the signing key can change: the one the release
// workflow signs with, and a spare kept offline (see docs/desktop.md).
// Without them, the release workflow refuses to sign, and the app
// installs nothing. A build pointing at a fake sets them with -ldflags "-X github.com/moodiness/polyfin/internal/desktop/update.releaseKeys=…",
// and releaseMLDSAKeys (in mldsakeys.go) likewise.
var releaseKeys = "yFN4bEd8ue5euFAR4rgd0dsNMQtQAHI/R/xx2fOo/Pg=,Zb/R8g4qSVQiE13HHa5dLAzTEu48ZYar6paVAdhFncc="

// manifestContext comes before the manifest's bytes in what is signed:
// a signature made for anything else never passes for a manifest's.
const manifestContext = "polyfin release manifest v1\n"

// mldsaContext is the context of the ML-DSA signature, which ML-DSA binds
// to it: an ML-DSA signature made by the same key for another purpose
// never passes for a manifest's.
const mldsaContext = "polyfin release manifest v1"

// MaxManifest bounds the bytes of a manifest file.
const MaxManifest = 1 << 20

var (
	// ErrSignature is a manifest that is not signed by keys the app
	// carries, or was changed after it was signed.
	ErrSignature = errors.New("the release's manifest is not signed by Polyfin's release key")
	// ErrExpired is a manifest past its expiry time.
	ErrExpired = errors.New("the release's manifest has expired")
	// ErrNoManifest is a release that carries no manifest.
	ErrNoManifest = errors.New("the release carries no signed manifest")
)

// Manifest lists a release's packages.
type Manifest struct {
	// Version is the release's, without the v.
	Version string    `json:"version"`
	Issued  time.Time `json:"issued"`
	Expires time.Time `json:"expires"`
	Files   []File    `json:"files"`
	// SignedMLDSA is set by Sign: the manifest is signed with ML-DSA-87
	// too, and is refused without that signature.
	SignedMLDSA bool `json:"mldsa87,omitempty"`
}

// File is a package of the release: its name, size in bytes and SHA-256,
// in lowercase hexadecimal.
type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// File returns the entry of the package name.
func (m Manifest) File(name string) (File, bool) {
	for _, f := range m.Files {
		if f.Name == name {
			return f, true
		}
	}
	return File{}, false
}

// ManifestName is the name of the manifest the release of version
// carries.
func ManifestName(version string) string {
	return "polyfin-" + version + ".manifest.json"
}

// Keys are the public keys a manifest's signatures are checked against:
// each signature must be valid under one key of its kind.
type Keys struct {
	Ed25519 []ed25519.PublicKey
	MLDSA   []*mldsa.PublicKey
}

// SigningKeys are the private keys a manifest is signed with.
type SigningKeys struct {
	Ed25519 ed25519.PrivateKey
	MLDSA   *mldsa.PrivateKey
}

// signedManifest is a manifest file.
type signedManifest struct {
	Manifest       json.RawMessage `json:"manifest"`
	Signature      []byte          `json:"signature"`
	MLDSASignature []byte          `json:"mldsa87_signature,omitempty"`
}

// Sign writes the manifest file of m, signed with both keys.
func Sign(m Manifest, keys SigningKeys) ([]byte, error) {
	if len(keys.Ed25519) != ed25519.PrivateKeySize || keys.MLDSA == nil {
		return nil, errors.New("a manifest is signed with both an ed25519 and an ML-DSA-87 key")
	}
	return sign(m, keys)
}

// sign writes the manifest file of m, signed with ed25519, and with
// ML-DSA-87 too unless keys.MLDSA is nil.
func sign(m Manifest, keys SigningKeys) ([]byte, error) {
	m.SignedMLDSA = keys.MLDSA != nil
	payload, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	signed := append([]byte(manifestContext), payload...)
	file := signedManifest{Manifest: payload, Signature: ed25519.Sign(keys.Ed25519, signed)}
	if keys.MLDSA != nil {
		if file.MLDSASignature, err = keys.MLDSA.Sign(nil, signed, &mldsa.Options{Context: mldsaContext}); err != nil {
			return nil, err
		}
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Open checks both signatures of the manifest file data against keys, and
// returns its manifest, whatever its expiry: ErrSignature when either is
// missing, or no key of its kind signed the manifest as it is.
func Open(data []byte, keys Keys) (Manifest, error) {
	m, err := open(data, keys)
	if err == nil && !m.SignedMLDSA {
		return Manifest{}, fmt.Errorf("%w: it carries no ML-DSA signature", ErrSignature)
	}
	return m, err
}

// Renew checks the signatures of the manifest file data against keys,
// whatever its expiry, and returns it issued again, valid from issued
// until expires, signed as it was. A manifest signed both ways is renewed
// both ways once both signatures check, as Open has them. One signed
// before manifests carried an ML-DSA signature is renewed with ed25519
// alone once that signature checks, in the format the apps of its time
// read: the renewal never adds an ML-DSA signature, which only the
// release workflow makes, over a manifest it builds.
func Renew(data []byte, keys Keys, signing SigningKeys, issued, expires time.Time) ([]byte, error) {
	m, err := open(data, keys)
	if err != nil {
		return nil, err
	}
	if !m.SignedMLDSA {
		signing.MLDSA = nil
	} else if signing.MLDSA == nil {
		return nil, errors.New("a manifest signed both ways is renewed with both an ed25519 and an ML-DSA-87 key")
	}
	if len(signing.Ed25519) != ed25519.PrivateKeySize {
		return nil, errors.New("a manifest is renewed with an ed25519 key")
	}
	m.Issued, m.Expires = issued, expires
	return sign(m, signing)
}

// open checks the manifest file data's ed25519 signature, and its ML-DSA
// one when the manifest says it is signed both ways or carries one.
func open(data []byte, keys Keys) (Manifest, error) {
	var file signedManifest
	if err := json.Unmarshal(data, &file); err != nil || len(file.Manifest) == 0 {
		return Manifest{}, fmt.Errorf("%w: it cannot be read", ErrSignature)
	}
	if len(file.Signature) != ed25519.SignatureSize {
		return Manifest{}, ErrSignature
	}
	signed := bytes.NewBufferString(manifestContext)
	if err := json.Compact(signed, file.Manifest); err != nil {
		return Manifest{}, ErrSignature
	}
	verified := false
	for _, key := range keys.Ed25519 {
		if len(key) == ed25519.PublicKeySize && ed25519.Verify(key, signed.Bytes(), file.Signature) {
			verified = true
			break
		}
	}
	if !verified {
		return Manifest{}, ErrSignature
	}
	var m Manifest
	if err := json.Unmarshal(file.Manifest, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: its manifest cannot be read", ErrSignature)
	}
	if len(file.MLDSASignature) == 0 {
		if m.SignedMLDSA {
			return Manifest{}, fmt.Errorf("%w: its ML-DSA signature is missing", ErrSignature)
		}
		return m, nil
	}
	if !m.SignedMLDSA || !slices.ContainsFunc(keys.MLDSA, func(key *mldsa.PublicKey) bool {
		return mldsa.Verify(key, signed.Bytes(), file.MLDSASignature, &mldsa.Options{Context: mldsaContext}) == nil
	}) {
		return Manifest{}, fmt.Errorf("%w: its ML-DSA signature does not check", ErrSignature)
	}
	return m, nil
}

// Verify checks the manifest file data as Open does, and refuses it with
// ErrExpired once now is past its expiry time.
func Verify(data []byte, keys Keys, now time.Time) (Manifest, error) {
	m, err := Open(data, keys)
	if err != nil {
		return Manifest{}, err
	}
	if !now.Before(m.Expires) {
		return Manifest{}, fmt.Errorf("%w on %s", ErrExpired, m.Expires.UTC().Format(time.RFC3339))
	}
	return m, nil
}

// ReleaseKeys are the public keys the app carries.
func ReleaseKeys() (Keys, error) {
	ed, err := ParseKeys(releaseKeys)
	if err != nil {
		return Keys{}, err
	}
	pq, err := ParseMLDSAKeys(releaseMLDSAKeys)
	if err != nil {
		return Keys{}, err
	}
	return Keys{Ed25519: ed, MLDSA: pq}, nil
}

// ParseKeys reads base64 ed25519 public keys separated by commas.
func ParseKeys(text string) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	for _, field := range strings.Split(text, ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(field)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%q is not an ed25519 public key in base64", field)
		}
		keys = append(keys, ed25519.PublicKey(raw))
	}
	return keys, nil
}

// ParseMLDSAKeys reads base64 ML-DSA-87 public keys separated by commas.
func ParseMLDSAKeys(text string) ([]*mldsa.PublicKey, error) {
	var keys []*mldsa.PublicKey
	for field := range strings.SplitSeq(text, ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(field)
		if err != nil {
			return nil, fmt.Errorf("%.20q… is not an ML-DSA-87 public key in base64", field)
		}
		key, err := mldsa.NewPublicKey(mldsa.MLDSA87(), raw)
		if err != nil {
			return nil, fmt.Errorf("%.20q… is not an ML-DSA-87 public key in base64", field)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// ParsePrivateKey reads an ed25519 private key: its 32-byte seed in
// base64, as polyfin-release-sign keygen writes it.
func ParsePrivateKey(text string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("the signing key is not an ed25519 seed in base64")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// ParseMLDSAPrivateKey reads an ML-DSA-87 private key: its 32-byte seed
// in base64, as polyfin-release-sign keygen -mldsa writes it.
func ParseMLDSAPrivateKey(text string) (*mldsa.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(seed) != mldsa.PrivateKeySize {
		return nil, errors.New("the ML-DSA signing key is not an ML-DSA-87 seed in base64")
	}
	return mldsa.NewPrivateKey(mldsa.MLDSA87(), seed)
}

// EncodeKey writes a public key in base64, as ParseKeys reads it.
func EncodeKey(key ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(key)
}

// EncodeMLDSAKey writes an ML-DSA public key in base64, as ParseMLDSAKeys
// reads it.
func EncodeMLDSAKey(key *mldsa.PublicKey) string {
	return base64.StdEncoding.EncodeToString(key.Bytes())
}
