package hls

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// StyledSubtitle is an ASS or SSA track selected for this conversion.
// Read uses the server's bounded subtitle and attachment readers. Only
// the encoding that starts FFmpeg needs the bytes, once across seeks.
type StyledSubtitle struct {
	Key  string
	Read func(context.Context) (script []byte, fonts [][]byte, err error)
}

// styledCopy keeps libass away from the original address. The ass filter
// reads a script directly, without opening a second media input or
// probing the subtitle as a playlist. File names never come from the file.
func (m *Manager) styledCopy(ctx context.Context, sub *StyledSubtitle, name string) string {
	filter, err := sub.write(ctx, name)
	if err != nil && ctx.Err() == nil {
		m.logger.Warn("Could not prepare an ASS or SSA track. Playing without subtitles.")
	}
	return filter
}

func (s *StyledSubtitle) write(ctx context.Context, name string) (string, error) {
	script, fonts, err := s.Read(ctx)
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if len(script) == 0 {
		return "", errors.New("empty styled subtitle")
	}
	path, err := filepath.Abs(name + ".ass")
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(path, script, 0600); err != nil {
		return "", err
	}
	filter := "ass=filename=" + assPath(path)
	if len(fonts) > 0 {
		dir := path + ".fonts"
		if err := os.Mkdir(dir, 0700); err == nil {
			for i, font := range fonts {
				// Fonts are optional. A missing attachment falls back to system fonts.
				if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(i)+".ttf"), font, 0600); err != nil {
					break
				}
			}
			filter += ":fontsdir=" + assPath(dir)
		}
	}
	return filter, nil
}

// FFmpeg parses the graph and then the filter's colon-separated options.
// Escape both levels, including the drive separator on Windows.
func assPath(path string) string {
	path = filepath.ToSlash(path)
	path = strings.NewReplacer("\\", "\\\\", ":", "\\:", "'", "\\'").Replace(path)
	return strings.NewReplacer("\\", "\\\\", "'", "\\'", ",", "\\,", ";", "\\;", "[", "\\[", "]", "\\]").Replace(path)
}

func styledInput(input *Remux, filter string) *Remux {
	r, enc := *input, *input.Encode
	enc.assFilter = filter
	if filter == "" {
		enc.Styled = nil
	}
	r.Encode = &enc
	return &r
}
