package sshkeys

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"slices"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/moodiness/polyfin/internal/testsshkeys"
)

// askedFor connects a client of config to a server that reads the
// client's first key exchange message, and returns the key exchange and
// host key algorithms it asks for, without the names of the protocol's
// extensions.
func askedFor(t *testing.T, config ssh.ClientConfig) (keyExchanges, hostKeys []string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		conn, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		config.User = "polyfin"
		config.HostKeyCallback = func(string, net.Addr, ssh.PublicKey) error { return errors.New("no server") }
		_, _, _, _ = ssh.NewClientConn(conn, "server", &config)
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("SSH-2.0-test\r\n")); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(conn)
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	var length uint32
	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		t.Fatal(err)
	}
	packet := make([]byte, length)
	if _, err := io.ReadFull(r, packet); err != nil {
		t.Fatal(err)
	}
	var kexInit struct {
		Cookie             [16]byte `sshtype:"20"`
		KexAlgos           []string
		ServerHostKeyAlgos []string
		Rest               []byte `ssh:"rest"`
	}
	if err := ssh.Unmarshal(packet[1:len(packet)-int(packet[0])], &kexInit); err != nil {
		t.Fatal(err)
	}
	keyExchanges = slices.DeleteFunc(kexInit.KexAlgos, func(name string) bool {
		return name == "ext-info-c" || name == "kex-strict-c-v00@openssh.com"
	})
	return keyExchanges, kexInit.ServerHostKeyAlgos
}

// The host key and key exchange algorithms asked for are Polyfin's
// preferred ones, then every other one golang.org/x/crypto/ssh asks for
// by default, in its order: a server that only has those, such as one
// offering only ssh-rsa or host certificates, is still reached.
func TestThePreferredAlgorithmsComeFirstAndKeepTheDefaults(t *testing.T) {
	t.Parallel()
	defaultKeyExchanges, defaultHostKeys := askedFor(t, ssh.ClientConfig{})
	var config ssh.ClientConfig
	config.HostKeyAlgorithms, config.KeyExchanges = HostKeyAlgorithms(""), KeyExchanges
	keyExchanges, hostKeys := askedFor(t, config)
	for _, c := range []struct {
		name                string
		got, defaults, want []string
	}{
		{"host keys", hostKeys, defaultHostKeys, []string{ssh.KeyAlgoMLDSA44Ed25519, ssh.KeyAlgoMLDSA87, ssh.KeyAlgoMLDSA65,
			ssh.KeyAlgoMLDSA44, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoECDSA521, ssh.KeyAlgoECDSA384, ssh.KeyAlgoED25519,
			ssh.KeyAlgoECDSA256}},
		{"key exchanges", keyExchanges, defaultKeyExchanges, []string{ssh.KeyExchangeMLKEM768X25519, ssh.KeyExchangeECDHP521,
			ssh.KeyExchangeECDHP384, ssh.KeyExchangeDH16SHA512, ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP256}},
	} {
		for _, name := range c.defaults {
			if !slices.Contains(c.want, name) {
				c.want = append(c.want, name)
			}
		}
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, c.got, c.want)
		}
	}
	if !slices.Contains(hostKeys, ssh.KeyAlgoRSA) || hostKeys[len(hostKeys)-1] != ssh.KeyAlgoRSA {
		t.Errorf("ssh-rsa is not asked for last: %q", hostKeys)
	}
}

// A DSA private key is told from the others in each format it comes in;
// an OpenSSH key is told by its public key, readable without its
// passphrase.
func TestDSAPrivateKeysAreToldFromTheOthers(t *testing.T) {
	t.Parallel()
	_, ed25519Key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := ssh.MarshalPrivateKeyWithPassphrase(ed25519Key, "", []byte("pass phrase"))
	if err != nil {
		t.Fatal(err)
	}
	ecdsaKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(ecdsaKey)
	if err != nil {
		t.Fatal(err)
	}
	dsa := testsshkeys.NewDSA(t)
	for _, c := range []struct {
		name, key string
		dsa       bool
	}{
		{"a DSA key in OpenSSH's format", dsa.OpenSSH, true},
		{"a DSA key in OpenSSL's format", dsa.OpenSSL, true},
		{"a DSA key in PKCS #8", dsa.PKCS8, true},
		{"an encrypted OpenSSH Ed25519 key", string(pem.EncodeToMemory(encrypted)), false},
		{"an ECDSA key in PKCS #8", string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})), false},
		{"no key", "not a key", false},
	} {
		if got := IsDSAPrivateKey(c.key); got != c.dsa {
			t.Errorf("%s: %v, want %v", c.name, got, c.dsa)
		}
	}
}
