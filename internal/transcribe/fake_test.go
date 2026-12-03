package transcribe

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeEndpoint is a speech recognition endpoint for tests, answering the
// common transcription API: it checks the key, when it has one,
// reads the WAV file sent, and answers as segments the stretches of it
// louder than its noise, each saying "speech". answer, when set, answers
// a request instead, given how many came before it, unless it returns
// false.
type fakeEndpoint struct {
	*httptest.Server
	key string

	mu       sync.Mutex
	requests []fakeRequest
	answer   func(n int, w http.ResponseWriter, r *http.Request) bool
}

// fakeRequest is what a request sent.
type fakeRequest struct {
	Model, Language, Format, Granularity, ContentType string
	// Audio is how long the audio sent lasts.
	Audio time.Duration
}

func newFakeEndpoint(t *testing.T, key string) *fakeEndpoint {
	t.Helper()
	f := &fakeEndpoint{key: key}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeEndpoint) setAnswer(answer func(n int, w http.ResponseWriter, r *http.Request) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = answer
}

func (f *fakeEndpoint) sent() []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeRequest(nil), f.requests...)
}

func (f *fakeEndpoint) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/audio/transcriptions" {
		http.NotFound(w, r)
		return
	}
	if f.key != "" && r.Header.Get("Authorization") != "Bearer "+f.key {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error"}}`)
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	data, _ := io.ReadAll(file)
	samples, ok := readWAV(data)
	if !ok {
		http.Error(w, "not a mono 16 kHz WAV file", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	n := len(f.requests)
	f.requests = append(f.requests, fakeRequest{Model: r.FormValue("model"), Language: r.FormValue("language"),
		Format: r.FormValue("response_format"), Granularity: r.FormValue("timestamp_granularities[]"),
		ContentType: header.Header.Get("Content-Type"), Audio: time.Duration(len(samples)) * time.Second / SampleRate})
	answer := f.answer
	f.mu.Unlock()
	if answer != nil && answer(n, w, r) {
		return
	}
	type segment struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	}
	segments := []segment{}
	for _, s := range heard(samples) {
		segments = append(segments, segment{Start: s.Start.Seconds(), End: s.End.Seconds(), Text: " speech"})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"task": "transcribe", "text": "speech", "segments": segments})
}

// readWAV reads the samples of a mono 16-bit WAV file at SampleRate.
func readWAV(data []byte) ([]int16, bool) {
	if len(data) < wavHeader || string(data[:4]) != "RIFF" || string(data[8:16]) != "WAVEfmt " ||
		binary.LittleEndian.Uint16(data[22:]) != 1 || binary.LittleEndian.Uint32(data[24:]) != SampleRate ||
		int(binary.LittleEndian.Uint32(data[40:])) != len(data)-wavHeader {
		return nil, false
	}
	samples := make([]int16, (len(data)-wavHeader)/2)
	for i := range samples {
		samples[i] = int16(binary.LittleEndian.Uint16(data[wavHeader+2*i:]))
	}
	return samples, true
}

// heard finds the stretches of samples louder than their noise: windows
// of 50 ms whose level is past 1,000, joined over pauses under 400 ms,
// those shorter than 300 ms left out.
func heard(samples []int16) []Segment {
	const window = SampleRate / 20
	var segments []Segment
	var start, last time.Duration = -1, -1
	for i := 0; i+window <= len(samples); i += window {
		var sum float64
		for _, s := range samples[i : i+window] {
			sum += float64(s) * float64(s)
		}
		at := time.Duration(i) * time.Second / SampleRate
		if math.Sqrt(sum/window) < 1000 {
			continue
		}
		if start >= 0 && at-last > 400*time.Millisecond {
			if last-start >= 300*time.Millisecond {
				segments = append(segments, Segment{Start: start, End: last})
			}
			start = -1
		}
		if start < 0 {
			start = at
		}
		last = at + 50*time.Millisecond
	}
	if start >= 0 && last-start >= 300*time.Millisecond {
		segments = append(segments, Segment{Start: start, End: last})
	}
	return segments
}
