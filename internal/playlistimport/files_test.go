package playlistimport

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// CSV files are read whatever their header's order and names, their
// separator, quoting and encoding; durations as seconds, minutes and
// seconds, or milliseconds when the header says so.
func TestCSVFilesAreRead(t *testing.T) {
	t.Parallel()
	utf16 := func(text string) []byte {
		data, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	latin1 := func(text string) []byte {
		data, err := charmap.Windows1252.NewEncoder().Bytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, c := range []struct {
		name string
		data []byte
		want []Entry
	}{
		{"an export's header, in its own order", []byte("Track URI,Track Name,Album Name,Artist Name(s),Duration (ms),ISRC\n" +
			"x:1,Paper Lanterns,Night Ferry,\"Velmor, Amber Club\",215000,us-ab1-26-00001\n"),
			[]Entry{{Title: "Paper Lanterns", Artist: "Velmor, Amber Club", Album: "Night Ferry", Duration: 215 * time.Second, ISRC: "USAB12600001"}}},
		{"no header: title, artist, album, duration", []byte("Paper Lanterns,Velmor,Night Ferry,3:35\nGlass Harbour,Velmor,,1:02:03\n"),
			[]Entry{{Title: "Paper Lanterns", Artist: "Velmor", Album: "Night Ferry", Duration: 215 * time.Second},
				{Title: "Glass Harbour", Artist: "Velmor", Duration: time.Hour + 2*time.Minute + 3*time.Second}}},
		{"semicolons, quotes holding separators, quotes and lines", []byte("titre;artiste;durée\n\"Rain; \"\"again\"\"\";Tide Choir;200\n" +
			"\"Two\nlines\";Tide Choir;\n"),
			[]Entry{{Title: `Rain; "again"`, Artist: "Tide Choir", Duration: 200 * time.Second}, {Title: "Two\nlines", Artist: "Tide Choir"}}},
		{"tabs, a byte order mark, and an empty line", []byte("\xEF\xBB\xBFSong\tArtist\n\nÉté\tCœur Brisé\n"),
			[]Entry{{Title: "Été", Artist: "Cœur Brisé"}}},
		{"UTF-16 with its byte order mark", utf16("Title,Artist\nÉté,Cœur Brisé\n"),
			[]Entry{{Title: "Été", Artist: "Cœur Brisé"}}},
		{"Windows-1252", latin1("Title,Artist\nÉté,Cœur Brisé\n"), []Entry{{Title: "Été", Artist: "Cœur Brisé"}}},
		{"a number too long for seconds is milliseconds", []byte("Title,Length\nLong,240000\n"),
			[]Entry{{Title: "Long", Duration: 240 * time.Second}}},
		{"rows without a title are left out", []byte("Title,Artist\n,Nobody\nKept,Somebody\n"), []Entry{{Title: "Kept", Artist: "Somebody"}}},
		{"no header, artists joined by semicolons, quoted or not", []byte("Paper Lanterns,Velmor;Amber Club;Tide Choir;Glass Band;Night Bus,Night Ferry,3:35\n" +
			"\"Glass Harbour\",\"Velmor;Amber Club\",\"Night Ferry\",\"0:42\"\nSlow Tide,Velmor,Night Ferry,4:00\n"),
			[]Entry{{Title: "Paper Lanterns", Artist: "Velmor;Amber Club;Tide Choir;Glass Band;Night Bus", Album: "Night Ferry", Duration: 215 * time.Second},
				{Title: "Glass Harbour", Artist: "Velmor;Amber Club", Album: "Night Ferry", Duration: 42 * time.Second},
				{Title: "Slow Tide", Artist: "Velmor", Album: "Night Ferry", Duration: 240 * time.Second}}},
		{"no header, semicolons, artists joined by commas", []byte("Paper Lanterns;Velmor, Amber Club, Tide Choir, Glass Band;Night Ferry;3:35\n" +
			"Slow Tide;Velmor;Night Ferry;4:00\n"),
			[]Entry{{Title: "Paper Lanterns", Artist: "Velmor, Amber Club, Tide Choir, Glass Band", Album: "Night Ferry", Duration: 215 * time.Second},
				{Title: "Slow Tide", Artist: "Velmor", Album: "Night Ferry", Duration: 240 * time.Second}}},
		{"a header naming the separator", []byte("Track Name,Artist Name(s),Album Name,Track Duration (ms)\n" +
			"Paper Lanterns,Velmor;Amber Club;Tide Choir;Glass Band;Night Bus,Night Ferry,215000\n"),
			[]Entry{{Title: "Paper Lanterns", Artist: "Velmor;Amber Club;Tide Choir;Glass Band;Night Bus", Album: "Night Ferry", Duration: 215 * time.Second}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			listing, err := ReadFile("Road Trip.csv", c.data)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(listing.Entries, c.want) {
				t.Errorf("entries %+v, want %+v", listing.Entries, c.want)
			}
			if listing.Name != "Road Trip" {
				t.Errorf("name %q", listing.Name)
			}
		})
	}
}

// XSPF playlists give their title and tracks, an ISRC among a track's
// identifiers, and the file of a track without a title; the encoding they
// declare does not matter once read.
func TestXSPFPlaylistsAreRead(t *testing.T) {
	t.Parallel()
	data, err := charmap.ISO8859_1.NewEncoder().Bytes([]byte(`<?xml version="1.0" encoding="ISO-8859-1"?>
<playlist version="1" xmlns="http://xspf.org/ns/0/">
  <title>Été &amp; more</title>
  <trackList>
    <track><title>Paper Lanterns</title><creator>Velmor</creator><album>Night Ferry</album><duration>215000</duration>
      <identifier>https://musicbrainz.org/recording/0f0c2d6e-0000-4000-8000-000000000001</identifier>
      <identifier>isrc:USAB12600001</identifier></track>
    <track><location>file:///music/Velmor/Glass%20Harbour.flac</location><location>other.flac</location></track>
    <track><creator>No title</creator></track>
  </trackList>
</playlist>`))
	if err != nil {
		t.Fatal(err)
	}
	listing, err := ReadFile("list.xspf", data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{{Title: "Paper Lanterns", Artist: "Velmor", Album: "Night Ferry", Duration: 215 * time.Second, ISRC: "USAB12600001"},
		{Title: "Glass Harbour"}}
	if listing.Name != "Été & more" || !slices.Equal(listing.Entries, want) {
		t.Errorf("%q %+v", listing.Name, listing.Entries)
	}
}

// Files that hold no song, or that are neither CSV nor XSPF, are refused,
// and so are those of more songs than a playlist holds.
func TestUnreadableFilesAreRefused(t *testing.T) {
	t.Parallel()
	for name, data := range map[string]string{
		"empty":         "",
		"header only":   "Title,Artist\n",
		"broken XML":    "<playlist><trackList><track>",
		"binary":        "\x00\x01\x02",
		"XML, no songs": `<playlist xmlns="http://xspf.org/ns/0/"><trackList/></playlist>`,
	} {
		if _, err := ReadFile("f", []byte(data)); !errors.Is(err, ErrUnreadableFile) {
			t.Errorf("%s: %v", name, err)
		}
	}
	long := "Title\n" + strings.Repeat("Song\n", MaxEntries+1)
	if _, err := ReadFile("f.csv", []byte(long)); !errors.Is(err, ErrTooManyEntries) {
		t.Errorf("too long: %v", err)
	}
	xspf := `<playlist xmlns="http://xspf.org/ns/0/"><trackList>` + strings.Repeat("<track><title>Song</title></track>", MaxEntries+1) +
		"</trackList></playlist>"
	if _, err := ReadFile("f.xspf", []byte(xspf)); !errors.Is(err, ErrTooManyEntries) {
		t.Errorf("too long an XSPF: %v", err)
	}
	// A file of empty tracks, as long as a file may be, is refused before
	// its tracks are all held.
	head, tail := `<playlist xmlns="http://xspf.org/ns/0/"><trackList>`, "</trackList></playlist>"
	empty := head + strings.Repeat("<track/>", (MaxFileBytes-len(head)-len(tail))/len("<track/>")) + tail
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := ReadFile("f.xspf", []byte(empty))
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrTooManyEntries) {
		t.Errorf("an XSPF of empty tracks: %v", err)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 256<<20 {
		t.Errorf("an XSPF of empty tracks allocated %d MiB", allocated>>20)
	}
	// Files of elements nested as deep as a file allows are refused, in
	// the playlist, in its title, and in a track's fields and extension.
	start := head[:strings.Index(head, "<trackList>")]
	nested := func(before, after string) string {
		n := (MaxFileBytes - len(head) - len(tail) - len(before) - len(after) - 64) / len("<a></a>")
		return start + before + strings.Repeat("<a>", n) + strings.Repeat("</a>", n) + after +
			"<trackList><track><title>Song</title></track></trackList></playlist>"
	}
	deep := strings.Repeat("<a>", 1<<20) + strings.Repeat("</a>", 1<<20)
	for name, data := range map[string]string{
		"in the playlist":    nested("", ""),
		"never closed":       start + strings.Repeat("<a>", (MaxFileBytes-len(start))/len("<a>")),
		"in its title":       nested("<title>", "</title>"),
		"in a track":         head + "<track><title>Song</title><extension>" + deep + "</extension></track>" + tail,
		"in a track's title": head + "<track><title>" + deep + "</title></track>" + tail,
	} {
		runtime.ReadMemStats(&before)
		_, err := ReadFile("f.xspf", []byte(data))
		runtime.ReadMemStats(&after)
		if !errors.Is(err, ErrUnreadableFile) {
			t.Errorf("nested %s: %v", name, err)
		}
		if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 256<<20 {
			t.Errorf("nested %s allocated %d MiB", name, allocated>>20)
		}
	}
}

// Entries are keyed by their source's identifier, else their ISRC, else
// their artist and title folded; the same key again is numbered.
func TestEntriesAreKeyed(t *testing.T) {
	t.Parallel()
	entries := []Entry{{Key: "mbid:a", Title: "A"}, {Title: "B", ISRC: "USAB12600001"}, {Title: "Café (feat. Ann)", Artist: "Velmor"},
		{Title: "cafe", Artist: "VELMOR"}}
	entryKeys(entries)
	keys := []string{entries[0].Key, entries[1].Key, entries[2].Key, entries[3].Key}
	want := []string{"mbid:a", "isrc:USAB12600001", "name:velmor|cafe", "name:velmor|cafe#2"}
	if !slices.Equal(keys, want) {
		t.Errorf("keys %q, want %q", keys, want)
	}
}
