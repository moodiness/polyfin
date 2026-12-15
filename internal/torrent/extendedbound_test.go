package torrent

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The values of an extension message are counted as decode reads them:
// those of the value it starts with, and not the bytes after it, which a
// ut_metadata message's piece is. Bytes that start with no whole value
// are not counted.
func TestAnExtensionMessagesValuesAreCountedAsDecoded(t *testing.T) {
	t.Parallel()
	piece := []byte(strings.Repeat("de", metadataBlock/2))
	for _, data := range [][]byte{[]byte("i1e"), []byte("1:a"), []byte("l1:ai2ee"), []byte("d1:ad1:bleee"),
		encode(map[string]any{"msg_type": 1, "piece": 0, "total_size": 3 * metadataBlock})} {
		value, _, err := decode(data)
		if err != nil {
			t.Fatalf("%q: %v", data, err)
		}
		n := values(value)
		for _, after := range [][]byte{nil, []byte("x"), piece} {
			message := slices.Concat(data, after)
			if !leadingValuesWithin(message, n) || leadingValuesWithin(message, n-1) {
				t.Errorf("%q, then %d bytes, holds %d values, which is not what was counted", data, len(after), n)
			}
		}
	}
	for _, data := range []string{"", "e", "x", "l1:a", "d1:a", "5:ab", "i1"} {
		if leadingValuesWithin([]byte(data), maxExtendedValues) {
			t.Errorf("%q, which starts with no whole value, was counted", data)
		}
	}
}

// A peer's extension message that holds more than maxExtendedValues
// values ends its connection before any is decoded, whatever its ID: it
// costs Polyfin no more than its bytes, where decoding a million values
// would keep tens of megabytes. A handshake of as many values as the
// bound is read. The test is not parallel, as it counts the bytes the
// process allocates.
func TestAPeersExtensionMessageOfTooManyValuesIsNotDecoded(t *testing.T) {
	tr, info := infoless(t, false)
	tr.mu.Lock()
	p, bounded, over := peerAt(tr, "127.0.0.2"), peerAt(tr, "127.0.0.3"), peerAt(tr, "127.0.0.4")
	tr.mu.Unlock()
	many := "l" + strings.Repeat("de", (maxMessage-3)/2) + "e"
	keyed := "d" + strings.Repeat("1:ade", (maxMessage-4)/5) + "e"
	for _, id := range []byte{0, extMetadata, 7} {
		for _, data := range []string{many, keyed} {
			message := append([]byte{id}, data...)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			err := tr.handle(p, msgExtended, message)
			runtime.ReadMemStats(&after)
			if allocated := after.TotalAlloc - before.TotalAlloc; !errors.Is(err, errExtendedValues) || allocated > maxMessage {
				t.Errorf("ID %d, %.1s: error %v after %d bytes allocated, want %v after %d at most", id, data, err, allocated,
					errExtendedValues, maxMessage)
			}
		}
	}

	// A handshake of n values: those a client sends, and a list of as
	// many integers as are left.
	handshake := func(n int) []byte {
		d := map[string]any{"m": map[string]any{"ut_metadata": 3}, "metadata_size": len(info), "v": "Client 1.0"}
		d["x"] = slices.Repeat([]any{1}, n-values(d)-2)
		if values(d) != n {
			t.Fatalf("a handshake of %d values, want %d", values(d), n)
		}
		return append([]byte{0}, encode(d)...)
	}
	if err := tr.handle(bounded, msgExtended, handshake(maxExtendedValues)); err != nil || bounded.queued() != 1 {
		t.Errorf("a handshake of as many values as the bound: error %v, %d requests sent, want one", err, bounded.queued())
	}
	if err := tr.handle(over, msgExtended, handshake(maxExtendedValues+1)); !errors.Is(err, errExtendedValues) || over.queued() != 0 {
		t.Errorf("a handshake of one value more: error %v, %d requests sent, want %v and none", err, over.queued(), errExtendedValues)
	}
}
