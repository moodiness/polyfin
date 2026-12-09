package backup

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/moodiness/polyfin/internal/sshkeys"
	"github.com/moodiness/polyfin/internal/testsshkeys"
)

func newSigner(t *testing.T, key any) ssh.Signer {
	t.Helper()
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// newMLDSAHostKey is an ML-DSA-65 host key.
func newMLDSAHostKey(t *testing.T) ssh.Signer {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	return newSigner(t, key)
}

// newECDSAHostKey is an ECDSA host key on P-256.
func newECDSAHostKey(t *testing.T) ssh.Signer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return newSigner(t, key)
}

// newSHA1RSAHostKey is an RSA host key that signs with ssh-rsa only, as
// servers older than the rsa-sha2 algorithms do.
func newSHA1RSAHostKey(t *testing.T) ssh.Signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerWithAlgorithms(newSigner(t, key).(ssh.AlgorithmSigner), []string{ssh.KeyAlgoRSA})
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// serveOnlyDSAHostKey serves SSH's first messages from a server whose only
// host key is a DSA key, until the test ends, and returns its port.
func serveOnlyDSAHostKey(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	payload := ssh.Marshal(struct {
		Cookie                  [16]byte `sshtype:"20"`
		KexAlgos                []string
		ServerHostKeyAlgos      []string
		CiphersClientServer     []string
		CiphersServerClient     []string
		MACsClientServer        []string
		MACsServerClient        []string
		CompressionClientServer []string
		CompressionServerClient []string
		LanguagesClientServer   []string
		LanguagesServerClient   []string
		FirstKexFollows         bool
		Reserved                uint32
	}{KexAlgos: []string{ssh.KeyExchangeCurve25519}, ServerHostKeyAlgos: []string{"ssh-dss"},
		CiphersClientServer: []string{ssh.CipherAES128CTR}, CiphersServerClient: []string{ssh.CipherAES128CTR},
		MACsClientServer: []string{ssh.HMACSHA256}, MACsServerClient: []string{ssh.HMACSHA256},
		CompressionClientServer: []string{"none"}, CompressionServerClient: []string{"none"}})
	padding := 8 - (5+len(payload))%8
	if padding < 4 {
		padding += 8
	}
	var packet bytes.Buffer
	packet.WriteString("SSH-2.0-OpenSSH_7.4\r\n")
	_ = binary.Write(&packet, binary.BigEndian, uint32(1+len(payload)+padding))
	packet.WriteByte(byte(padding))
	packet.Write(payload)
	packet.Write(make([]byte, padding))
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_, _ = conn.Write(packet.Bytes())
				_, _ = io.Copy(io.Discard, conn)
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

// A DSA private key is refused with an error of its own, in each format
// it comes in: DSA keys are no longer accepted. One saved before fails
// the destination's connections with that error.
func TestADSAPrivateKeyIsRefusedWithItsOwnError(t *testing.T) {
	t.Parallel()
	h := withDestinations(t)
	dsa := testsshkeys.NewDSA(t)
	for name, key := range map[string]string{"OpenSSH": dsa.OpenSSH, "OpenSSL": dsa.OpenSSL, "PKCS #8": dsa.PKCS8} {
		_, err := h.service.CreateDestination(t.Context(), Draft{Kind: KindSFTP, Address: new("nas.lan"), Username: new("a"),
			PrivateKey: new(key)})
		if !errors.Is(err, sshkeys.ErrDSAPrivateKey) {
			t.Errorf("%s: %v", name, err)
		}
	}

	server := newTestSFTP(t, "polyfin", "sftp password", newHostKey(t), t.TempDir())
	d := h.create(t, Draft{Kind: KindSFTP, Address: new(server.host), Port: new(server.port), Folder: new(server.dir),
		Username: new("polyfin"), PrivateKey: new(newPrivateKey(t))})
	if _, err := h.service.cfg.DB.Exec(t.Context(), "UPDATE backup_destinations SET private_key = $2 WHERE id = $1", d.ID,
		h.service.cfg.Secrets.Seal(dsa.OpenSSL)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.TestDestination(t.Context(), d.ID); !errors.Is(err, sshkeys.ErrDSAPrivateKey) {
		t.Errorf("a DSA key saved before: %v", err)
	}
}

// A DSA host key saved before is no longer accepted: the destination
// fails with an error of its own, not as a changed key, before any
// password is sent. The saved key's fingerprint shows, to forget it, and
// so does the key the server offers in its place, to accept it.
func TestASavedDSAHostKeyIsRefusedWithItsOwnError(t *testing.T) {
	t.Parallel()
	h := withDestinations(t)
	key := newHostKey(t)
	server := newTestSFTP(t, "polyfin", "sftp password", key, t.TempDir())
	d := h.create(t, Draft{Kind: KindSFTP, Address: new(server.host), Port: new(server.port), Folder: new(server.dir),
		Username: new("polyfin"), Secret: new("sftp password")})
	dsa := testsshkeys.NewDSA(t)
	if _, err := h.service.cfg.DB.Exec(t.Context(), "UPDATE backup_destinations SET host_key = $2 WHERE id = $1", d.ID,
		dsa.AuthorizedKey); err != nil {
		t.Fatal(err)
	}
	if saved, _ := h.service.Destination(t.Context(), d.ID); saved.HostKeyFingerprint() != dsa.Fingerprint {
		t.Errorf("the saved DSA key shows as %q", saved.HostKeyFingerprint())
	}

	_, err := h.service.TestDestination(t.Context(), d.ID)
	if !errors.Is(err, ErrHostKeyDSA) || errors.Is(err, ErrHostKeyChanged) {
		t.Errorf("a saved DSA key: %v", err)
	}
	offered := ssh.FingerprintSHA256(key.PublicKey())
	if err == nil || !strings.Contains(err.Error(), offered) {
		t.Errorf("the error does not show the key offered: %v", err)
	}
	after, _ := h.service.Destination(t.Context(), d.ID)
	if after.HostKey != dsa.AuthorizedKey || after.OfferedHostKeyFingerprint() != offered {
		t.Errorf("after the test: saved %q, shown %q", after.HostKeyFingerprint(), after.OfferedHostKeyFingerprint())
	}
	if n := server.passwords.Load(); n != 0 {
		t.Errorf("%d passwords sent to a key not accepted", n)
	}
	if _, err := h.service.UpdateDestination(t.Context(), d.ID, Draft{AcceptHostKey: offered}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.TestDestination(t.Context(), d.ID); err != nil {
		t.Errorf("after accepting the key shown: %v", err)
	}
}

// A server whose only host key is a DSA key is refused with the error of
// DSA host keys, saying what to do, rather than a bare handshake failure.
func TestAServerOfferingOnlyADSAHostKeyIsRefusedWithItsOwnError(t *testing.T) {
	t.Parallel()
	port := serveOnlyDSAHostKey(t)
	for _, saved := range []string{"", strings.TrimSpace(string(ssh.MarshalAuthorizedKey(newHostKey(t).PublicKey())))} {
		_, err := dialSFTP(t.Context(), Destination{Kind: KindSFTP, Address: "127.0.0.1", Port: port, Username: "polyfin", HostKey: saved},
			"sftp password", "", 10*time.Second, nil)
		if !errors.Is(err, ErrHostKeyDSA) || !strings.Contains(err.Error(), "host key") {
			t.Errorf("saved %q: %v", saved, err)
		}
	}
}

// Without a saved host key, a post-quantum one is asked for first: the
// first connection to a server that has one saves it. A key saved before,
// of a type the server still has, keeps being asked for: the server, which
// gained an ML-DSA key, still matches it, rather than looking changed.
func TestAPostQuantumHostKeyIsSavedFirstAndASavedKeyStillMatches(t *testing.T) {
	t.Parallel()
	h := withDestinations(t)
	ed25519Key, mldsaKey := newHostKey(t), newMLDSAHostKey(t)
	server := newTestSFTP(t, "polyfin", "sftp password", ed25519Key, t.TempDir(), func(config *ssh.ServerConfig) {
		config.AddHostKey(newECDSAHostKey(t))
		config.AddHostKey(mldsaKey)
	})
	draft := Draft{Kind: KindSFTP, Address: new(server.host), Port: new(server.port), Folder: new(server.dir),
		Username: new("polyfin"), Secret: new("sftp password")}

	first := h.create(t, draft)
	if _, err := h.service.TestDestination(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	if saved, _ := h.service.Destination(t.Context(), first.ID); saved.HostKeyFingerprint() != ssh.FingerprintSHA256(mldsaKey.PublicKey()) {
		t.Errorf("the key saved at the first connection: %.40s", saved.HostKey)
	}

	before := h.create(t, draft)
	ed25519Line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(ed25519Key.PublicKey())))
	if _, err := h.service.cfg.DB.Exec(t.Context(), "UPDATE backup_destinations SET host_key = $2 WHERE id = $1", before.ID,
		ed25519Line); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.TestDestination(t.Context(), before.ID); err != nil {
		t.Errorf("a saved Ed25519 key: %v", err)
	}
	if after, _ := h.service.Destination(t.Context(), before.ID); after.HostKey != ed25519Line || after.OfferedHostKey != "" {
		t.Errorf("after the test: saved %.40s, offered %.40s", after.HostKey, after.OfferedHostKey)
	}
}

// A server whose only host key algorithm is ssh-rsa, beyond the preferred
// ones, is still reached: its key is saved at the first connection, and
// matches at the next.
func TestAServerOfferingOnlySSHRSAIsReached(t *testing.T) {
	t.Parallel()
	h := withDestinations(t)
	key := newSHA1RSAHostKey(t)
	server := newTestSFTP(t, "polyfin", "sftp password", key, t.TempDir())
	d := h.create(t, Draft{Kind: KindSFTP, Address: new(server.host), Port: new(server.port), Folder: new(server.dir),
		Username: new("polyfin"), Secret: new("sftp password")})
	for _, connection := range []string{"first", "next"} {
		if _, err := h.service.TestDestination(t.Context(), d.ID); err != nil {
			t.Fatalf("%s connection: %v", connection, err)
		}
	}
	if saved, _ := h.service.Destination(t.Context(), d.ID); saved.HostKeyFingerprint() != ssh.FingerprintSHA256(key.PublicKey()) {
		t.Errorf("the key saved: %.40s", saved.HostKey)
	}
}

// A server that no longer has a key of the saved key's type is asked
// again for any: the key it offers is refused as another key, before any
// password is sent, and shown, to be accepted.
func TestAServerWithoutTheSavedKeysTypeOffersAnotherKey(t *testing.T) {
	t.Parallel()
	h := withDestinations(t)
	key := newHostKey(t)
	server := newTestSFTP(t, "polyfin", "sftp password", key, t.TempDir())
	d := h.create(t, Draft{Kind: KindSFTP, Address: new(server.host), Port: new(server.port), Folder: new(server.dir),
		Username: new("polyfin"), Secret: new("sftp password")})
	ecdsaLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(newECDSAHostKey(t).PublicKey())))
	if _, err := h.service.cfg.DB.Exec(t.Context(), "UPDATE backup_destinations SET host_key = $2 WHERE id = $1", d.ID, ecdsaLine); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.TestDestination(t.Context(), d.ID); !errors.Is(err, ErrHostKeyChanged) {
		t.Errorf("a saved ECDSA key: %v", err)
	}
	offered := ssh.FingerprintSHA256(key.PublicKey())
	if after, _ := h.service.Destination(t.Context(), d.ID); after.HostKey != ecdsaLine || after.OfferedHostKeyFingerprint() != offered {
		t.Errorf("after the test: saved %.40s, shown %q", after.HostKey, after.OfferedHostKeyFingerprint())
	}
	if n := server.passwords.Load(); n != 0 {
		t.Errorf("%d passwords sent to a key not accepted", n)
	}
	if _, err := h.service.UpdateDestination(t.Context(), d.ID, Draft{AcceptHostKey: offered}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.TestDestination(t.Context(), d.ID); err != nil {
		t.Errorf("after accepting the key shown: %v", err)
	}
}

// The post-quantum key exchange is preferred, then those on larger curves
// or groups over those on 256-bit curves.
func TestTheKeyExchangeIsPostQuantumOrOnALargerCurveFirst(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		server []string
		want   string
	}{
		{[]string{ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP384}, ssh.KeyExchangeECDHP384},
		{[]string{ssh.KeyExchangeECDHP256, ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP521}, ssh.KeyExchangeECDHP521},
		{[]string{ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP521, ssh.KeyExchangeMLKEM768X25519}, ssh.KeyExchangeMLKEM768X25519},
	} {
		server := newTestSFTP(t, "polyfin", "sftp password", newHostKey(t), t.TempDir(), func(config *ssh.ServerConfig) {
			config.KeyExchanges = c.server
		})
		remote, err := dialSFTP(t.Context(), Destination{Kind: KindSFTP, Address: server.host, Port: server.port, Username: "polyfin",
			Folder: server.dir}, "sftp password", "", 10*time.Second, nil)
		if err != nil {
			t.Fatalf("%q: %v", c.server, err)
		}
		if got := remote.conn.Conn.(ssh.AlgorithmsConnMetadata).Algorithms().KeyExchange; got != c.want {
			t.Errorf("a server offering %q: %s, want %s", c.server, got, c.want)
		}
		_ = remote.close()
	}
}
