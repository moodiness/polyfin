package admin

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
)

// Linked channels: a channel's editor shows the channels of other sources
// that serve it too, in order, how each stands, and tests one (see
// package iptv, links.go).

// ChannelSources tells how the sources of linked channels stand, and tests
// one; the playback service and the library are one (see package main).
type ChannelSources interface {
	// SourceState tells until when a channel of a link, by its Stremio
	// identifier, is held back after it failed, nil when it is not, and
	// whether its source has no connection or tuner free.
	SourceState(ctx context.Context, source accounts.ID, channel string) (heldUntil *time.Time, noTuner bool)
	// TestSource tries the streams of a channel of a link now, by its
	// item and Stremio identifiers, for user: "" when one answered with a
	// live stream, else how the last failed (see playback.LiveFailure),
	// "busy" when its connections or tuners were all in use.
	TestSource(ctx context.Context, user accounts.User, item accounts.ID, channel string) (string, error)
}

type linkMemberJSON struct {
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
	ChannelID  string `json:"channelId"`
	Name       string `json:"name"`
	Number     string `json:"number"`
	// Present tells a channel turned on, of a source turned on, which
	// plays the link; HeldUntil when it is held back after it failed, and
	// NoTuner a source whose connections or tuners are all in use.
	Present   bool       `json:"present"`
	HeldUntil *time.Time `json:"heldUntil"`
	NoTuner   bool       `json:"noTuner"`
}

type channelLinksJSON struct {
	// Mode is how channels are linked on their own: off, group or all.
	Mode      string           `json:"mode"`
	Automatic bool             `json:"automatic"`
	Manual    bool             `json:"manual"`
	Members   []linkMemberJSON `json:"members"`
}

func (h *handler) newChannelLinksJSON(ctx context.Context, l iptv.ChannelLinks) channelLinksJSON {
	result := channelLinksJSON{Mode: l.Mode, Automatic: l.Automatic, Manual: l.Manual, Members: make([]linkMemberJSON, 0, len(l.Members))}
	for _, m := range l.Members {
		member := linkMemberJSON{SourceID: m.Source.String(), SourceName: m.SourceName, ChannelID: m.Channel.String(), Name: m.Name,
			Number: m.Number, Present: m.Present}
		if h.Sources != nil && len(l.Members) > 1 && m.Present {
			member.HeldUntil, member.NoTuner = h.Sources.SourceState(ctx, m.Source, m.StremioID)
		}
		result.Members = append(result.Members, member)
	}
	return result
}

// linkError answers an error of a link's edit, and reports whether there
// was one.
func (h *handler) linkError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, iptv.ErrInvalidLink):
		writeError(w, http.StatusBadRequest, "invalid_link")
	case errors.Is(err, iptv.ErrLinkSameSource):
		writeError(w, http.StatusBadRequest, "link_same_source")
	case errors.Is(err, iptv.ErrInvalidLinkMode):
		writeError(w, http.StatusBadRequest, "invalid_request")
	default:
		return h.answerFailure(w, r, err)
	}
	return true
}

// linkTarget reads the channel of a server's source a link request names.
func (h *handler) linkTarget(w http.ResponseWriter, r *http.Request) (accounts.ID, accounts.ID, bool) {
	scope, source, channel, ok := h.channelTarget(w, r, true)
	if ok && scope.Owner != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return accounts.ID{}, accounts.ID{}, false
	}
	return source, channel, ok
}

func (h *handler) channelLinks(w http.ResponseWriter, r *http.Request) {
	source, channel, ok := h.linkTarget(w, r)
	if !ok {
		return
	}
	links, err := h.IPTV.LinksOf(r.Context(), source, channel)
	if !h.linkError(w, r, err) {
		writeJSON(w, http.StatusOK, h.newChannelLinksJSON(r.Context(), links))
	}
}

func (h *handler) setChannelLinks(w http.ResponseWriter, r *http.Request) {
	source, channel, ok := h.linkTarget(w, r)
	if !ok {
		return
	}
	var body struct {
		Channels []string `json:"channels"`
	}
	if !decode(w, r, &body) {
		return
	}
	ids, ok := idList(w, body.Channels, "invalid_link")
	if !ok {
		return
	}
	links, err := h.IPTV.SetLinks(r.Context(), source, channel, ids)
	if !h.linkError(w, r, err) {
		writeJSON(w, http.StatusOK, h.newChannelLinksJSON(r.Context(), links))
	}
}

func (h *handler) resetChannelLinks(w http.ResponseWriter, r *http.Request) {
	source, channel, ok := h.linkTarget(w, r)
	if !ok {
		return
	}
	links, err := h.IPTV.ResetLinks(r.Context(), source, channel)
	if !h.linkError(w, r, err) {
		writeJSON(w, http.StatusOK, h.newChannelLinksJSON(r.Context(), links))
	}
}

type linkCandidateJSON struct {
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
	ChannelID  string `json:"channelId"`
	Name       string `json:"name"`
	Number     string `json:"number"`
	GuideID    string `json:"guideId"`
}

func (h *handler) channelLinkCandidates(w http.ResponseWriter, r *http.Request) {
	source, channel, ok := h.linkTarget(w, r)
	if !ok {
		return
	}
	found, err := h.IPTV.LinkCandidates(r.Context(), source, channel, r.URL.Query().Get("q"))
	if h.linkError(w, r, err) {
		return
	}
	items := make([]linkCandidateJSON, 0, len(found))
	for _, c := range found {
		items = append(items, linkCandidateJSON{SourceID: c.Source.String(), SourceName: c.SourceName, ChannelID: c.Channel.String(), Name: c.Name,
			Number: c.Number, GuideID: c.GuideID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// testChannelLink tries a channel of the link of the channel edited now:
// one of its channels, by its item identifier.
func (h *handler) testChannelLink(w http.ResponseWriter, r *http.Request) {
	source, channel, ok := h.linkTarget(w, r)
	if !ok {
		return
	}
	member, ok := pathID(w, r, "member")
	if !ok {
		return
	}
	if h.Sources == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	links, err := h.IPTV.LinksOf(r.Context(), source, channel)
	if h.linkError(w, r, err) {
		return
	}
	for _, m := range links.Members {
		if m.Channel != member {
			continue
		}
		failure, err := h.Sources.TestSource(r.Context(), sessionFrom(r.Context()).User, m.Channel, m.StremioID)
		if !h.linkError(w, r, err) {
			writeJSON(w, http.StatusOK, map[string]string{"failure": failure})
		}
		return
	}
	writeError(w, http.StatusNotFound, "not_found")
}

func (h *handler) setAutomaticLinks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode string `json:"mode"`
	}
	if !decode(w, r, &body) {
		return
	}
	if !h.linkError(w, r, h.IPTV.SetAutomaticLinks(r.Context(), body.Mode)) {
		w.WriteHeader(http.StatusNoContent)
	}
}
