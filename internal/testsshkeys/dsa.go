// Package testsshkeys makes DSA keys for tests while they run, in each
// format such a key comes in, so that the repository holds no private key.
package testsshkeys

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"testing"

	"golang.org/x/crypto/ssh"
)

// DSA is a DSA key in the formats tests give it in.
type DSA struct {
	// OpenSSH, OpenSSL and PKCS8 are the private key in PEM: in OpenSSH's
	// format, in OpenSSL's own ("DSA PRIVATE KEY") and in PKCS #8.
	OpenSSH, OpenSSL, PKCS8 string
	// AuthorizedKey is its public key in the authorized_keys format, and
	// Fingerprint its SHA-256 fingerprint, as ssh shows it.
	AuthorizedKey, Fingerprint string
}

// The public 1024-bit parameters of the keys, the only size SSH knew.
var p, q, g = number("a415727da593b5733bbeac6807c02d87b241c02e0e7f32c49325acb3ed28d1e543529ac714df09d4e9a8b3ca7604ab22fb9e574b0a1a5a0ae547" +
	"eaa3796ed7c0731788e33f13a88f22161d0e06807da326533ff399935d404ea2ffdbf71d24db1dc11799a5b36773005ec206cad40a49a7046b6d398fc02f1b7960" +
	"d672e39499"),
	number("a9e52d38f656959ee9afe4e8c760d51f3b14a0cd"),
	number("1e4cf659ef65acbd792a4bb8aefd951402cf18f35439b33e35b401e7f43432f662ecfef51aeb15d20a29924c205f20ebb0468d01e96d17a9897af35b0f9" +
		"15c1df20c08d3aef11442f86f22a0d7572c6f48ca0b8220d2f42277a5828d1333c96dfb4e64c5f32b21933e53e34e882d496c98b11b91ec8081faa06df32cfd37c" +
		"756")

func number(hex string) *big.Int {
	n, ok := new(big.Int).SetString(hex, 16)
	if !ok {
		panic("not a hexadecimal number: " + hex)
	}
	return n
}

// NewDSA makes a new DSA key.
func NewDSA(t testing.TB) DSA {
	t.Helper()
	x, err := rand.Int(rand.Reader, new(big.Int).Sub(q, big.NewInt(1)))
	if err != nil {
		t.Fatal(err)
	}
	x.Add(x, big.NewInt(1))
	y := new(big.Int).Exp(g, x, p)

	openSSL, err := asn1.Marshal(struct {
		Version       int
		P, Q, G, Y, X *big.Int
	}{0, p, q, g, y, x})
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := asn1.Marshal(struct{ P, Q, G *big.Int }{p, q, g})
	if err != nil {
		t.Fatal(err)
	}
	private, err := asn1.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := asn1.Marshal(struct {
		Version    int
		Algorithm  pkix.AlgorithmIdentifier
		PrivateKey []byte
	}{0, pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{1, 2, 840, 10040, 4, 1}, Parameters: asn1.RawValue{FullBytes: parameters}},
		private})
	if err != nil {
		t.Fatal(err)
	}

	public := ssh.Marshal(struct {
		Name       string
		P, Q, G, Y *big.Int
	}{"ssh-dss", p, q, g, y})
	block := ssh.Marshal(struct {
		Check1, Check2 uint32
		Keytype        string
		P, Q, G, Y, X  *big.Int
		Comment        string
	}{7, 7, "ssh-dss", p, q, g, y, x, ""})
	for pad := byte(1); len(block)%8 != 0; pad++ {
		block = append(block, pad)
	}
	openSSH := append([]byte("openssh-key-v1\x00"), ssh.Marshal(struct {
		CipherName, KdfName, KdfOpts string
		NumKeys                      uint32
		PubKey, PrivKeyBlock         []byte
	}{"none", "none", "", 1, public, block})...)

	sum := sha256.Sum256(public)
	return DSA{
		OpenSSH:       string(pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: openSSH})),
		OpenSSL:       string(pem.EncodeToMemory(&pem.Block{Type: "DSA PRIVATE KEY", Bytes: openSSL})),
		PKCS8:         string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})),
		AuthorizedKey: "ssh-dss " + base64.StdEncoding.EncodeToString(public),
		Fingerprint:   "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]),
	}
}
