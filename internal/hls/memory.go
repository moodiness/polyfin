package hls

import (
	"errors"
	"fmt"
	"sync"
)

// maxPiece bounds the bytes of FFmpeg's output an encoding holds for one
// piece until the keyframe that ends it, or for the copied audio of one
// segment of a kept conversion: a few seconds take a few tens of MiB even
// at remux bitrates. Past it, the job fails as FFmpeg failing does: the
// version is made so.
const maxPiece = 256 << 20

// errPieceTooLarge reports a piece past maxPiece.
var errPieceTooLarge = fmt.Errorf("a piece of FFmpeg's output passed %d MiB", maxPiece>>20)

// ErrMemory reports a job stopped as what it holds of FFmpeg's output
// would pass the memory the encodings may hold it in all together (see
// Manager.LimitMemory): the server is busy, as with ErrBusy, and a player
// asking again later may get its segment.
var ErrMemory = errors.New("the encodings hold as much media in memory as they may")

// room is the memory the encodings hold FFmpeg's output in, until it is
// written to segments.
type room struct {
	mu sync.Mutex
	// limit returns the bytes they may hold, 0 or less, or nil, for no
	// limit.
	limit func() int64
	used  int64
}

// take takes n bytes of the room, or reports ErrMemory when they would
// pass its limit.
func (r *room) take(n int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.limit != nil {
		if limit := r.limit(); limit > 0 && r.used+n > limit {
			return ErrMemory
		}
	}
	r.used += n
	return nil
}

// give gives back n bytes taken.
func (r *room) give(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.used -= n
}
