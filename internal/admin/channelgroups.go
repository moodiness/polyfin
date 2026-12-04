package admin

import (
	"errors"
	"net/http"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
)

// The channel groups of Live TV › Channel groups (see package iptv,
// channelgroups.go).

type groupRuleJSON struct {
	Field      string `json:"field"`
	Match      string `json:"match"`
	Value      string `json:"value"`
	IgnoreCase bool   `json:"ignoreCase"`
	Exclude    bool   `json:"exclude"`
}

// channelGroupDraftJSON is what an administrator sets of a group.
type channelGroupDraftJSON struct {
	Name        string          `json:"name"`
	FirstNumber *int            `json:"firstNumber"`
	Order       string          `json:"order"`
	MatchAll    bool            `json:"matchAll"`
	Rules       []groupRuleJSON `json:"rules"`
}

func (d channelGroupDraftJSON) draft() iptv.GroupDraft {
	rules := make([]iptv.Rule, 0, len(d.Rules))
	for _, r := range d.Rules {
		rules = append(rules, iptv.Rule(r))
	}
	return iptv.GroupDraft{Name: d.Name, FirstNumber: d.FirstNumber, Order: d.Order, MatchAll: d.MatchAll, Rules: rules}
}

type channelGroupJSON struct {
	ID string `json:"id"`
	channelGroupDraftJSON
	Position int `json:"position"`
	// Channels counts the channels the group holds.
	Channels int `json:"channels"`
}

func newChannelGroupJSON(g iptv.ChannelGroup) channelGroupJSON {
	rules := make([]groupRuleJSON, 0, len(g.Rules))
	for _, r := range g.Rules {
		rules = append(rules, groupRuleJSON(r))
	}
	return channelGroupJSON{ID: g.ID.String(), Position: g.Position, Channels: g.Channels, channelGroupDraftJSON: channelGroupDraftJSON{
		Name: g.Name, FirstNumber: g.FirstNumber, Order: g.Order, MatchAll: g.MatchAll, Rules: rules}}
}

// channelGroupError answers an error of a group's edit, and reports
// whether there was one: a rule that cannot be used names its index, why,
// and the regular expression's error.
func (h *handler) channelGroupError(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	var rule *iptv.RuleError
	switch {
	case errors.As(err, &rule):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_rule", "rule": rule.Index, "reason": rule.Reason,
			"message": rule.Message})
		return true
	case errors.Is(err, addons.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
		return true
	}
	for _, known := range []struct {
		err    error
		status int
		code   string
	}{
		{iptv.ErrInvalidGroupName, http.StatusBadRequest, "invalid_group_name"},
		{iptv.ErrGroupNameTaken, http.StatusConflict, "group_name_taken"},
		{iptv.ErrInvalidGroupNumber, http.StatusBadRequest, "invalid_group_number"},
		{iptv.ErrInvalidGroupOrder, http.StatusBadRequest, "invalid_request"},
		{iptv.ErrInvalidGroupsOrder, http.StatusBadRequest, "invalid_order"},
		{iptv.ErrTooManyRules, http.StatusBadRequest, "too_many_rules"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code)
			return true
		}
	}
	h.internalError(w, r, err)
	return true
}

func (h *handler) channelGroups(w http.ResponseWriter, r *http.Request) {
	groups, ungrouped, err := h.IPTV.ChannelGroups(r.Context())
	if h.channelGroupError(w, r, err) {
		return
	}
	mode, err := h.IPTV.AutomaticLinks(r.Context())
	if h.channelGroupError(w, r, err) {
		return
	}
	items := make([]channelGroupJSON, 0, len(groups))
	for _, g := range groups {
		items = append(items, newChannelGroupJSON(g))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "ungroupedListed": ungrouped, "automaticLinks": mode})
}

func (h *handler) channelGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	g, err := h.IPTV.ChannelGroup(r.Context(), id)
	if !h.channelGroupError(w, r, err) {
		writeJSON(w, http.StatusOK, newChannelGroupJSON(g))
	}
}

func (h *handler) createChannelGroup(w http.ResponseWriter, r *http.Request) {
	var body channelGroupDraftJSON
	if !decode(w, r, &body) {
		return
	}
	g, err := h.IPTV.CreateChannelGroup(r.Context(), body.draft())
	if h.channelGroupError(w, r, err) {
		return
	}
	h.Activity.ChannelGroupCreated(r.Context(), sessionFrom(r.Context()).User.Name, g.Name)
	writeJSON(w, http.StatusCreated, newChannelGroupJSON(g))
}

func (h *handler) updateChannelGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body channelGroupDraftJSON
	if !decode(w, r, &body) {
		return
	}
	g, err := h.IPTV.UpdateChannelGroup(r.Context(), id, body.draft())
	if h.channelGroupError(w, r, err) {
		return
	}
	h.Activity.ChannelGroupChanged(r.Context(), sessionFrom(r.Context()).User.Name, g.Name)
	writeJSON(w, http.StatusOK, newChannelGroupJSON(g))
}

func (h *handler) deleteChannelGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	name, err := h.IPTV.DeleteChannelGroup(r.Context(), id)
	if h.channelGroupError(w, r, err) {
		return
	}
	h.Activity.ChannelGroupDeleted(r.Context(), sessionFrom(r.Context()).User.Name, name)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) orderChannelGroups(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if !decode(w, r, &body) {
		return
	}
	ids, ok := idList(w, body.IDs, "invalid_order")
	if !ok {
		return
	}
	if !h.channelGroupError(w, r, h.IPTV.OrderChannelGroups(r.Context(), ids)) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// setUngroupedChannels lists the channels of no group in apps, or leaves
// them out.
func (h *handler) setUngroupedChannels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Listed *bool `json:"listed"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Listed == nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if !h.channelGroupError(w, r, h.IPTV.SetUngroupedChannels(r.Context(), *body.Listed)) {
		w.WriteHeader(http.StatusNoContent)
	}
}

type groupPreviewChannelJSON struct {
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
	Name       string `json:"name"`
	Number     string `json:"number"`
	Category   string `json:"category"`
	// Hidden tells a channel whose Show in apps is off.
	Hidden bool `json:"hidden"`
}

// previewChannelGroup tells what a draft's rules match. A rule that cannot
// be used is answered as ruleError, by its index, why and the regular
// expression's error, so that the preview shows it beside the rule.
func (h *handler) previewChannelGroup(w http.ResponseWriter, r *http.Request) {
	var body channelGroupDraftJSON
	if !decode(w, r, &body) {
		return
	}
	preview, err := h.IPTV.PreviewChannelGroup(r.Context(), body.draft())
	var rule *iptv.RuleError
	if errors.As(err, &rule) {
		writeJSON(w, http.StatusOK, map[string]any{"count": 0, "partial": false, "channels": []groupPreviewChannelJSON{},
			"ruleError": map[string]any{"rule": rule.Index, "reason": rule.Reason, "message": rule.Message}})
		return
	}
	if h.channelGroupError(w, r, err) {
		return
	}
	channels := make([]groupPreviewChannelJSON, 0, len(preview.Channels))
	for _, c := range preview.Channels {
		channels = append(channels, groupPreviewChannelJSON{SourceID: c.Source.String(), SourceName: c.SourceName, Name: c.Name, Number: c.Number,
			Category: c.Category, Hidden: c.Hidden})
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": preview.Count, "partial": preview.Partial, "channels": channels, "ruleError": nil})
}

// showChannelGroupInApps turns Show in apps on or off for the channels a
// group holds, or counts them for a dry run.
func (h *handler) showChannelGroupInApps(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Show   *bool `json:"show"`
		DryRun bool  `json:"dryRun"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Show == nil {
		writeError(w, http.StatusBadRequest, "invalid_bulk")
		return
	}
	matched, changed, err := h.IPTV.ShowGroupInApps(r.Context(), id, *body.Show, body.DryRun)
	if !h.channelGroupError(w, r, err) {
		writeJSON(w, http.StatusOK, map[string]int{"matched": matched, "changed": changed})
	}
}
