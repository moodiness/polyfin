package xmltv

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// What a guide's channels and programmes keep is what they hold: a name cut
// to its bound, an identifier, an icon, a title, a category trimmed of the
// white space around it, never the rest of the text it was cut from.
// Readers count what they keep by its length (see library.channelMemory),
// which then tells what it takes.
//
// Not parallel: it measures the heap.
//
//nolint:paralleltest // measures the heap, which parallel tests would move
func TestWhatAGuideKeepsHoldsNothingOfTheTextItWasCutFrom(t *testing.T) {
	const count, padding = 16, 64 << 10
	space, long := strings.Repeat(" ", padding), strings.Repeat("é", padding/2)
	var guide strings.Builder
	guide.WriteString("<tv>")
	for i := range count {
		fmt.Fprintf(&guide, `<channel id="%[1]s%[1]sc%[2]d%[1]s"><display-name>%[3]s</display-name><icon src="%[1]shttp://icons.example/c%[2]d.png"/></channel>`,
			space, i, long)
		fmt.Fprintf(&guide, `<programme channel="%[1]sc%[2]d" start="20260104200000" stop="20260104210000"><title>%[1]sNews %[2]d%[1]s</title>`+
			`<sub-title>%[1]sPart%[1]s</sub-title><desc>%[1]sAbout%[1]s</desc><category>%[1]sNews%[1]s</category>`+
			`<icon src="%[1]shttp://icons.example/p%[2]d.png"/></programme>`, space, i)
	}
	guide.WriteString("</tv>")
	input := guide.String()

	var channels []Channel
	var programmes []Programme
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	err := Read(strings.NewReader(input), Options{},
		func(c Channel) error { channels = append(channels, c); return nil },
		func(p Programme) error { programmes = append(programmes, p); return nil })
	runtime.GC()
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != count || len(programmes) != count {
		t.Fatalf("%d channels and %d programmes, want %d of each", len(channels), len(programmes), count)
	}
	c, p := channels[1], programmes[1]
	if c.ID != "c1" || len(c.Names) != 1 || len(c.Names[0]) != maxName || !strings.HasPrefix(long, c.Names[0]) || c.Icon != "http://icons.example/c1.png" {
		t.Errorf("channel: %q, %d names, the first of %d bytes, icon %q", c.ID, len(c.Names), len(c.Names[0]), c.Icon)
	}
	if p.Channel != "c1" || p.Title != "News 1" || p.SubTitle != "Part" || p.Description != "About" || len(p.Categories) != 1 ||
		p.Categories[0] != "News" || p.Icon != "http://icons.example/p1.png" {
		t.Errorf("programme: %+v", p)
	}
	// Kept as cut from the guide, they would hold over 10 MiB.
	if held := int64(after.HeapAlloc) - int64(before.HeapAlloc); held > 1<<20 {
		t.Errorf("the channels and programmes kept hold %d bytes", held)
	}
	runtime.KeepAlive(input)
}
