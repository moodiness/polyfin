package rtsp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// description is what a session description from DESCRIBE tells: the
// tuners the server has, 0 when it does not say, and its media.
type description struct {
	tuners int
	media  []media
}

// media is an m= line of a session description with its attributes: its
// type (video, audio...), its transport, its formats, the encoding each
// dynamic format names, and the address to SETUP it at.
type media struct {
	kind      string
	transport string
	formats   []string
	encodings map[string]string
	control   string
}

// parseDescription reads a session description (RFC 8866). The session
// name of a tuner box tells its tuners, written "s=Name:1 0,0,4" by the
// boxes that serve their channels over RTSP: the number of each kind of
// tuner after a version, which add up.
func parseDescription(body []byte) description {
	var d description
	var m *media
	scanner := bufio.NewScanner(bytes.NewReader(body))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		kind, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch {
		case kind == "s" && m == nil:
			d.tuners = tunersOf(value)
		case kind == "m":
			fields := strings.Fields(value)
			if len(fields) < 3 {
				m = &media{}
			} else {
				m = &media{kind: fields[0], transport: fields[2], formats: fields[3:], encodings: map[string]string{}}
			}
			d.media = append(d.media, *m)
			m = &d.media[len(d.media)-1]
		case kind == "a" && m != nil:
			name, attribute, _ := strings.Cut(value, ":")
			switch name {
			case "control":
				m.control = strings.TrimSpace(attribute)
			case "rtpmap":
				format, encoding, _ := strings.Cut(strings.TrimSpace(attribute), " ")
				encoding, _, _ = strings.Cut(encoding, "/")
				if m.encodings != nil {
					m.encodings[format] = strings.ToUpper(encoding)
				}
			}
		}
	}
	return d
}

// tunersOf reads a tuner box's session name, "Name:1 0,0,4": a name and
// a version, then the tuners of each kind, added up; 0 for a name of
// another form.
func tunersOf(name string) int {
	head, counts, ok := strings.Cut(strings.TrimSpace(name), " ")
	label, version, named := strings.Cut(head, ":")
	if !ok || !named || label == "" || strings.ContainsAny(label, " \t") || version == "" || strings.Trim(version, "0123456789") != "" {
		return 0
	}
	total := 0
	for field := range strings.SplitSeq(strings.TrimSpace(counts), ",") {
		n, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || n < 0 || n > 1000 {
			return 0
		}
		total += n
	}
	if total > maxTuners {
		return 0
	}
	return total
}

// maxTuners bounds the tuners a box may tell: past it, they are unknown.
const maxTuners = 64

// ErrNotMPEGTS reports a server whose session description offers no
// single MPEG-TS stream, as a camera's H.264 video: Polyfin reads
// MPEG-TS over RTP only.
var ErrNotMPEGTS = errors.New("the RTSP server does not send one MPEG-TS stream")

// mpegTSControl returns the address to SETUP the single MPEG-TS stream of
// a description at, resolved against base, the description's own
// address: it must have exactly one media, video over RTP of payload type
// 33, or of a dynamic type whose encoding is MP2T.
func mpegTSControl(d description, base *url.URL) (string, error) {
	if len(d.media) != 1 {
		return "", fmt.Errorf("%w: it describes %d media", ErrNotMPEGTS, len(d.media))
	}
	m := d.media[0]
	ts := m.kind == "video" && m.transport == "RTP/AVP" && slices.ContainsFunc(m.formats, func(format string) bool {
		return format == strconv.Itoa(mpegTS) || m.encodings[format] == "MP2T"
	})
	if !ts {
		what := m.kind
		for _, format := range m.formats {
			if encoding := m.encodings[format]; encoding != "" {
				what += " " + encoding
			}
		}
		return "", fmt.Errorf("%w: its media is %s", ErrNotMPEGTS, cut(strings.TrimSpace(what), 60))
	}
	if m.control == "" || m.control == "*" {
		return base.String(), nil
	}
	control, err := url.Parse(m.control)
	if err != nil {
		return "", fmt.Errorf("%w: its media has no address", ErrNotMPEGTS)
	}
	if control.IsAbs() {
		return control.String(), nil
	}
	// RTSP addresses a media relative to the whole, as its directory.
	dir := *base
	dir.RawQuery = ""
	if !strings.HasSuffix(dir.Path, "/") {
		dir.Path += "/"
		dir.RawPath = ""
	}
	return dir.ResolveReference(control).String(), nil
}
