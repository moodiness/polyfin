package hls

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

// videoStream is an MPEG-TS stream of pieces video keyframes, each
// followed by packets packets of the same video.
func videoStream(pieces, packets int) io.Reader {
	keyframe := make([]byte, tsPacket)
	// A PES start on PID 0x100 flagged as a random access point, with a
	// PTS.
	copy(keyframe, []byte{0x47, 0x41, 0x00, 0x30, 1, 0x40, 0, 0, 1, 0xe0, 0, 0, 0x80, 0x80, 5, 0x21, 0, 1, 0, 1})
	more := make([]byte, tsPacket)
	copy(more, []byte{0x47, 0x01, 0x00, 0x10})
	var stream bytes.Buffer
	for range pieces {
		stream.Write(keyframe)
		for range packets {
			stream.Write(more)
		}
	}
	return &stream
}

// The pieces of video waiting for their keyframe take the encodings'
// memory, each giving it back once filed: pieces that each fit in it play
// one after the other, however many, and one that does not stops the
// stream with ErrMemory. Nothing stays taken.
func TestPiecesWaitingForTheirKeyframeTakeTheEncodingsMemory(t *testing.T) {
	t.Parallel()
	memory := &room{limit: func() int64 { return 3 << 20 }}
	emitted := 0
	// 10 pieces of 1.4 MiB.
	err := splitTS(videoStream(10, 8000), func(piece) error {
		emitted++
		return nil
	}, memory)
	if err != nil || emitted != 10 {
		t.Fatalf("pieces that each fit: %d emitted, %v", emitted, err)
	}
	if memory.used != 0 {
		t.Errorf("memory still taken once the stream ended: %d", memory.used)
	}
	// A piece of 3.6 MiB.
	if err := splitTS(videoStream(2, 20000), func(piece) error { return nil }, memory); !errors.Is(err, ErrMemory) {
		t.Errorf("a piece past the memory: %v", err)
	}
	if memory.used != 0 {
		t.Errorf("memory still taken once the stream stopped: %d", memory.used)
	}
}
