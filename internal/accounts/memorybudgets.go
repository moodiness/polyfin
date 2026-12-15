package accounts

import (
	"errors"

	"github.com/moodiness/polyfin/internal/memory"
)

// ErrInvalidImportMemory reports a Settings.ImportMemoryMiB other than 0
// outside [MinImportMemoryMiB, MaxImportMemoryMiB].
var ErrInvalidImportMemory = errors.New("invalid import memory")

// The bounds of Settings.ImportMemoryMiB, in MiB; 0, its default, takes
// importMemoryShare of the memory Polyfin may count on (see
// memory.Total), between autoImportMemory and mostAutoImportMemory.
const (
	MinImportMemoryMiB = 64
	MaxImportMemoryMiB = 65536

	importMemoryShare    = 1.0 / 8
	autoImportMemory     = 256 << 20
	mostAutoImportMemory = 2 << 30
)

// ImportMemory is the memory, in bytes, that what one import of a user's
// own watch data reads may take (see ImportMemoryMiB).
func (s Settings) ImportMemory() int64 {
	if s.ImportMemoryMiB > 0 {
		return int64(s.ImportMemoryMiB) << 20
	}
	return memory.Share(importMemoryShare, autoImportMemory, mostAutoImportMemory)
}
