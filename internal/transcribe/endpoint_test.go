package transcribe

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// tone is a WAV file of length, quiet but for a loud tone from start to
// end.
func tone(length, start, end time.Duration) []byte {
	samples := int(length.Seconds() * SampleRate)
	file := make([]byte, wavHeader+2*samples)
	for i := range samples {
		at := time.Duration(i) * time.Second / SampleRate
		if at >= start && at < end {
			v := int16(8000)
			if i/20%2 == 1 {
				v = -8000
			}
			file[wavHeader+2*i], file[wavHeader+2*i+1] = byte(v), byte(uint16(v)>>8)
		}
	}
	putHeader(file)
	return file
}

// The audio goes as a WAV file in a multipart form, with the model, the
// language and the answer asked, the key as a bearer token; the segments
// answered come back with their times.
func TestTranscribeSendsTheAudioAndReadsTheSegments(t *testing.T) {
	t.Parallel()
	f := newFakeEndpoint(t, "s3cret")
	segments, err := Endpoint{URL: f.URL, Key: "s3cret", Model: "small"}.Transcribe(t.Context(), tone(5*time.Second, time.Second, 3*time.Second), "fr")
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 1 || segments[0].Start != time.Second || segments[0].End != 3*time.Second || segments[0].Text != " speech" {
		t.Errorf("segments: %+v", segments)
	}
	want := []fakeRequest{{Model: "small", Language: "fr", Format: "verbose_json", Granularity: "segment", ContentType: "audio/wav", Audio: 5 * time.Second}}
	if got := f.sent(); !slices.Equal(got, want) {
		t.Errorf("sent %+v, want %+v", got, want)
	}
	// Without a model nor a language, the endpoint chooses.
	if _, err := (Endpoint{URL: f.URL + "/", Key: "s3cret"}).Transcribe(t.Context(), tone(time.Second, 0, 0), ""); err != nil {
		t.Fatal(err)
	}
	if got := f.sent()[1]; got.Model != "" || got.Language != "" {
		t.Errorf("sent %+v", got)
	}
}

// A base address ending in /v1 gets no second one; another gets it.
func TestTheTranscriptionsAddress(t *testing.T) {
	t.Parallel()
	for base, want := range map[string]string{
		"http://speech:8080":             "http://speech:8080/v1/audio/transcriptions",
		"http://speech:8080/":            "http://speech:8080/v1/audio/transcriptions",
		"https://speech.example/v1":      "https://speech.example/v1/audio/transcriptions",
		"https://speech.example/api/v1/": "https://speech.example/api/v1/audio/transcriptions",
		"https://speech.example/compat":  "https://speech.example/compat/v1/audio/transcriptions",
	} {
		if got := (Endpoint{URL: base}).address(); got != want {
			t.Errorf("%s: %s, want %s", base, got, want)
		}
	}
}

// A wrong key is refused for good, with the endpoint's message; so is an
// answer without times. A busy or failing endpoint, or one too slow to
// answer, may answer later.
func TestEndpointFailures(t *testing.T) {
	t.Parallel()
	f := newFakeEndpoint(t, "s3cret")
	audio := tone(time.Second, 0, 0)
	_, err := Endpoint{URL: f.URL, Key: "wrong"}.Transcribe(t.Context(), audio, "")
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusUnauthorized || status.Message != "Incorrect API key provided" || temporary(err) {
		t.Errorf("wrong key: %v", err)
	}
	if _, err := (Endpoint{URL: f.URL}).Transcribe(t.Context(), audio, ""); !errors.As(err, &status) || status.Status != http.StatusUnauthorized {
		t.Errorf("no key: %v", err)
	}

	answers := map[string]http.HandlerFunc{
		"no times": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"text":"hello there"}`) },
		"busy":     func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "slow down", http.StatusTooManyRequests) },
		"failing": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "out of memory", http.StatusInternalServerError)
		},
		"unknown model": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"model not found"}`)
		},
		"silence": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"text":""}`) },
		"cut":     func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"segments":[{"start":0,`) },
		"moved": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, f.URL+"/v1/audio/transcriptions", http.StatusTemporaryRedirect)
		},
	}
	want := map[string]struct {
		temporary bool
		message   string
	}{
		"no times": {false, ErrNoTimestamps.Error()}, "busy": {true, "the endpoint answered HTTP 429: slow down"},
		"failing": {true, "the endpoint answered HTTP 500: out of memory"}, "unknown model": {false, "the endpoint answered HTTP 404: model not found"},
		"cut": {true, "unexpected end of JSON input"}, "moved": {false, "the endpoint answered HTTP 307"},
	}
	for name, answer := range answers {
		server := httptest.NewServer(answer)
		segments, err := Endpoint{URL: server.URL}.Transcribe(t.Context(), audio, "")
		server.Close()
		w, failing := want[name]
		switch {
		case !failing && (err != nil || len(segments) != 0):
			t.Errorf("%s: %+v %v", name, segments, err)
		case failing && (err == nil || err.Error() != w.message || temporary(err) != w.temporary):
			t.Errorf("%s: %v, temporary %v", name, err, err != nil && temporary(err))
		}
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reading the body lets the server see the client leave.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	defer slow.Close()
	_, err = Endpoint{URL: slow.URL, Client: &http.Client{Timeout: 100 * time.Millisecond}}.Transcribe(t.Context(), audio, "")
	if err == nil || !temporary(err) {
		t.Errorf("slow: %v", err)
	}
}

// The Test button's check passes against an endpoint that answers, and
// fails with what the endpoint said.
func TestCheck(t *testing.T) {
	t.Parallel()
	f := newFakeEndpoint(t, "s3cret")
	if err := (Endpoint{URL: f.URL, Key: "s3cret"}).Check(t.Context()); err != nil {
		t.Errorf("check: %v", err)
	}
	if sent := f.sent(); len(sent) != 1 || sent[0].Audio != time.Second || sent[0].Language != "en" {
		t.Errorf("sent %+v", sent)
	}
	if err := (Endpoint{URL: f.URL, Key: "other"}).Check(t.Context()); err == nil || !strings.Contains(err.Error(), "Incorrect API key") {
		t.Errorf("wrong key: %v", err)
	}
}
