package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/backup"
	"github.com/moodiness/polyfin/internal/testdb"
	"github.com/moodiness/polyfin/internal/testdb/pgtools"
)

const fakeDump = "PGDMP partial complete"

// fakeTools runs pg_dump and pg_restore as test subprocesses.
func fakeTools(t *testing.T) func(*backup.Config, testDeps) {
	pgDump, pgRestore := pgtools.Tool(t, t.TempDir(), "pg_dump"), pgtools.Restore(t)
	return func(c *backup.Config, _ testDeps) {
		c.PgDump, c.PgRestore, c.DatabaseURL = pgDump, pgRestore, "postgresql://polyfin@127.0.0.1:1/polyfin"
	}
}

const testPassphrase = "correct horse battery"

// fetch sends a request of b's session and returns the answer, its body
// read.
func (b browser) fetch(method, path, contentType string, body io.Reader) (*http.Response, []byte) {
	b.api.t.Helper()
	request, _ := http.NewRequestWithContext(b.api.t.Context(), method, b.api.url+"/admin/api"+path, body)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := b.client.Do(request)
	if err != nil {
		b.api.t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response, data
}

// The backup passphrase is at least 12 characters, and never answered.
// Saved, it encrypts the backups, which are downloaded as they are, or
// decrypted with the passphrase typed; restoring one asks for it.
func TestEncryptedBackupsAreDownloadedAndRestored(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	api, _, service := backupAPI(t, dir, fakeTools(t))
	administrator := api.signedIn("administrator", true)
	member := api.signedIn("member", false)

	settings := map[string]any{"serverName": "Polyfin", "quickConnectEnabled": true, "language": "en", "backupPassphrase": "eleven char"}
	if status, body, _ := administrator.call(http.MethodPut, "/settings", settings); status != http.StatusBadRequest ||
		body["error"] != "invalid_backup_passphrase" {
		t.Errorf("a short passphrase: %d %v", status, body)
	}
	settings["backupPassphrase"] = testPassphrase
	status, saved, _ := administrator.call(http.MethodPut, "/settings", settings)
	if _, answered := saved["backupPassphrase"]; status != http.StatusOK || saved["backupPassphraseSet"] != true || answered {
		t.Fatalf("saved: %d %v %v", status, saved["backupPassphraseSet"], saved["backupPassphrase"])
	}
	if err := service.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	made, _ := service.Status(t.Context())
	if !strings.HasSuffix(made.File, ".dump.enc") {
		t.Fatalf("the backup made: %q", made.File)
	}
	sealed, err := os.ReadFile(filepath.Join(dir, made.File))
	if err != nil || bytes.Contains(sealed, []byte(fakeDump)) {
		t.Fatalf("the backup is in the clear: %v", err)
	}
	_, files, _ := administrator.call(http.MethodGet, "/backup/files", nil)
	if folder, _ := files["folder"].([]any); len(folder) != 1 || folder[0].(map[string]any)["encrypted"] != true {
		t.Errorf("files: %v", files)
	}

	// As it is.
	response, data := administrator.fetch(http.MethodGet, "/backup/files/"+made.File, "", nil)
	if response.StatusCode != http.StatusOK || !bytes.Equal(data, sealed) ||
		response.Header.Get("Content-Disposition") != `attachment; filename="`+made.File+`"` {
		t.Errorf("download: %d %q", response.StatusCode, response.Header)
	}
	if response, _ := member.fetch(http.MethodGet, "/backup/files/"+made.File, "", nil); response.StatusCode != http.StatusForbidden {
		t.Errorf("a member's download: %d", response.StatusCode)
	}
	if response, _ := administrator.fetch(http.MethodGet, "/backup/files/notes.txt", "", nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("another file: %d", response.StatusCode)
	}

	// Decrypted.
	check := "/backup/files/" + made.File + "/check"
	if status, body, _ := administrator.call(http.MethodPost, check, map[string]string{"passphrase": "not the passphrase"}); status != http.StatusBadRequest ||
		body["error"] != "wrong_passphrase" {
		t.Errorf("a wrong passphrase: %d %v", status, body)
	}
	status, checked, _ := administrator.call(http.MethodPost, check, map[string]string{"passphrase": testPassphrase})
	ticket, _ := checked["ticket"].(string)
	if status != http.StatusOK || ticket == "" {
		t.Fatalf("the passphrase: %d %v", status, checked)
	}
	decrypted := "/backup/files/" + made.File + "/decrypted?ticket=" + url.QueryEscape(ticket)
	if response, _ := member.fetch(http.MethodGet, decrypted, "", nil); response.StatusCode != http.StatusForbidden {
		t.Errorf("a member's decrypted download: %d", response.StatusCode)
	}
	response, data = administrator.fetch(http.MethodGet, decrypted, "", nil)
	if response.StatusCode != http.StatusOK || string(data) != fakeDump || response.ContentLength != int64(len(fakeDump)) ||
		response.Header.Get("Content-Disposition") != `attachment; filename="`+strings.TrimSuffix(made.File, ".enc")+`"` {
		t.Errorf("decrypted: %d %q %q", response.StatusCode, data, response.Header)
	}
	// A ticket serves once.
	if response, _ := administrator.fetch(http.MethodGet, decrypted, "", nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("a ticket used twice: %d", response.StatusCode)
	}
	plain := "polyfin-20200101-000000.dump"
	if err := os.WriteFile(filepath.Join(dir, plain), []byte(fakeDump), 0o600); err != nil {
		t.Fatal(err)
	}
	if status, body, _ := administrator.call(http.MethodPost, "/backup/files/"+plain+"/check", map[string]string{"passphrase": testPassphrase}); status != http.StatusBadRequest ||
		body["error"] != "not_encrypted" {
		t.Errorf("a backup not encrypted: %d %v", status, body)
	}

	// Restored once its passphrase opened it.
	status, plan, _ := administrator.call(http.MethodPost, "/backup/restore/prepare", map[string]any{"file": made.File})
	if status != http.StatusOK || plan["locked"] != true || plan["encrypted"] != true {
		t.Fatalf("prepared: %d %v", status, plan)
	}
	start := map[string]any{"id": plan["id"], "serverName": "Polyfin", "anyway": true}
	if status, body, _ := administrator.call(http.MethodPost, "/backup/restore", start); status != http.StatusConflict ||
		body["error"] != "passphrase_required" {
		t.Errorf("started locked: %d %v", status, body)
	}
	unlock := map[string]any{"id": plan["id"], "passphrase": "not the passphrase"}
	if status, body, _ := administrator.call(http.MethodPost, "/backup/restore/unlock", unlock); status != http.StatusBadRequest ||
		body["error"] != "wrong_passphrase" {
		t.Errorf("unlocked with a wrong passphrase: %d %v", status, body)
	}
	unlock["passphrase"] = testPassphrase
	if status, body, _ := administrator.call(http.MethodPost, "/backup/restore/unlock", unlock); status != http.StatusOK || body["locked"] != false ||
		body["id"] != plan["id"] {
		t.Errorf("unlocked: %d %v", status, body)
	}
	if status, body, _ := administrator.call(http.MethodPost, "/backup/restore", start); status != http.StatusAccepted {
		t.Errorf("started: %d %v", status, body)
	}
}

// encryptedBackup makes a backup encrypted with testPassphrase with the
// fake tools, and returns its name and content.
func encryptedBackup(t *testing.T) (string, []byte) {
	t.Helper()
	pgDump := pgtools.Tool(t, t.TempDir(), "pg_dump")
	dir := t.TempDir()
	service := backup.New(backup.Config{Folder: func() string { return dir }, PgDump: pgDump, DatabaseURL: "postgresql://polyfin@127.0.0.1:1/polyfin",
		Settings: func() accounts.Settings { return accounts.Settings{BackupsKept: 1, BackupPassphrase: testPassphrase} },
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := service.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("the folder: %v %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	return entries[0].Name(), data
}

// The setup page restores a backup instead of creating the first
// administrator, with the setup code alone, checked before the backup is
// even received; once an administrator exists, it no longer can.
func TestTheSetupPageRestoresABackup(t *testing.T) {
	t.Parallel()
	name, sealed := encryptedBackup(t)
	pgRestore := pgtools.Restore(t)
	setupFolder := filepath.Join(t.TempDir(), "backups")
	var service *backup.Service
	api := newTestAPI(t, 10, func(o *Options, d testDeps) {
		service = backup.New(backup.Config{Folder: func() string { return "" }, SetupFolder: setupFolder, PgRestore: pgRestore, DB: d.pool,
			Settings: o.Accounts.Settings, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		o.Backups = service
	})
	b := api.browser()
	upload := func(code string) (int, map[string]any) {
		t.Helper()
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+"/admin/api/setup/restore/upload?name="+name,
			bytes.NewReader(sealed))
		request.Header.Set("Content-Type", "application/octet-stream")
		request.Header.Set("X-Polyfin-Setup-Code", code)
		response, err := b.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var body map[string]any
		_ = json.NewDecoder(response.Body).Decode(&body)
		return response.StatusCode, body
	}
	if status, body := upload("WXYZ-WXYZ"); status != http.StatusBadRequest || body["error"] != "invalid_setup_code" {
		t.Errorf("a wrong setup code: %d %v", status, body)
	}
	if _, err := os.Stat(setupFolder); !os.IsNotExist(err) {
		t.Errorf("a backup sent with a wrong setup code was written: %v", err)
	}
	status, plan := upload("abcd-efgh")
	if status != http.StatusOK || plan["locked"] != true || plan["uploaded"] != true {
		t.Fatalf("sent: %d %v", status, plan)
	}
	unlock := map[string]any{"setupCode": "WXYZ-WXYZ", "id": plan["id"], "passphrase": testPassphrase}
	if status, body, _ := b.call(http.MethodPost, "/setup/restore/unlock", unlock); status != http.StatusBadRequest ||
		body["error"] != "invalid_setup_code" {
		t.Errorf("unlocked with a wrong setup code: %d %v", status, body)
	}
	unlock["setupCode"], unlock["passphrase"] = setupCode, "not the passphrase"
	if status, body, _ := b.call(http.MethodPost, "/setup/restore/unlock", unlock); status != http.StatusBadRequest ||
		body["error"] != "wrong_passphrase" {
		t.Errorf("a wrong passphrase: %d %v", status, body)
	}
	unlock["passphrase"] = testPassphrase
	if status, body, _ := b.call(http.MethodPost, "/setup/restore/unlock", unlock); status != http.StatusOK || body["locked"] != false {
		t.Fatalf("unlocked: %d %v", status, body)
	}
	if status, body, _ := b.call(http.MethodPost, "/setup/restore", map[string]any{"setupCode": "WXYZ-WXYZ", "id": plan["id"]}); status != http.StatusBadRequest ||
		body["error"] != "invalid_setup_code" {
		t.Errorf("started with a wrong setup code: %d %v", status, body)
	}
	if status, body, _ := b.call(http.MethodPost, "/setup/restore", map[string]any{"setupCode": setupCode, "id": plan["id"]}); status != http.StatusAccepted {
		t.Fatalf("started: %d %v", status, body)
	}
	select {
	case requested := <-service.Requested():
		if requested.File != name || requested.By != "" {
			t.Errorf("requested: %+v", requested)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Polyfin is not asked to stop")
	}

	if _, err := api.store.CreateUser(t.Context(), accounts.NewUser{Name: "root", Password: "correct horse", IsAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	if status, body := upload(setupCode); status != http.StatusConflict || body["error"] != "setup_complete" {
		t.Errorf("once an administrator exists: %d %v", status, body)
	}
	if status, body, _ := b.call(http.MethodPost, "/setup/restore", map[string]any{"setupCode": setupCode, "id": plan["id"]}); status != http.StatusConflict ||
		body["error"] != "setup_complete" {
		t.Errorf("started once an administrator exists: %d %v", status, body)
	}
}

// A test restores the decrypted file once it has been unlocked. It
// neither stops the server nor relaxes the confirmation of a real restore.
func TestCheckRestoreOfAnEncryptedBackup(t *testing.T) {
	t.Setenv("PATH", pgtools.ServerPath(t))
	dump, restore := os.Getenv("POLYFIN_TEST_PG_DUMP"), os.Getenv("POLYFIN_TEST_PG_RESTORE")
	if dump == "" || restore == "" {
		t.Skip("no pg_dump or pg_restore configured")
	}
	dir := t.TempDir()
	api, _, service := backupAPI(t, dir, func(c *backup.Config, d testDeps) {
		c.PgDump, c.PgRestore, c.DatabaseURL = dump, restore, testdb.CopyURL(t, d.pool)
		c.Settings = func() accounts.Settings { return accounts.Settings{BackupPassphrase: testPassphrase, BackupsKept: 7} }
	})
	admin := api.signedIn("administrator", true)
	if err := service.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	made, err := service.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	status, plan, _ := admin.call(http.MethodPost, "/backup/restore/prepare", map[string]string{"file": made.File})
	if status != http.StatusOK || plan["locked"] != true || plan["canCheck"] != false {
		t.Fatalf("prepare: %d %v", status, plan)
	}
	body := map[string]any{"id": plan["id"]}
	const path = "/backup/restore/check"
	if status, b, _ := admin.call(http.MethodPost, path, body); status != http.StatusConflict || b["error"] != "passphrase_required" {
		t.Fatalf("locked: %d %v", status, b)
	}
	if status, b, _ := admin.call(http.MethodPost, "/backup/restore/unlock", map[string]any{"id": plan["id"], "passphrase": testPassphrase}); status != http.StatusOK || b["canCheck"] != true {
		t.Fatalf("unlock: %d %v", status, b)
	}
	if status, b, _ := admin.call(http.MethodPost, path, body); status != http.StatusOK || len(b) != 4 || b["administrators"] != 1.0 || b["users"] != 1.0 || b["items"] != 0.0 || b["libraries"] != 0.0 {
		t.Fatalf("test restore: %d %v", status, b)
	}
	if status, b, _ := admin.call(http.MethodPost, "/backup/restore", map[string]any{"id": plan["id"], "serverName": "other"}); status != http.StatusBadRequest || b["error"] != "wrong_server_name" {
		t.Errorf("server name: %d %v", status, b)
	}
	if status, _, _ := admin.call(http.MethodPost, "/backup/restore/discard", body); status != http.StatusNoContent {
		t.Errorf("discard: %d", status)
	}
	if status, b, _ := admin.call(http.MethodPost, path, body); status != http.StatusConflict || b["error"] != "restore_expired" {
		t.Errorf("expired plan: %d %v", status, b)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != made.File || len(service.Requested()) != 0 {
		t.Errorf("unexpected stop or leftover files: %v, %v", files, err)
	}
}
