package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/transcribe"
)

// The subtitles made by speech recognition, as Settings › Playback lists
// them for administrators: every job, with its progress and who asked, to
// cancel one under way or delete one and the subtitle it made; and the
// Test button of the endpoint's settings.

func (h *handler) speechRoutes(mux *http.ServeMux) {
	speech := func(next http.HandlerFunc) http.Handler {
		return h.administrator(func(w http.ResponseWriter, r *http.Request) {
			if h.Speech == nil {
				writeError(w, http.StatusNotFound, "not_found")
				return
			}
			next(w, r)
		})
	}
	mux.Handle("GET /admin/api/speech-subtitles", speech(h.speechJobs))
	mux.Handle("POST /admin/api/speech-subtitles/{id}/cancel", speech(h.cancelSpeechJob))
	mux.Handle("DELETE /admin/api/speech-subtitles/{id}", speech(h.deleteSpeechJob))
	mux.Handle("POST /admin/api/settings/speech/test", speech(h.testSpeech))
}

// speechJobJSON is a job of speech recognition: the title it was asked
// for, its language as an ISO 639-2/B code, its state (waiting, running,
// done, failed or cancelled), the seconds of audio transcribed out of
// lengthSeconds, 0 until known, and who asked, null once their account is
// gone. A job that failed tells why in failure (version_gone, no_audio,
// no_timestamps, endpoint, audio or too_large), and in error what the
// endpoint or FFmpeg said.
type speechJobJSON struct {
	ID            string           `json:"id"`
	Title         string           `json:"title"`
	Language      string           `json:"language"`
	State         string           `json:"state"`
	DoneSeconds   int              `json:"doneSeconds"`
	LengthSeconds int              `json:"lengthSeconds"`
	Failure       string           `json:"failure,omitempty"`
	Error         string           `json:"error,omitempty"`
	RequestedBy   *speechAskerJSON `json:"requestedBy"`
	CreatedAt     time.Time        `json:"createdAt"`
	FinishedAt    *time.Time       `json:"finishedAt,omitempty"`
}

type speechAskerJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func newSpeechJobJSON(job transcribe.Job) speechJobJSON {
	j := speechJobJSON{ID: job.ID.String(), Title: job.Title, Language: job.Language, State: job.State,
		DoneSeconds: int(job.Done.Seconds()), LengthSeconds: int(job.Length.Seconds()), Failure: job.Failure, Error: job.Error,
		CreatedAt: job.CreatedAt, FinishedAt: job.FinishedAt}
	if job.RequestedBy != nil {
		j.RequestedBy = &speechAskerJSON{ID: job.RequestedBy.String(), Name: job.RequestedByName}
	}
	return j
}

// speechJobs lists the jobs: those running, those waiting in their order,
// then the others, the latest first; and whether an endpoint is set.
func (h *handler) speechJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := h.Speech.List(r.Context())
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	listed := make([]speechJobJSON, len(jobs))
	for i, job := range jobs {
		listed[i] = newSpeechJobJSON(job)
	}
	writeJSON(w, http.StatusOK, map[string]any{"on": h.Speech.On(), "jobs": listed})
}

// cancelSpeechJob cancels a job waiting or running, and answers it: 409
// job_finished for one over, 404 for none.
func (h *handler) cancelSpeechJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	job, err := h.Speech.Cancel(r.Context(), id)
	switch {
	case errors.Is(err, transcribe.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, transcribe.ErrFinished):
		writeError(w, http.StatusConflict, "job_finished")
	case err != nil:
		h.internalError(w, r, err)
	default:
		h.Logger.Info("An administrator cancelled a job of speech recognition", "administrator", sessionFrom(r.Context()).User.Name,
			"title", job.Title)
		writeJSON(w, http.StatusOK, newSpeechJobJSON(job))
	}
}

// deleteSpeechJob deletes a job, stopping it first, and the subtitle it
// made: 204, or 404 for none.
func (h *handler) deleteSpeechJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	switch err := h.Speech.Delete(r.Context(), id); {
	case errors.Is(err, transcribe.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case err != nil:
		h.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// speechTestJSON is the endpoint to try, as the settings form holds it
// before it is saved: a key left out is the one saved, sent only to the
// saved address's server.
type speechTestJSON struct {
	URL   string  `json:"speechUrl"`
	Key   *string `json:"speechKey"`
	Model string  `json:"speechModel"`
}

// testSpeech sends the endpoint a second of silence: 204 when it answers
// as a transcription should, 400 invalid_speech_url for an address that
// is none, 502 speech_unreachable with the message of what failed.
func (h *handler) testSpeech(w http.ResponseWriter, r *http.Request) {
	var body speechTestJSON
	if !decode(w, r, &body) {
		return
	}
	body.URL = strings.TrimSpace(body.URL)
	if body.URL == "" || !accounts.ValidSpeechURL(body.URL) {
		writeError(w, http.StatusBadRequest, "invalid_speech_url")
		return
	}
	settings := h.Accounts.Settings()
	var key string
	switch {
	case body.Key != nil:
		key = *body.Key
	case sameServer(body.URL, settings.SpeechURL):
		key = settings.SpeechKey
	}
	h.Activity.SpeechTested(r.Context(), sessionFrom(r.Context()).User.Name, body.URL)
	err := h.Speech.Check(r.Context(), transcribe.Endpoint{URL: body.URL, Key: key, Model: strings.TrimSpace(body.Model)})
	if err != nil {
		h.Logger.Info("The speech recognition endpoint failed its test", "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "speech_unreachable", "message": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sameServer reports whether two addresses have the same scheme and host.
func sameServer(a, b string) bool {
	ua, err := url.Parse(a)
	if err != nil {
		return false
	}
	ub, err := url.Parse(b)
	return err == nil && strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}
