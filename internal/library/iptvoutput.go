package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// The playlists and guides Polyfin gives IPTV apps (see the jellyfin
// package's iptvoutput.go) list the user's channels and their programmes
// as apps see them, from what is kept only: no addon is asked while an
// app waits.

// KeptChannels lists the user's channels as Channels does, from the
// catalog pages kept only: those missing are fetched in the background,
// for the next listing (see keptOrLater). Each channel is recorded, so
// that its stream and its logo are found again by its identifier.
func (s *Service) KeptChannels(ctx context.Context, user accounts.User) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	channels, records := s.channels(withKeptOrLater(ctx), v)
	return s.overridden(channels), s.save(ctx, records)
}

// KeptGuide is a guide of a user's channels, listed once as KeptChannels
// lists them, whose programmes are read a few channels at a time: a
// guide of thousands of channels never holds all their programmes at
// once.
type KeptGuide struct {
	// Channels are the user's channels, in order.
	Channels []Item
	s        *Service
	read     context.Context
	v        view
	user     accounts.User
	listed   []Item
	records  []record
}

// NewKeptGuide lists the user's channels for a guide (see KeptGuide),
// from the catalog pages kept only, and records them.
func (s *Service) NewKeptGuide(ctx context.Context, user accounts.User) (*KeptGuide, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	read := withKeptOrLater(ctx)
	listed, records := s.channels(read, v)
	if err := s.save(ctx, records); err != nil {
		return nil, err
	}
	return &KeptGuide{Channels: s.overridden(listed), s: s, read: read, v: v, user: user, listed: listed, records: records}, nil
}

// Programs lists the programmes of channels, some of g.Channels, that
// overlap [from, to), as Guide lists them, from what is kept.
func (g *KeptGuide) Programs(ctx context.Context, channels []accounts.ID, from, to time.Time) ([]Item, error) {
	return g.s.guide(ctx, g.read, g.v, g.user, g.listed, g.records, GuideQuery{From: from, To: to, Channels: channels, Kept: true})
}

// GuideVersion sums up what the programmes Guide lists user, beyond their
// channels, depend on: the XMLTV guides' downloads and mappings, the
// catalog pages of the user's live TV catalogs (Native EPG), the channels
// Polyfin airs and what hides their programmes (parental control, blocked
// genres, hidden titles), and the administrators' edits. A change of any
// of them changes it; it stays the same while none changes, within one
// run of Polyfin. Its channels are summed up by the caller, who lists
// them.
func (s *Service) GuideVersion(ctx context.Context, user accounts.User) (string, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return "", err
	}
	state, err := s.guideState(ctx)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	number := func(n uint64) { _ = binary.Write(h, binary.BigEndian, n) }
	text := func(t string) { number(uint64(len(t))); h.Write([]byte(t)) }
	moment := func(t time.Time) { number(uint64(t.UnixNano())) }
	text(state)
	text(v.country)
	number(s.editChanges.Load())
	number(s.addons.Changes())
	for _, src := range v.channels {
		h.Write(src.addon.addon.ID[:])
		text(src.catalog.Type)
		text(src.catalog.ID)
		text(src.genre)
		number(s.catalogVersions.of(src))
	}
	for _, c := range v.virtual {
		h.Write(c.ID[:])
		moment(c.UpdatedAt)
		moment(c.Epoch)
	}
	optional := func(n *int) {
		if n == nil {
			number(0)
			return
		}
		number(1)
		number(uint64(*n))
	}
	optional(v.parental.MaxRating)
	optional(v.parental.MaxSubRating)
	for _, kind := range v.parental.BlockUnrated {
		text(kind)
	}
	number(uint64(len(v.genres)))
	for _, genre := range v.genres {
		text(genre)
	}
	hidden := slices.SortedFunc(maps.Keys(v.hidden), func(a, b accounts.ID) int { return bytes.Compare(a[:], b[:]) })
	number(uint64(len(hidden)))
	for _, id := range hidden {
		h.Write(id[:])
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}
