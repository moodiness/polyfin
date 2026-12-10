package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/logs"
	"github.com/moodiness/polyfin/internal/userexport"
)

const (
	// maxStreamedDownloads bounds the downloads written as the database is
	// read, server-wide: each holds a connection, and the data export a
	// snapshot, for as long as the browser takes to read it.
	maxStreamedDownloads = 2
	// downloadWriteWait bounds each write of a streamed download: a
	// browser that reads nothing for that long loses the download, and
	// gives its place back.
	downloadWriteWait = 30 * time.Second
)

// holdDownload takes a place among the streamed downloads for the user
// signed in, and returns the function that gives it back; it answers 503
// busy and false when every place is taken, or when that user has a
// download under way already, so that one user never takes every place.
func (h *handler) holdDownload(w http.ResponseWriter, r *http.Request) (func(), bool) {
	user := sessionFrom(r.Context()).User.ID
	h.downloadingMu.Lock()
	defer h.downloadingMu.Unlock()
	if !h.downloading[user] {
		select {
		case h.downloads <- struct{}{}:
			h.downloading[user] = true
			return func() {
				h.downloadingMu.Lock()
				delete(h.downloading, user)
				h.downloadingMu.Unlock()
				<-h.downloads
			}, true
		default:
		}
	}
	w.Header().Set("Retry-After", "30")
	writeError(w, http.StatusServiceUnavailable, "busy")
	return nil, false
}

// downloadFailed ends a streamed download that failed after its first
// bytes: the browser marks it failed rather than keeping a file cut
// short. A download the browser cancelled did not fail, and is logged as
// internalError logs an abandoned request.
func (h *handler) downloadFailed(r *http.Request, message string, err error) {
	if r.Context().Err() != nil {
		h.Logger.Debug(message, "path", logs.Route(r), "error", err)
	} else {
		h.Logger.Warn(message, "path", logs.Route(r), "error", err)
	}
	panic(http.ErrAbortHandler)
}

// downloadWriter writes a streamed download, each write within
// downloadWriteWait, and tells whether anything was written.
type downloadWriter struct {
	http.ResponseWriter
	control *http.ResponseController
	written bool
}

func newDownloadWriter(w http.ResponseWriter) *downloadWriter {
	return &downloadWriter{ResponseWriter: w, control: http.NewResponseController(w)}
}

func (d *downloadWriter) Write(p []byte) (int, error) {
	d.written = true
	// A writer that cannot take a deadline writes without one.
	_ = d.control.SetWriteDeadline(time.Now().Add(downloadWriteWait))
	return d.ResponseWriter.Write(p)
}

// Unwrap gives http.ResponseController the writer underneath.
func (d *downloadWriter) Unwrap() http.ResponseWriter { return d.ResponseWriter }

// exportUserData answers the data of the user of the path as a JSON file,
// for administrators.
func (h *handler) exportUserData(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	h.exportData(w, r, id)
}

// exportOwnData answers the data of the user signed in as a JSON file.
func (h *handler) exportOwnData(w http.ResponseWriter, r *http.Request) {
	h.exportData(w, r, sessionFrom(r.Context()).User.ID)
}

// exportData answers everything Polyfin keeps about the user id as a JSON
// file, written as it is read (see userexport.Exporter.Write) as one of
// the streamed downloads (see holdDownload), and records who downloaded it
// in the activity log.
func (h *handler) exportData(w http.ResponseWriter, r *http.Request, id accounts.ID) {
	if h.UserData == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	user, err := h.Accounts.User(r.Context(), id)
	if accountError(w, err) {
		return
	} else if err != nil {
		h.internalError(w, r, err)
		return
	}
	release, ok := h.holdDownload(w, r)
	if !ok {
		return
	}
	defer release()
	now := h.now()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", exportDisposition(user.Name, now))
	w.Header().Set("Cache-Control", "no-store")
	out := newDownloadWriter(w)
	server := userexport.Server{Name: h.Accounts.Settings().ServerName, Version: h.Version}
	if err := h.UserData.Write(r.Context(), out, id, server, now); err != nil {
		if !out.written {
			w.Header().Del("Content-Disposition")
			if errors.Is(err, userexport.ErrNotFound) {
				writeError(w, http.StatusNotFound, "not_found")
				return
			}
			h.internalError(w, r, err)
			return
		}
		h.downloadFailed(r, "The data of a user could not be exported", err)
	}
	h.Activity.DataExported(r.Context(), user, sessionFrom(r.Context()).User.Name)
}

// exportFileName names the file of the data of the user name exported at
// at: "polyfin-<name>-<date>.json", the name kept to its letters, marks
// and digits, each run of other characters made one dash, so that no
// system reads a folder, a dot or a control character in it.
func exportFileName(name string, at time.Time) string {
	return exportFile(safeName(name, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || r == '_'
	}), at)
}

func exportFile(name string, at time.Time) string {
	return "polyfin-" + name + "-" + at.Format(time.DateOnly) + ".json"
}

// safeName keeps the characters of name keep takes, each run of others
// made one dash, and is "user" when none is kept.
func safeName(name string, keep func(rune) bool) string {
	var safe strings.Builder
	dash := false
	for _, r := range name {
		switch {
		case keep(r):
			safe.WriteRune(r)
			dash = false
		case !dash && safe.Len() > 0:
			safe.WriteByte('-')
			dash = true
		}
	}
	if kept := strings.TrimSuffix(safe.String(), "-"); kept != "" {
		return kept
	}
	return "user"
}

// exportDisposition is the Content-Disposition of the data of the user
// name exported at at, named by exportFileName. A name beyond ASCII is
// given as filename* (RFC 6266), with filename an ASCII name for the
// browsers that read only that: the user's name with its accents dropped
// and its other letters made dashes.
func exportDisposition(name string, at time.Time) string {
	file := exportFileName(name, at)
	if isASCII(file) {
		return `attachment; filename="` + file + `"`
	}
	bare := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(name))
	ascii := exportFile(safeName(bare, func(r rune) bool {
		return r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
	}), at)
	var encoded strings.Builder
	for _, b := range []byte(file) {
		if b < utf8.RuneSelf && (unicode.IsLetter(rune(b)) || unicode.IsDigit(rune(b)) || strings.IndexByte("-._", b) >= 0) {
			encoded.WriteByte(b)
			continue
		}
		fmt.Fprintf(&encoded, "%%%02X", b)
	}
	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + encoded.String()
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
