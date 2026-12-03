package transcribe

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
	"unicode/utf8"
)

// Endpoint is a speech recognition endpoint that answers the common
// transcription API: POST {URL}/v1/audio/transcriptions, a multipart form
// holding the audio as a WAV file, answered with the segments of its
// speech and their times (response_format verbose_json). A URL that ends
// in /v1 is not given a second one. Key, when set, is sent as a bearer
// token; Model, when set, names the model.
type Endpoint struct {
	URL, Key, Model string
	// Client sends the requests; nil uses one that waits at most
	// requestTimeout for each answer.
	Client *http.Client
}

// requestTimeout bounds one request: a chunk of about ten minutes, which a
// slow endpoint on a CPU takes minutes to transcribe.
const requestTimeout = 15 * time.Minute

// maxAnswerBytes bounds an answer: a chunk's segments take tens of
// kilobytes.
const maxAnswerBytes = 8 << 20

// defaultClient refuses redirects, as the update tool's client does: a
// redirect shows as the endpoint's answer.
var defaultClient = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone(), Timeout: requestTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Segment is a stretch of speech the endpoint recognized: its times within
// the audio sent, and its text.
type Segment struct {
	Start, End time.Duration
	Text       string
}

// ErrNoTimestamps reports an endpoint that answered text without the
// times of its segments: its model cannot time subtitles.
var ErrNoTimestamps = errors.New("the endpoint gave the text without the times of its segments")

// StatusError is an answer of the endpoint other than 200 OK, with the
// message it gave, if any.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the endpoint answered HTTP %d", e.Status)
	}
	return fmt.Sprintf("the endpoint answered HTTP %d: %s", e.Status, e.Message)
}

// temporary reports whether an error may not happen again: the endpoint
// unreachable, busy or failing on its side, slow to answer, or its answer
// cut short or garbled. Refusals, as of a wrong key or an unknown model,
// and an answer without times are for good.
func temporary(err error) bool {
	var status *StatusError
	if errors.As(err, &status) {
		return status.Status == http.StatusRequestTimeout || status.Status == http.StatusTooManyRequests || status.Status >= 500
	}
	return !errors.Is(err, ErrNoTimestamps) && !errors.Is(err, context.Canceled)
}

// address is where transcriptions are sent.
func (e Endpoint) address() string {
	base := strings.TrimRight(e.URL, "/")
	if strings.HasSuffix(base, "/v1") {
		return base + "/audio/transcriptions"
	}
	return base + "/v1/audio/transcriptions"
}

// Transcribe sends audio, a WAV file, and returns the segments the
// endpoint heard in it, language being the ISO 639-1 code of what it
// speaks, empty to let the endpoint tell.
func (e Endpoint) Transcribe(ctx context.Context, audio []byte, language string) ([]Segment, error) {
	// The form's fields, then the file's head, the audio, and the form's
	// end: the audio is sent as it is, not copied into the form.
	var head bytes.Buffer
	form := multipart.NewWriter(&head)
	fields := [][2]string{{"response_format", "verbose_json"}, {"timestamp_granularities[]", "segment"}, {"temperature", "0"}}
	if e.Model != "" {
		fields = append(fields, [2]string{"model", e.Model})
	}
	if language != "" {
		fields = append(fields, [2]string{"language", language})
	}
	for _, field := range fields {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return nil, err
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="audio.wav"`)
	header.Set("Content-Type", "audio/wav")
	if _, err := form.CreatePart(header); err != nil {
		return nil, err
	}
	// Close writes the form's end after the file's head.
	split := head.Len()
	if err := form.Close(); err != nil {
		return nil, err
	}
	front, end := head.Bytes()[:split], head.Bytes()[split:]
	body := func() io.ReadCloser {
		return io.NopCloser(io.MultiReader(bytes.NewReader(front), bytes.NewReader(audio), bytes.NewReader(end)))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.address(), body())
	if err != nil {
		return nil, err
	}
	request.ContentLength = int64(head.Len() + len(audio))
	request.GetBody = func() (io.ReadCloser, error) { return body(), nil }
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("Accept", "application/json")
	if e.Key != "" {
		request.Header.Set("Authorization", "Bearer "+e.Key)
	}
	client := e.Client
	if client == nil {
		client = defaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, &StatusError{Status: response.StatusCode, Message: answerMessage(data)}
	}
	var answer struct {
		Text     string `json:"text"`
		Segments *[]struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, err
	}
	if answer.Segments == nil {
		if strings.TrimSpace(answer.Text) != "" {
			return nil, ErrNoTimestamps
		}
		return nil, nil
	}
	segments := make([]Segment, 0, len(*answer.Segments))
	for _, s := range *answer.Segments {
		segments = append(segments, Segment{Start: seconds(s.Start), End: seconds(s.End), Text: s.Text})
	}
	return segments, nil
}

func seconds(s float64) time.Duration {
	return time.Duration(s * float64(time.Second)).Round(time.Millisecond)
}

// answerMessage is what an answer other than 200 OK says: the message of
// a JSON error object, else its text, on one line and cut short.
func answerMessage(data []byte) string {
	var answer struct {
		Error json.RawMessage `json:"error"`
	}
	message := string(data)
	if json.Unmarshal(data, &answer) == nil && len(answer.Error) > 0 {
		var detail struct {
			Message string `json:"message"`
		}
		var text string
		switch {
		case json.Unmarshal(answer.Error, &detail) == nil && detail.Message != "":
			message = detail.Message
		case json.Unmarshal(answer.Error, &text) == nil:
			message = text
		}
	}
	message = strings.Join(strings.Fields(message), " ")
	if len(message) > 200 {
		cut := 200
		for !utf8.RuneStart(message[cut]) {
			cut--
		}
		message = message[:cut] + "…"
	}
	return message
}

// Check sends the endpoint a second of silence, as the settings' Test
// button asks: nil when it answers as a transcription should.
func (e Endpoint) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	silence := make([]byte, wavHeader+SampleRate*2)
	putHeader(silence)
	_, err := e.Transcribe(ctx, silence, "en")
	return err
}

// SampleRate is the rate of the audio sent: mono, 16-bit.
const SampleRate = 16000

// wavHeader is the size of a WAV file's header.
const wavHeader = 44

// putHeader writes the header of a WAV file over the first wavHeader
// bytes of file, the mono 16-bit samples at SampleRate that follow,
// little-endian, being its data.
func putHeader(file []byte) {
	data := len(file) - wavHeader
	copy(file, "RIFF")
	binary.LittleEndian.PutUint32(file[4:], uint32(36+data))
	copy(file[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(file[16:], 16)
	binary.LittleEndian.PutUint16(file[20:], 1)
	binary.LittleEndian.PutUint16(file[22:], 1)
	binary.LittleEndian.PutUint32(file[24:], SampleRate)
	binary.LittleEndian.PutUint32(file[28:], SampleRate*2)
	binary.LittleEndian.PutUint16(file[32:], 2)
	binary.LittleEndian.PutUint16(file[34:], 16)
	copy(file[36:], "data")
	binary.LittleEndian.PutUint32(file[40:], uint32(data))
}
