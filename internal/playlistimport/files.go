package playlistimport

import (
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// MaxFileBytes bounds a file uploaded: 5,000 songs take some 500 KiB of
// CSV, and a playlist holds 10,000 at most.
const MaxFileBytes = 8 << 20

// ErrUnreadableFile reports a file that is neither CSV nor XSPF, or holds
// no song.
var ErrUnreadableFile = errors.New("the file is not a playlist Polyfin reads")

// ReadFile reads a playlist file: XSPF when it is XML, else CSV. Its name,
// without its extension, names the playlist when the file names none.
func ReadFile(name string, data []byte) (Listing, error) {
	text, err := decodeText(data)
	if err != nil {
		return Listing{}, ErrUnreadableFile
	}
	var listing Listing
	if strings.HasPrefix(strings.TrimSpace(text), "<") {
		listing, err = readXSPF(text)
	} else {
		listing, err = readCSV(text)
	}
	if err != nil {
		return Listing{}, err
	}
	if len(listing.Entries) == 0 {
		return Listing{}, ErrUnreadableFile
	}
	if listing.Name == "" {
		base := name[strings.LastIndexAny(name, `/\`)+1:]
		if dot := strings.LastIndexByte(base, '.'); dot > 0 {
			base = base[:dot]
		}
		listing.Name = strings.TrimSpace(base)
	}
	return listing, nil
}

// decodeText reads data as text: UTF-8, with or without its byte order
// mark, UTF-16 with one, else Windows-1252, which spreadsheets of
// western languages save as "CSV".
func decodeText(data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		data = data[3:]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		decoded, err := unicode.UTF16(unicode.BigEndian, unicode.ExpectBOM).NewDecoder().Bytes(data)
		if err != nil {
			return "", err
		}
		data = decoded
	}
	// Text holds no NUL: a file that does is not text.
	if bytes.IndexByte(data, 0) >= 0 {
		return "", ErrUnreadableFile
	}
	if utf8.Valid(data) {
		return string(data), nil
	}
	decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
	return string(decoded), err
}

// The columns of a CSV file, as its header names them.
const (
	columnTitle = iota
	columnArtist
	columnAlbum
	columnDuration
	columnISRC
	columnCount
)

// headerNames are the header cells that name each column, folded (see
// fold) with "name", "s" and "(ms)" left out of them: those of the files
// that services' exports and spreadsheets write, in English and in the
// admin app's other languages.
var headerNames = map[string]int{
	"title": columnTitle, "track": columnTitle, "song": columnTitle, "track title": columnTitle, "song title": columnTitle,
	"titre": columnTitle, "titel": columnTitle, "titulo": columnTitle, "titolo": columnTitle, "cancion": columnTitle, "brano": columnTitle,
	"chanson": columnTitle, "musica": columnTitle,
	"artist": columnArtist, "artists": columnArtist, "creator": columnArtist, "performer": columnArtist, "track artist": columnArtist,
	"artiste": columnArtist, "kunstler": columnArtist, "interpret": columnArtist, "artista": columnArtist, "interprete": columnArtist,
	"album": columnAlbum, "release": columnAlbum, "album title": columnAlbum, "albo": columnAlbum,
	"duration": columnDuration, "length": columnDuration, "time": columnDuration, "track duration": columnDuration,
	"song duration": columnDuration, "track length": columnDuration, "song length": columnDuration, "duree": columnDuration, "dauer": columnDuration,
	"lange": columnDuration, "duracion": columnDuration, "durata": columnDuration, "duracao": columnDuration,
	"isrc": columnISRC, "track isrc": columnISRC,
}

// headerNoise is what headerKey leaves out of a header cell.
var headerNoise = regexp.MustCompile(`\(s\)|\bnames?\b|\(ms\)|\bms\b|\bseconds\b|\(sec\)`)

func headerKey(cell string) string {
	return strings.Join(strings.Fields(fold(headerNoise.ReplaceAllString(strings.ToLower(cell), " "))), " ")
}

// readCSV reads a CSV file of songs: its header, when its first row
// names a title column, tells its columns, in any order; without one, they
// are title, artist, album, duration and ISRC. Cells are separated by
// commas, semicolons or tabs (see csvComma), and may be quoted. A
// duration is in seconds, minutes and seconds (3:25), or milliseconds
// when its header says so or it is too long to be seconds.
func readCSV(text string) (Listing, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = csvComma(text)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = true
	columns := [columnCount]int{0, 1, 2, 3, 4}
	millis := false
	var listing Listing
	for line := 0; ; line++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Listing{}, ErrUnreadableFile
		}
		if line == 0 {
			if found, ms, ok := csvHeader(record); ok {
				columns, millis = found, ms
				continue
			}
		}
		cell := func(column int) string {
			if i := columns[column]; i >= 0 && i < len(record) {
				return strings.TrimSpace(record[i])
			}
			return ""
		}
		e := Entry{Title: cell(columnTitle), Artist: cell(columnArtist), Album: cell(columnAlbum),
			Duration: parseDuration(cell(columnDuration), millis), ISRC: normalISRC(cell(columnISRC))}
		if e.Title == "" {
			continue
		}
		listing.Entries = append(listing.Entries, e)
		if len(listing.Entries) > MaxEntries {
			return Listing{}, ErrTooManyEntries
		}
	}
	return listing, nil
}

// csvSeparators are the separators of CSV files, the first preferred.
var csvSeparators = []rune{',', ';', '\t'}

// csvSample is how many rows csvComma reads with each separator.
const csvSample = 20

// csvComma is the separator of a CSV file's cells, as its first rows
// tell. Artists joined by semicolons in a file of commas, or by commas
// in a file of semicolons, may hold more of the other separator than
// the file's own on a line, so the count alone does not tell it:
//
//   - the separator that reads the first row as a header naming the most
//     columns, two at least;
//   - else the only one that cuts each of the first rows into as many
//     cells, more than one;
//   - else the one the first line holds most of, outside quotes.
func csvComma(text string) rune {
	header, named := rune(0), 1
	var even []rune
	for _, c := range csvSeparators {
		r := csv.NewReader(strings.NewReader(text))
		r.Comma = c
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		cells, same := 0, true
		for row := range csvSample {
			record, err := r.Read()
			if err != nil {
				break
			}
			if row == 0 {
				if columns, _, ok := csvHeader(record); ok && namedColumns(columns) > named {
					header, named = c, namedColumns(columns)
				}
				cells = len(record)
			}
			same = same && len(record) == cells
		}
		if same && cells > 1 {
			even = append(even, c)
		}
	}
	switch {
	case header != 0:
		return header
	case len(even) == 1:
		return even[0]
	}
	firstLine, _, _ := strings.Cut(text, "\n")
	counts := make([]int, len(csvSeparators))
	quoted := false
	for _, r := range firstLine {
		if r == '"' {
			quoted = !quoted
		}
		if i := slices.Index(csvSeparators, r); i >= 0 && !quoted {
			counts[i]++
		}
	}
	best := 0
	for i := range counts {
		if counts[i] > counts[best] {
			best = i
		}
	}
	return csvSeparators[best]
}

// namedColumns counts the columns a header names.
func namedColumns(columns [columnCount]int) int {
	n := 0
	for _, i := range columns {
		if i >= 0 {
			n++
		}
	}
	return n
}

// csvHeader reads a header row: the column of each field, -1 for those it
// does not name, and whether durations are in milliseconds. ok is false
// for a row that names no title column, which is a song.
func csvHeader(record []string) (columns [columnCount]int, millis, ok bool) {
	for i := range columns {
		columns[i] = -1
	}
	for i, cell := range record {
		column, named := headerNames[headerKey(cell)]
		if !named || columns[column] >= 0 {
			continue
		}
		columns[column] = i
		if column == columnDuration {
			lower := strings.ToLower(cell)
			millis = strings.Contains(lower, "ms") || strings.Contains(lower, "milli")
		}
	}
	return columns, millis, columns[columnTitle] >= 0
}

// parseDuration reads a duration: "3:25", "1:02:03", seconds, possibly
// with decimals, or milliseconds when millis is set or the number is too
// long for a song's seconds (over 10 hours). 0 when unknown.
func parseDuration(text string, millis bool) time.Duration {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	if strings.Contains(text, ":") {
		var total float64
		for part := range strings.SplitSeq(text, ":") {
			n, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
			if err != nil || n < 0 {
				return 0
			}
			total = total*60 + n
		}
		return time.Duration(total * float64(time.Second))
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 64)
	if err != nil || n <= 0 {
		return 0
	}
	if millis || n > 36000 {
		return time.Duration(n * float64(time.Millisecond))
	}
	return time.Duration(n * float64(time.Second))
}

// isrcPattern is an ISRC once upper case, without hyphens.
var isrcPattern = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}\d{7}$`)

// normalISRC is an ISRC upper case, without hyphens or spaces, from text
// that may be an address or a URN ending in it; empty when it is none.
func normalISRC(text string) string {
	text = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(text)))
	if i := strings.LastIndexAny(text, ":/"); i >= 0 {
		text = text[i+1:]
	}
	if !isrcPattern.MatchString(text) {
		return ""
	}
	return text
}

// xspfTrack is what Polyfin reads of an XSPF track: its first
// maxTrackLinks identifiers and locations.
type xspfTrack struct {
	Title, Creator, Album, Duration string
	Identifiers, Locations          []string
}

// maxTrackLinks bounds the identifiers and the locations kept of a track.
const maxTrackLinks = 16

// maxXSPFDepth bounds how deep an XSPF file's elements nest; XSPF's own
// go four deep (playlist, trackList, track, a field).
const maxXSPFDepth = 32

// readXSPF reads an XSPF playlist: its title, and each track's title,
// creator, album and duration (in milliseconds), its ISRC from an
// identifier naming one ("isrc:…", or an address ending in it). A track
// without a title takes the name of its location's file. Tracks are read
// one at a time and counted, so that a file of too many is refused
// before they are all held.
func readXSPF(text string) (Listing, error) {
	d := xml.NewDecoder(strings.NewReader(text))
	// The text is UTF-8 already, whatever the file declares (see
	// decodeText).
	d.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	var listing Listing
	// path names the elements open, from the root.
	var path []string
	rooted, tracks := false, 0
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) && rooted && len(path) == 0 {
			return listing, nil
		}
		if err != nil {
			return Listing{}, ErrUnreadableFile
		}
		switch element := token.(type) {
		case xml.StartElement:
			rooted = true
			switch {
			case len(path) == 1 && element.Name.Local == "title":
				title, err := xspfText(d, len(path)+1)
				if err != nil {
					return Listing{}, ErrUnreadableFile
				}
				listing.Name = strings.TrimSpace(title)
			case len(path) == 2 && path[1] == "trackList" && element.Name.Local == "track":
				if tracks++; tracks > MaxEntries {
					return Listing{}, ErrTooManyEntries
				}
				t, err := readXSPFTrack(d)
				if err != nil {
					return Listing{}, ErrUnreadableFile
				}
				if e, ok := xspfEntry(t); ok {
					listing.Entries = append(listing.Entries, e)
				}
			default:
				if len(path) == maxXSPFDepth {
					return Listing{}, ErrUnreadableFile
				}
				path = append(path, element.Name.Local)
			}
		case xml.EndElement:
			path = path[:len(path)-1]
		}
	}
}

// readXSPFTrack reads a track's elements, its start read already, to its
// end.
func readXSPFTrack(d *xml.Decoder) (xspfTrack, error) {
	var t xspfTrack
	for {
		token, err := d.Token()
		if err != nil {
			return xspfTrack{}, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			var field *string
			switch element.Name.Local {
			case "title":
				field = &t.Title
			case "creator":
				field = &t.Creator
			case "album":
				field = &t.Album
			case "duration":
				field = &t.Duration
			case "identifier":
				if len(t.Identifiers) < maxTrackLinks {
					t.Identifiers = append(t.Identifiers, "")
					field = &t.Identifiers[len(t.Identifiers)-1]
				}
			case "location":
				if len(t.Locations) < maxTrackLinks {
					t.Locations = append(t.Locations, "")
					field = &t.Locations[len(t.Locations)-1]
				}
			}
			text, err := xspfText(d, 4)
			if err != nil {
				return xspfTrack{}, err
			}
			if field != nil {
				*field = text
			}
		case xml.EndElement:
			return t, nil
		}
	}
}

// xspfText reads an element, its start read already at depth, to its
// end, and returns its own character data (not that of the elements
// inside it); ErrUnreadableFile once the elements inside it nest past
// maxXSPFDepth.
func xspfText(d *xml.Decoder, depth int) (string, error) {
	var text strings.Builder
	for open := 0; ; {
		token, err := d.Token()
		if err != nil {
			return "", err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if open++; depth+open > maxXSPFDepth {
				return "", ErrUnreadableFile
			}
		case xml.EndElement:
			if open == 0 {
				return text.String(), nil
			}
			open--
		case xml.CharData:
			if open == 0 {
				text.Write(t)
			}
		}
	}
}

// xspfEntry is a track's entry; false for a track without a title.
func xspfEntry(t xspfTrack) (Entry, bool) {
	e := Entry{Title: strings.TrimSpace(t.Title), Artist: strings.TrimSpace(t.Creator), Album: strings.TrimSpace(t.Album),
		Duration: parseDuration(t.Duration, true)}
	for _, id := range t.Identifiers {
		if lower := strings.ToLower(id); strings.Contains(lower, "isrc") {
			e.ISRC = normalISRC(id)
		}
	}
	if e.Title == "" && len(t.Locations) > 0 {
		location := t.Locations[0]
		location = location[strings.LastIndexAny(location, `/\`)+1:]
		if unescaped, err := url.PathUnescape(location); err == nil {
			location = unescaped
		}
		if dot := strings.LastIndexByte(location, '.'); dot > 0 {
			location = location[:dot]
		}
		e.Title = strings.TrimSpace(location)
	}
	return e, e.Title != ""
}
