package localfiles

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
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/moodiness/polyfin/internal/sshkeys"
	"github.com/moodiness/polyfin/internal/testsshkeys"
)

// hostKeySigner wraps a private key as a host key.
func hostKeySigner(t *testing.T, key any) ssh.Signer {
	t.Helper()
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// serveOnlyDSAHostKey serves SSH's first messages from a server whose only
// host key is a DSA key, until the test ends, and returns its address.
func serveOnlyDSAHostKey(t *testing.T) string {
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
	return listener.Addr().String()
}

// connectSFTP connects to the SFTP server at addr as reader, with password,
// the host key saved being saved; save is told the key a first connection
// saves, offered the one refused in place of the saved one.
func connectSFTP(t *testing.T, addr, password, saved string, save, offered func(string)) (*sftpShare, error) {
	t.Helper()
	u, err := url.Parse("sftp://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	s, err := newSFTP(u, shareAccess{address: u.String(), user: "reader", password: password},
		hostKeys{saved: saved, save: save, offered: offered}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	_, err = s.connect(t.Context())
	return s, err
}

// A DSA private key is refused with an error of its own, in each format
// it comes in, with a passphrase or without: DSA keys are no longer
// accepted. A folder whose DSA key was saved before fails as
// dsa_private_key.
func TestADSAPrivateKeyIsRefusedWithItsOwnFailure(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "movies", "Nosferatu (1922).mkv"), 10)
	server := serveSFTP(t, "reader", "pass phrase", nil)
	address := "sftp://" + server.addr + sftpPath(filepath.Join(dir, "movies"))
	dsa := testsshkeys.NewDSA(t)
	for name, key := range map[string]string{"OpenSSH": dsa.OpenSSH, "OpenSSL": dsa.OpenSSL, "PKCS #8": dsa.PKCS8} {
		for _, passphrase := range []string{"", "pass phrase"} {
			_, err := e.service.Add(t.Context(), NewFolder{Name: "Server", Path: address, Kind: KindMovies, User: "reader",
				Password: "pass phrase", PrivateKey: key, Passphrase: passphrase})
			if !errors.Is(err, sshkeys.ErrDSAPrivateKey) {
				t.Errorf("%s, passphrase %q: %v", name, passphrase, err)
			}
		}
	}

	addon, err := e.service.Add(t.Context(), NewFolder{Name: "Server", Path: address, Kind: KindMovies, User: "reader", Password: "pass phrase"})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	if _, err := e.pool.Exec(t.Context(), "UPDATE local_folders SET share_private_key = $2 WHERE addon_id = $1", addon.ID,
		dsa.OpenSSL); err != nil {
		t.Fatal(err)
	}
	e.service.forgetRemote(addon.ID)
	if err := e.service.Scan(t.Context(), addon.ID); err != nil {
		t.Fatal(err)
	}
	if folder, err := e.service.Folder(t.Context(), addon.ID); err != nil || folder.Error != errDSAKey || folder.Files != 1 {
		t.Errorf("a DSA key saved before: %+v %v", folder, err)
	}
}

// A DSA host key saved before is no longer accepted: the folder fails as
// host_key_dsa, not host_key_changed, before the password is sent, and
// keeps its files. The saved key's fingerprint shows, and so does the key
// the server offers in its place, which is accepted as any other.
func TestASavedDSAHostKeyIsRefusedWithItsOwnFailure(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "movies", "Nosferatu (1922).mkv"), 10)
	server := serveSFTP(t, "reader", "pass phrase", nil)
	addon, err := e.service.Add(t.Context(), NewFolder{Name: "Server", Path: "sftp://" + server.addr + sftpPath(filepath.Join(dir, "movies")),
		Kind: KindMovies, User: "reader", Password: "pass phrase"})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	dsa := testsshkeys.NewDSA(t)
	if _, err := e.pool.Exec(t.Context(), "UPDATE local_folders SET share_host_key = $2 WHERE addon_id = $1", addon.ID,
		dsa.AuthorizedKey); err != nil {
		t.Fatal(err)
	}
	e.service.forgetRemote(addon.ID)
	server.mu.Lock()
	offered := ssh.FingerprintSHA256(server.hostKey.PublicKey())
	server.mu.Unlock()
	sent := len(server.sentTo(offered))
	if err := e.service.Scan(t.Context(), addon.ID); err != nil {
		t.Fatal(err)
	}
	folder, err := e.service.Folder(t.Context(), addon.ID)
	if err != nil || folder.Error != errHostKeyDSA || folder.Files != 1 || folder.OfferedHostKey != offered ||
		folder.HostKey != dsa.Fingerprint {
		t.Fatalf("a saved DSA key: %+v %v", folder, err)
	}
	if n := len(server.sentTo(offered)) - sent; n != 0 {
		t.Errorf("%d passwords sent to a key not accepted", n)
	}
	if _, err := e.service.Update(t.Context(), addon.ID, Changes{AcceptHostKey: offered}); err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	if folder, err := e.service.Folder(t.Context(), addon.ID); err != nil || folder.Error != "" || folder.HostKey != offered {
		t.Errorf("the key offered accepted: %+v %v", folder, err)
	}
}

// A server whose only host key is a DSA key fails as host_key_dsa, rather
// than as unreachable, whether a key is saved or not.
func TestAServerOfferingOnlyADSAHostKeyFailsAsSuch(t *testing.T) {
	t.Parallel()
	addr := serveOnlyDSAHostKey(t)
	signer, _ := newSigner(t)
	for _, saved := range []string{"", authorizedKey(signer.PublicKey())} {
		if _, err := connectSFTP(t, addr, "pass phrase", saved, nil, nil); shareFailure(err) != errHostKeyDSA {
			t.Errorf("saved %q: %s (%v)", saved, shareFailure(err), err)
		}
	}
}

// Without a saved host key, a post-quantum one is asked for first: the
// first connection to a server that has one saves it. A key saved before,
// of a type the server still has, keeps being asked for: the server, which
// gained an ML-DSA key, still matches it, rather than looking changed.
func TestAPostQuantumHostKeyIsSavedFirstAndASavedKeyStillMatches(t *testing.T) {
	t.Parallel()
	ecdsaKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	mldsaKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	mldsaSigner := hostKeySigner(t, mldsaKey)
	server := serveFakeSFTP(t, &fakeSFTP{user: "reader", password: "pass phrase",
		otherKeys: []ssh.Signer{hostKeySigner(t, ecdsaKey), mldsaSigner}})

	var saved string
	if _, err := connectSFTP(t, server.addr, "pass phrase", "", func(key string) { saved = key }, nil); err != nil {
		t.Fatal(err)
	}
	if sshkeys.Fingerprint(saved) != ssh.FingerprintSHA256(mldsaSigner.PublicKey()) {
		t.Errorf("the key saved at the first connection: %.40s", saved)
	}

	server.mu.Lock()
	ed25519Line := authorizedKey(server.hostKey.PublicKey())
	server.mu.Unlock()
	var offered string
	if _, err := connectSFTP(t, server.addr, "pass phrase", ed25519Line, nil, func(key string) { offered = key }); err != nil || offered != "" {
		t.Errorf("a saved Ed25519 key: %v, offered %.40s", err, offered)
	}
}

// A server whose only host key algorithm is ssh-rsa, beyond the preferred
// ones, is still reached: its key is saved at the first connection, and
// matches at the next.
func TestAServerOfferingOnlySSHRSAIsReachedByAShare(t *testing.T) {
	t.Parallel()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerWithAlgorithms(hostKeySigner(t, key).(ssh.AlgorithmSigner), []string{ssh.KeyAlgoRSA})
	if err != nil {
		t.Fatal(err)
	}
	server := serveFakeSFTP(t, &fakeSFTP{user: "reader", password: "pass phrase", hostKey: signer})
	var saved string
	if _, err := connectSFTP(t, server.addr, "pass phrase", "", func(key string) { saved = key }, nil); err != nil {
		t.Fatalf("first connection: %v", err)
	}
	if sshkeys.Fingerprint(saved) != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Errorf("the key saved at the first connection: %.40s", saved)
	}
	var offered string
	if _, err := connectSFTP(t, server.addr, "pass phrase", saved, nil, func(key string) { offered = key }); err != nil || offered != "" {
		t.Errorf("next connection: %v, offered %.40s", err, offered)
	}
}

// A server that no longer has a key of the saved key's type is asked
// again for any: the folder fails with host_key_changed before the
// password is sent, keeps its files, and shows the key offered, which is
// accepted as any other.
func TestAServerWithoutTheSavedKeysTypeOffersAnotherKeyToAShare(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "movies", "Nosferatu (1922).mkv"), 10)
	server := serveSFTP(t, "reader", "pass phrase", nil)
	addon, err := e.service.Add(t.Context(), NewFolder{Name: "Server", Path: "sftp://" + server.addr + sftpPath(filepath.Join(dir, "movies")),
		Kind: KindMovies, User: "reader", Password: "pass phrase"})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	ecdsaKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecdsaLine := authorizedKey(hostKeySigner(t, ecdsaKey).PublicKey())
	if _, err := e.pool.Exec(t.Context(), "UPDATE local_folders SET share_host_key = $2 WHERE addon_id = $1", addon.ID, ecdsaLine); err != nil {
		t.Fatal(err)
	}
	e.service.forgetRemote(addon.ID)
	server.mu.Lock()
	offered := ssh.FingerprintSHA256(server.hostKey.PublicKey())
	server.mu.Unlock()
	sent := len(server.sentTo(offered))
	if err := e.service.Scan(t.Context(), addon.ID); err != nil {
		t.Fatal(err)
	}
	folder, err := e.service.Folder(t.Context(), addon.ID)
	if err != nil || folder.Error != errHostKey || folder.Files != 1 || folder.OfferedHostKey != offered ||
		folder.HostKey != sshkeys.Fingerprint(ecdsaLine) {
		t.Fatalf("a saved ECDSA key: %+v %v", folder, err)
	}
	if n := len(server.sentTo(offered)) - sent; n != 0 {
		t.Errorf("%d passwords sent to a key not accepted", n)
	}
	if _, err := e.service.Update(t.Context(), addon.ID, Changes{AcceptHostKey: offered}); err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	if folder, err := e.service.Folder(t.Context(), addon.ID); err != nil || folder.Error != "" || folder.HostKey != offered {
		t.Errorf("the key offered accepted: %+v %v", folder, err)
	}
}

// The post-quantum key exchange is preferred, then those on larger curves
// or groups over those on 256-bit curves.
func TestTheShareKeyExchangeIsPostQuantumOrOnALargerCurveFirst(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		server []string
		want   string
	}{
		{[]string{ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP384}, ssh.KeyExchangeECDHP384},
		{[]string{ssh.KeyExchangeECDHP256, ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP521}, ssh.KeyExchangeECDHP521},
		{[]string{ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP521, ssh.KeyExchangeMLKEM768X25519}, ssh.KeyExchangeMLKEM768X25519},
	} {
		server := serveFakeSFTP(t, &fakeSFTP{user: "reader", password: "pass phrase", keyExchanges: c.server})
		s, err := connectSFTP(t, server.addr, "pass phrase", "", nil, nil)
		if err != nil {
			t.Fatalf("%q: %v", c.server, err)
		}
		s.mu.Lock()
		got := s.conn.Conn.(ssh.AlgorithmsConnMetadata).Algorithms().KeyExchange
		s.mu.Unlock()
		if got != c.want {
			t.Errorf("a server offering %q: %s, want %s", c.server, got, c.want)
		}
	}
}
