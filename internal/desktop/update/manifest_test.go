package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// newSigningKeys makes a throwaway key pair of each kind.
func newSigningKeys(t *testing.T) SigningKeys {
	t.Helper()
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pq, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	return SigningKeys{Ed25519: ed, MLDSA: pq}
}

// publicKeys are the public keys of each of keys.
func publicKeys(keys ...SigningKeys) *Keys {
	var public Keys
	for _, key := range keys {
		public.Ed25519 = append(public.Ed25519, key.Ed25519.Public().(ed25519.PublicKey))
		public.MLDSA = append(public.MLDSA, key.MLDSA.PublicKey())
	}
	return &public
}

// rewrite is the manifest file data, changed by change.
func rewrite(t *testing.T, data []byte, change func(*signedManifest)) []byte {
	t.Helper()
	var file signedManifest
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	change(&file)
	changed, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

// signedBytes are the bytes both signatures of file are made over.
func signedBytes(t *testing.T, file *signedManifest) []byte {
	t.Helper()
	signed := bytes.NewBufferString(manifestContext)
	if err := json.Compact(signed, file.Manifest); err != nil {
		t.Fatal(err)
	}
	return signed.Bytes()
}

// v1SignedManifest and openV1 are signedManifest and Open as the versions
// of the app before the ML-DSA signature have them.
type v1SignedManifest struct {
	Manifest  json.RawMessage `json:"manifest"`
	Signature []byte          `json:"signature"`
}

func openV1(data []byte, keys []ed25519.PublicKey) (Manifest, error) {
	var file v1SignedManifest
	if err := json.Unmarshal(data, &file); err != nil || len(file.Manifest) == 0 {
		return Manifest{}, ErrSignature
	}
	if len(file.Signature) != ed25519.SignatureSize {
		return Manifest{}, ErrSignature
	}
	signed := bytes.NewBufferString(manifestContext)
	if err := json.Compact(signed, file.Manifest); err != nil {
		return Manifest{}, ErrSignature
	}
	verified := false
	for _, key := range keys {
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
		return Manifest{}, ErrSignature
	}
	return m, nil
}

// Installed apps that check the ed25519 signature alone keep opening the
// manifests signed both ways, and refuse them once changed.
func TestOldAppsOpenManifestsSignedBothWays(t *testing.T) {
	t.Parallel()
	key := newSigningKeys(t)
	m := Manifest{Version: "1.0.0", Issued: now, Expires: now.Add(time.Hour), Files: []File{{Name: "a", Size: 1, SHA256: "ab"}}}
	data, err := Sign(m, key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`"mldsa87_signature"`)) {
		t.Fatalf("the manifest carries no ML-DSA signature:\n%s", data)
	}
	old := publicKeys(key).Ed25519
	if got, err := openV1(data, old); err != nil || got.Version != "1.0.0" || len(got.Files) != 1 {
		t.Errorf("the previous reader: %+v, %v", got, err)
	}
	tampered := bytes.Replace(data, []byte(`"1.0.0"`), []byte(`"1.0.1"`), 1)
	if _, err := openV1(tampered, old); !errors.Is(err, ErrSignature) {
		t.Errorf("the previous reader opened a changed manifest: %v", err)
	}
}

// The renewal signs a manifest as it was signed: both ways once both
// signatures check, or, made before the ML-DSA signature, with ed25519
// alone in the format older apps read. It never adds an ML-DSA signature,
// and refuses a manifest signed both ways stripped of its ML-DSA one.
func TestRenewKeepsTheSignatures(t *testing.T) {
	t.Parallel()
	key, other := newSigningKeys(t), newSigningKeys(t)
	keys := *publicKeys(key)
	m := Manifest{Version: "1.0.0", Issued: now, Expires: now.Add(time.Hour), Files: []File{{Name: "a", Size: 1, SHA256: "ab"}}}
	later := now.Add(40 * 24 * time.Hour)
	dual, err := Sign(m, key)
	if err != nil {
		t.Fatal(err)
	}
	// A signature made again with the manifests' context checks.
	resigned := rewrite(t, dual, func(file *signedManifest) {
		if file.MLDSASignature, err = key.MLDSA.Sign(nil, signedBytes(t, file), &mldsa.Options{Context: mldsaContext}); err != nil {
			t.Fatal(err)
		}
	})
	for _, form := range [][]byte{dual, resigned} {
		renewed, err := Renew(form, keys, key, later, later.Add(time.Hour))
		if err != nil {
			t.Fatalf("Renew of a manifest signed both ways: %v", err)
		}
		if got, err := Open(renewed, keys); err != nil || !got.Issued.Equal(later) || got.Version != "1.0.0" {
			t.Errorf("Open of the renewed manifest = %+v, %v", got, err)
		}
	}
	if _, err := Renew(dual, keys, SigningKeys{Ed25519: key.Ed25519}, later, later.Add(time.Hour)); err == nil {
		t.Error("a manifest signed both ways was renewed without the ML-DSA key")
	}

	// A manifest of a release before the ML-DSA signature, as it signed
	// them.
	previous := v1Manifest(t, m, key.Ed25519)
	if _, err := Open(previous, keys); !errors.Is(err, ErrSignature) {
		t.Errorf("Open of a manifest without an ML-DSA signature: %v", err)
	}
	renewed, err := Renew(previous, keys, key, later, later.Add(time.Hour))
	if err != nil {
		t.Fatalf("Renew of a manifest without an ML-DSA signature: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(renewed, &fields); err != nil || len(fields) != 2 || fields["manifest"] == nil || fields["signature"] == nil ||
		bytes.Contains(renewed, []byte("mldsa")) {
		t.Errorf("the renewal changed the manifest's format: %v\n%s", err, renewed)
	}
	if got, err := openV1(renewed, keys.Ed25519); err != nil || !got.Issued.Equal(later) || got.Version != "1.0.0" {
		t.Errorf("the previous reader of the renewed manifest: %+v, %v", got, err)
	}
	if _, err := Open(renewed, keys); !errors.Is(err, ErrSignature) {
		t.Errorf("Open of the renewed manifest without an ML-DSA signature: %v", err)
	}

	for name, form := range map[string][]byte{
		"a manifest signed both ways, stripped of its ML-DSA signature": rewrite(t, dual, func(file *signedManifest) { file.MLDSASignature = nil }),
		"an ed25519-only manifest, by another key":                      v1Manifest(t, m, other.Ed25519),
		"an ed25519-only manifest given an ML-DSA signature": rewrite(t, previous, func(file *signedManifest) {
			if file.MLDSASignature, err = key.MLDSA.Sign(nil, signedBytes(t, file), &mldsa.Options{Context: mldsaContext}); err != nil {
				t.Fatal(err)
			}
		}),
		"an ML-DSA signature by another key": rewrite(t, dual, func(file *signedManifest) {
			if file.MLDSASignature, err = other.MLDSA.Sign(nil, signedBytes(t, file), &mldsa.Options{Context: mldsaContext}); err != nil {
				t.Fatal(err)
			}
		}),
		"a broken ML-DSA signature": rewrite(t, dual, func(file *signedManifest) { file.MLDSASignature[0] ^= 1 }),
	} {
		if _, err := Renew(form, keys, key, later, later.Add(time.Hour)); !errors.Is(err, ErrSignature) {
			t.Errorf("Renew of %s: %v", name, err)
		}
		if _, err := Open(form, keys); !errors.Is(err, ErrSignature) {
			t.Errorf("Open of %s: %v", name, err)
		}
	}
}

// v1Manifest is the manifest file of m as the release workflow signed it
// before the ML-DSA signature, with key.
func v1Manifest(t *testing.T, m Manifest, key ed25519.PrivateKey) []byte {
	t.Helper()
	payload, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(key, append([]byte(manifestContext), payload...))
	data, err := json.MarshalIndent(v1SignedManifest{Manifest: payload, Signature: signature}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}
