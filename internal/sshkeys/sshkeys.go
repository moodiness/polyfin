// Package sshkeys holds what the SSH clients of Polyfin, those of SFTP
// backup destinations and SFTP network shares, ask a server for and how
// they read keys: the host key and key exchange algorithms they prefer,
// and DSA keys, which they no longer accept.
package sshkeys

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
)

// ErrDSAPrivateKey reports a DSA private key, which SSH servers and
// golang.org/x/crypto/ssh no longer accept.
var ErrDSAPrivateKey = errors.New("DSA private keys are no longer accepted: use an Ed25519, ECDSA or RSA key")

// The names of DSA host keys in the authorized_keys format.
const (
	keyDSA  = "ssh-dss"
	certDSA = "ssh-dss-cert-v01@openssh.com"
)

// preferredHostKeys are the host key algorithms asked for while no key is
// saved: post-quantum ones first, then the classical ones in the order of
// their strength, then the other defaults of golang.org/x/crypto/ssh in
// its own order, host certificates and, last, ssh-rsa, the only one of
// servers older than the rsa-sha2 algorithms.
var preferredHostKeys = withDefaults([]string{
	ssh.KeyAlgoMLDSA44Ed25519,
	ssh.KeyAlgoMLDSA87,
	ssh.KeyAlgoMLDSA65,
	ssh.KeyAlgoMLDSA44,
	ssh.KeyAlgoRSASHA512,
	ssh.KeyAlgoRSASHA256,
	ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoECDSA384,
	ssh.KeyAlgoED25519,
	ssh.KeyAlgoECDSA256,
}, defaultHostKeys)

// defaultHostKeys are the default host key algorithms of
// golang.org/x/crypto/ssh v0.60.0 (defaultHostKeyAlgos in ssh/common.go),
// which it does not export. Those a build does not support are ignored
// when asked for.
var defaultHostKeys = []string{
	ssh.CertAlgoRSASHA256v01,
	ssh.CertAlgoRSASHA512v01,
	ssh.CertAlgoRSAv01,
	ssh.CertAlgoECDSA256v01,
	ssh.CertAlgoECDSA384v01,
	ssh.CertAlgoECDSA521v01,
	ssh.CertAlgoED25519v01,
	ssh.CertAlgoMLDSA44v01Go,
	ssh.CertAlgoMLDSA65v01Go,
	ssh.CertAlgoMLDSA87v01Go,
	ssh.CertAlgoMLDSA44Ed25519,
	ssh.KeyAlgoECDSA256,
	ssh.KeyAlgoECDSA384,
	ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA256,
	ssh.KeyAlgoRSASHA512,
	ssh.KeyAlgoRSA,
	ssh.KeyAlgoED25519,
	ssh.KeyAlgoMLDSA44,
	ssh.KeyAlgoMLDSA65,
	ssh.KeyAlgoMLDSA87,
	ssh.KeyAlgoMLDSA44Ed25519,
}

// withDefaults is preferred, then the names of defaults it does not hold,
// in their order.
func withDefaults(preferred, defaults []string) []string {
	list := slices.Clone(preferred)
	for _, name := range defaults {
		if !slices.Contains(list, name) {
			list = append(list, name)
		}
	}
	return list
}

// HostKeyAlgorithms are the host key algorithms to ask a server for, as
// ssh.ClientConfig.HostKeyAlgorithms, given the key saved for it in the
// authorized_keys format: the preferred ones while none is saved, or when
// the saved one is a DSA key (see IsDSAHostKey), else only those of the
// saved key, so that a server that gains a key of another type still
// offers the saved one. The slice is shared: it must not be changed.
func HostKeyAlgorithms(saved string) []string {
	keyType, _, _ := strings.Cut(strings.TrimSpace(saved), " ")
	switch keyType {
	case "", keyDSA, certDSA:
		return preferredHostKeys
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	case ssh.CertAlgoRSAv01:
		return []string{ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSASHA256v01, ssh.CertAlgoRSAv01}
	}
	return []string{keyType}
}

// KeyExchanges are the key exchange algorithms to ask a server for, as
// ssh.Config.KeyExchanges: the post-quantum hybrid first, then the
// classical ones on larger curves or groups before those on 256-bit
// curves, then the other defaults of golang.org/x/crypto/ssh, among
// those it supports. The slice is shared: it must not be changed.
var KeyExchanges = keyExchanges()

func keyExchanges() []string {
	supported := ssh.SupportedAlgorithms().KeyExchanges
	var preferred []string
	for _, name := range []string{ssh.KeyExchangeMLKEM768X25519, ssh.KeyExchangeECDHP521, ssh.KeyExchangeECDHP384, ssh.KeyExchangeDH16SHA512,
		ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP256} {
		if slices.Contains(supported, name) {
			preferred = append(preferred, name)
		}
	}
	var defaults ssh.Config
	defaults.SetDefaults()
	return withDefaults(preferred, defaults.KeyExchanges)
}

// IsDSAHostKey reports whether a host key in the authorized_keys format
// is a DSA key or certificate.
func IsDSAHostKey(key string) bool {
	keyType, _, _ := strings.Cut(strings.TrimSpace(key), " ")
	return keyType == keyDSA || keyType == certDSA
}

// Fingerprint is the SHA-256 fingerprint of a host key in the
// authorized_keys format, as ssh shows it, DSA keys included; empty for
// none or a key that cannot be read.
func Fingerprint(key string) string {
	if key == "" {
		return ""
	}
	if parsed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key)); err == nil {
		return ssh.FingerprintSHA256(parsed)
	}
	if !IsDSAHostKey(key) {
		return ""
	}
	fields := strings.Fields(key)
	if len(fields) < 2 {
		return ""
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// NoCommonHostKey reports whether err is a server offering none of the
// host key algorithms asked for, and whether those it offered were all
// DSA ones.
func NoCommonHostKey(err error) (failed, onlyDSA bool) {
	var negotiation *ssh.AlgorithmNegotiationError
	if !errors.As(err, &negotiation) || negotiation.What != "host key" {
		return false, false
	}
	onlyDSA = len(negotiation.RequestedAlgorithms) > 0
	for _, algorithm := range negotiation.RequestedAlgorithms {
		if algorithm != keyDSA && algorithm != certDSA {
			onlyDSA = false
		}
	}
	return true, onlyDSA
}

// oidDSA is the algorithm of a DSA key in PKCS #8.
var oidDSA = asn1.ObjectIdentifier{1, 2, 840, 10040, 4, 1}

// IsDSAPrivateKey reports whether key is a DSA private key in PEM: in the
// OpenSSH format, whose public key is readable without the passphrase, in
// OpenSSL's own, or in PKCS #8.
func IsDSAPrivateKey(key string) bool {
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		return false
	}
	switch block.Type {
	case "DSA PRIVATE KEY":
		return true
	case "OPENSSH PRIVATE KEY":
		const magic = "openssh-key-v1\x00"
		if !bytes.HasPrefix(block.Bytes, []byte(magic)) {
			return false
		}
		var header struct {
			CipherName, KdfName, KdfOpts string
			NumKeys                      uint32
			PubKey                       []byte
			Rest                         []byte `ssh:"rest"`
		}
		if ssh.Unmarshal(block.Bytes[len(magic):], &header) != nil {
			return false
		}
		var public struct {
			Type string
			Rest []byte `ssh:"rest"`
		}
		return ssh.Unmarshal(header.PubKey, &public) == nil && public.Type == keyDSA
	case "PRIVATE KEY":
		var pkcs8 struct {
			Version    int
			Algorithm  pkix.AlgorithmIdentifier
			PrivateKey []byte
		}
		if _, err := asn1.Unmarshal(block.Bytes, &pkcs8); err != nil {
			return false
		}
		return pkcs8.Algorithm.Algorithm.Equal(oidDSA)
	}
	return false
}
