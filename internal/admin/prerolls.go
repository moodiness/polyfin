package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/prerolls"
)

// PrerollTitles tells what the pre-roll rules know of a movie or episode a
// user sees (see library.Service.IntroTitle).
type PrerollTitles interface {
	IntroTitle(ctx context.Context, user accounts.User, id accounts.ID) (prerolls.Title, bool, error)
}

// ClipFiles forgets what playback learned of the file of a clip deleted
// (see playback.Service.ForgetFile).
type ClipFiles interface {
	ForgetFile(id accounts.ID)
}

func (h *handler) prerollRoutes(mux *http.ServeMux) {
	mux.Handle("GET /admin/api/account/prerolls", h.signedIn(h.ownPrerolls))
	mux.Handle("PUT /admin/api/account/prerolls", h.signedIn(h.setOwnPrerolls))
	if h.Prerolls == nil {
		return
	}
	mux.Handle("GET /admin/api/prerolls", h.administrator(h.prerolls))
	mux.Handle("POST /admin/api/prerolls/clips", h.administrator(h.addClip))
	mux.Handle("PATCH /admin/api/prerolls/clips/{id}", h.administrator(h.renameClip))
	mux.Handle("DELETE /admin/api/prerolls/clips/{id}", h.administrator(h.deleteClip))
	mux.Handle("POST /admin/api/prerolls/rules", h.administrator(h.createPrerollRule))
	mux.Handle("PUT /admin/api/prerolls/rules/{id}", h.administrator(h.updatePrerollRule))
	mux.Handle("DELETE /admin/api/prerolls/rules/{id}", h.administrator(h.deletePrerollRule))
	mux.Handle("PUT /admin/api/prerolls/order", h.administrator(h.orderPrerollRules))
	mux.Handle("POST /admin/api/prerolls/test", h.administrator(h.testPrerolls))
}

// clipJSON is a clip as the admin app lists it, with how many rules play
// it. Runtime is in seconds.
type clipJSON struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Runtime float64   `json:"runtime"`
	AddedAt time.Time `json:"addedAt"`
	Missing bool      `json:"missing"`
	Rules   int       `json:"rules"`
}

func newClipJSON(clip prerolls.Clip, rules []prerolls.Rule) clipJSON {
	used := 0
	for _, rule := range rules {
		if slices.Contains(rule.Clips, clip.ID) {
			used++
		}
	}
	return clipJSON{ID: clip.ID.String(), Name: clip.Name, Size: clip.Size, Runtime: clip.Runtime.Seconds(), AddedAt: clip.AddedAt,
		Missing: clip.Missing, Rules: used}
}

// ruleJSON is a rule as the admin app shows and saves it. From and To are
// days of every year, "MM-DD", both null for all year.
type ruleJSON struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Enabled    bool     `json:"enabled"`
	Before     string   `json:"before"`
	Genres     []string `json:"genres"`
	Ratings    []string `json:"ratings"`
	From       *string  `json:"from"`
	To         *string  `json:"to"`
	Users      []string `json:"users"`
	Groups     []string `json:"groups"`
	Clips      []string `json:"clips"`
	PerPlay    int      `json:"perPlay"`
	Shuffle    bool     `json:"shuffle"`
	EveryHours int      `json:"everyHours"`
}

func dayString(day int) *string {
	if day == 0 {
		return nil
	}
	return new(fmt.Sprintf("%02d-%02d", day/100, day%100))
}

func newRuleJSON(rule prerolls.Rule) ruleJSON {
	return ruleJSON{ID: rule.ID.String(), Name: rule.Name, Enabled: rule.Enabled, Before: rule.Before, Genres: rule.Genres, Ratings: rule.Ratings,
		From: dayString(rule.From), To: dayString(rule.To), Users: idStrings(rule.Users), Groups: idStrings(rule.Groups), Clips: idStrings(rule.Clips),
		PerPlay: rule.PerPlay, Shuffle: rule.Shuffle, EveryHours: rule.EveryHours}
}

// parseDay reads "MM-DD" as month * 100 + day, 0 for none; false for
// another text.
func parseDay(text *string) (int, bool) {
	if text == nil || *text == "" {
		return 0, true
	}
	var month, day int
	if n, err := fmt.Sscanf(*text, "%02d-%02d", &month, &day); err != nil || n != 2 || len(*text) != 5 {
		return 0, false
	}
	return month*100 + day, true
}

func parseIDs(strs []string) ([]accounts.ID, bool) {
	ids := make([]accounts.ID, 0, len(strs))
	for _, s := range strs {
		id, err := accounts.ParseID(s)
		if err != nil {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

// rule reads a rule the admin app sends; the store checks the rest. The
// users and groups it names must exist.
func (h *handler) readPrerollRule(w http.ResponseWriter, r *http.Request) (prerolls.Rule, bool) {
	var body ruleJSON
	if !decode(w, r, &body) {
		return prerolls.Rule{}, false
	}
	rule := prerolls.Rule{Name: body.Name, Enabled: body.Enabled, Before: body.Before, Genres: body.Genres, Ratings: body.Ratings,
		PerPlay: body.PerPlay, Shuffle: body.Shuffle, EveryHours: body.EveryHours}
	if rule.Genres == nil {
		rule.Genres = []string{}
	}
	if rule.Ratings == nil {
		rule.Ratings = []string{}
	}
	var ok, okTo bool
	rule.From, ok = parseDay(body.From)
	rule.To, okTo = parseDay(body.To)
	if !ok || !okTo {
		writeError(w, http.StatusBadRequest, "invalid_days")
		return prerolls.Rule{}, false
	}
	if rule.Clips, ok = parseIDs(body.Clips); !ok {
		writeError(w, http.StatusBadRequest, "invalid_clips")
		return prerolls.Rule{}, false
	}
	rule.Users, ok = parseIDs(body.Users)
	if rule.Groups, okTo = parseIDs(body.Groups); !ok || !okTo {
		writeError(w, http.StatusBadRequest, "invalid_audience")
		return prerolls.Rule{}, false
	}
	known, err := h.audienceExists(r.Context(), rule.Users, rule.Groups)
	if err != nil {
		h.internalError(w, r, err)
		return prerolls.Rule{}, false
	}
	if !known {
		writeError(w, http.StatusBadRequest, "invalid_audience")
		return prerolls.Rule{}, false
	}
	return rule, true
}

// audienceExists reports whether users and groups are all of the server.
func (h *handler) audienceExists(ctx context.Context, users, groups []accounts.ID) (bool, error) {
	if len(users) > 0 {
		all, err := h.Accounts.Users(ctx)
		if err != nil {
			return false, err
		}
		for _, id := range users {
			if !slices.ContainsFunc(all, func(u accounts.User) bool { return u.ID == id }) {
				return false, nil
			}
		}
	}
	if len(groups) > 0 {
		all, err := h.Accounts.Groups(ctx)
		if err != nil {
			return false, err
		}
		for _, id := range groups {
			if !slices.ContainsFunc(all, func(g accounts.Group) bool { return g.ID == id }) {
				return false, nil
			}
		}
	}
	return true, nil
}

// prerollsJSON is everything the pre-rolls page shows: the clips, the
// rules in order, and the bounds of an upload.
type prerollsJSON struct {
	Clips        []clipJSON `json:"clips"`
	Rules        []ruleJSON `json:"rules"`
	MaxClipBytes int64      `json:"maxClipBytes"`
	Extensions   []string   `json:"extensions"`
}

func (h *handler) prerolls(w http.ResponseWriter, r *http.Request) {
	clips, err := h.Prerolls.Clips(r.Context())
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	rules, err := h.Prerolls.Rules(r.Context())
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	body := prerollsJSON{Clips: make([]clipJSON, 0, len(clips)), Rules: make([]ruleJSON, 0, len(rules)), MaxClipBytes: prerolls.MaxClipBytes,
		Extensions: prerolls.Extensions}
	for _, clip := range clips {
		body.Clips = append(body.Clips, newClipJSON(clip, rules))
	}
	for _, rule := range rules {
		body.Rules = append(body.Rules, newRuleJSON(rule))
	}
	writeJSON(w, http.StatusOK, body)
}

// prerollError answers the errors of the store that are the request's;
// false for another, which the caller answers.
func prerollError(w http.ResponseWriter, err error) bool {
	var invalid prerolls.InvalidError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, invalid.Code)
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "too_large")
	case errors.Is(err, prerolls.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, prerolls.ErrNotVideo):
		writeError(w, http.StatusBadRequest, "not_a_video")
	case errors.Is(err, prerolls.ErrUnsupportedFile):
		writeError(w, http.StatusBadRequest, "unsupported_file")
	case errors.Is(err, prerolls.ErrTooManyClips):
		writeError(w, http.StatusConflict, "too_many_clips")
	case errors.Is(err, prerolls.ErrTooManyRules):
		writeError(w, http.StatusConflict, "too_many_rules")
	case errors.Is(err, prerolls.ErrInvalidOrder):
		writeError(w, http.StatusBadRequest, "invalid_order")
	default:
		return false
	}
	return true
}

// addClip keeps the video the request's body holds as a clip, named by
// the name query parameter, else after its file, which filename names.
// The upload is MaxClipBytes at most: one whose length says more is
// refused before it is read.
func (h *handler) addClip(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > prerolls.MaxClipBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	}
	query := r.URL.Query()
	clip, err := h.Prerolls.AddClip(r.Context(), query.Get("name"), query.Get("filename"), http.MaxBytesReader(w, r.Body, prerolls.MaxClipBytes))
	if prerollError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.Activity.PrerollClipAdded(r.Context(), sessionFrom(r.Context()).User.Name, clip.Name)
	writeJSON(w, http.StatusCreated, newClipJSON(clip, nil))
}

func (h *handler) renameClip(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	before, _, err := h.Prerolls.Clip(r.Context(), id)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	clip, err := h.Prerolls.RenameClip(r.Context(), id, body.Name)
	if prerollError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	rules, err := h.Prerolls.Rules(r.Context())
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if before.Name != clip.Name {
		h.Activity.PrerollClipRenamed(r.Context(), sessionFrom(r.Context()).User.Name, before.Name, clip.Name)
	}
	writeJSON(w, http.StatusOK, newClipJSON(clip, rules))
}

// deleteClip deletes a clip and its file; playback forgets what it
// learned of the file.
func (h *handler) deleteClip(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	clip, _, err := h.Prerolls.Clip(r.Context(), id)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	err = h.Prerolls.DeleteClip(r.Context(), id)
	if prerollError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if h.ClipFiles != nil {
		h.ClipFiles.ForgetFile(id)
	}
	h.Activity.PrerollClipDeleted(r.Context(), sessionFrom(r.Context()).User.Name, clip.Name)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) createPrerollRule(w http.ResponseWriter, r *http.Request) {
	rule, ok := h.readPrerollRule(w, r)
	if !ok {
		return
	}
	rule, err := h.Prerolls.CreateRule(r.Context(), rule)
	h.answerPrerollRule(w, r, http.StatusCreated, rule, err)
}

func (h *handler) updatePrerollRule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rule, ok := h.readPrerollRule(w, r)
	if !ok {
		return
	}
	rule.ID = id
	rule, err := h.Prerolls.UpdateRule(r.Context(), rule)
	h.answerPrerollRule(w, r, http.StatusOK, rule, err)
}

func (h *handler) answerPrerollRule(w http.ResponseWriter, r *http.Request, status int, rule prerolls.Rule, err error) {
	if prerollError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.Activity.PrerollRuleSaved(r.Context(), sessionFrom(r.Context()).User.Name, rule.Name, status == http.StatusCreated)
	writeJSON(w, status, newRuleJSON(rule))
}

func (h *handler) deletePrerollRule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rules, err := h.Prerolls.Rules(r.Context())
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	var name string
	if at := slices.IndexFunc(rules, func(rule prerolls.Rule) bool { return rule.ID == id }); at >= 0 {
		name = rules[at].Name
	}
	err = h.Prerolls.DeleteRule(r.Context(), id)
	if prerollError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.Activity.PrerollRuleDeleted(r.Context(), sessionFrom(r.Context()).User.Name, name)
	w.WriteHeader(http.StatusNoContent)
}

// orderPrerollRules puts the rules in the order the body names them, each
// once: the first that plays for a play gives its clips.
func (h *handler) orderPrerollRules(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rules []string `json:"rules"`
	}
	if !decode(w, r, &body) {
		return
	}
	ids, ok := parseIDs(body.Rules)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_order")
		return
	}
	err := h.Prerolls.OrderRules(r.Context(), ids)
	if prerollError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.Activity.PrerollRulesOrdered(r.Context(), sessionFrom(r.Context()).User.Name)
	w.WriteHeader(http.StatusNoContent)
}

// prerollTestJSON is what the test panel shows of a play: the title as
// the rules see it, whether the user turned pre-rolls off, the rule that
// plays and its clips, and each rule's verdict, in order.
type prerollTestJSON struct {
	Title struct {
		Kind   string   `json:"kind"`
		Genres []string `json:"genres"`
		Rating string   `json:"rating"`
	} `json:"title"`
	OptedOut bool          `json:"optedOut"`
	Rule     *string       `json:"rule"`
	Clips    []clipJSON    `json:"clips"`
	Verdicts []verdictJSON `json:"verdicts"`
}

type verdictJSON struct {
	Rule    string     `json:"rule"`
	Reasons []string   `json:"reasons"`
	NextAt  *time.Time `json:"nextAt"`
}

// testPrerolls tells which clips would play before a movie or an episode
// for a user, the administrator asking when user is empty, on date
// ("YYYY-MM-DD", today when empty), changing nothing: the clips in turn
// stay as they are, and a rule waiting for the user still waits.
func (h *handler) testPrerolls(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Item string `json:"item"`
		User string `json:"user"`
		Date string `json:"date"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := accounts.ParseID(body.Item)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	at := h.now()
	if body.Date != "" {
		day, err := time.ParseInLocation(time.DateOnly, body.Date, at.Location())
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date")
			return
		}
		at = time.Date(day.Year(), day.Month(), day.Day(), at.Hour(), at.Minute(), at.Second(), 0, at.Location())
	}
	user := sessionFrom(r.Context()).User
	if body.User != "" {
		id, err := accounts.ParseID(body.User)
		if err == nil {
			user, err = h.Accounts.User(r.Context(), id)
		}
		if errors.Is(err, accounts.ErrNotFound) || errors.Is(err, accounts.ErrInvalidID) {
			writeError(w, http.StatusNotFound, "user_not_found")
			return
		}
		if err != nil {
			h.internalError(w, r, err)
			return
		}
	}
	title, known, err := h.PrerollTitles.IntroTitle(r.Context(), user, item)
	switch {
	case errors.Is(err, library.ErrNotFound) || err == nil && !known:
		writeError(w, http.StatusNotFound, "not_found")
		return
	case err != nil:
		h.internalError(w, r, err)
		return
	}
	choice, err := h.Prerolls.Test(r.Context(), user, title, at)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	var answer prerollTestJSON
	answer.Title.Kind, answer.Title.Genres, answer.Title.Rating = "movie", title.Genres, title.Rating
	if title.Episode {
		answer.Title.Kind = "episode"
	}
	if answer.Title.Genres == nil {
		answer.Title.Genres = []string{}
	}
	answer.OptedOut = choice.OptedOut
	if choice.Rule != nil {
		answer.Rule = new(choice.Rule.String())
	}
	answer.Clips = make([]clipJSON, 0, len(choice.Clips))
	for _, clip := range choice.Clips {
		answer.Clips = append(answer.Clips, newClipJSON(clip, nil))
	}
	answer.Verdicts = make([]verdictJSON, 0, len(choice.Verdicts))
	for _, verdict := range choice.Verdicts {
		reasons := verdict.Reasons
		if reasons == nil {
			reasons = []string{}
		}
		answer.Verdicts = append(answer.Verdicts, verdictJSON{Rule: verdict.Rule.String(), Reasons: reasons, NextAt: verdict.NextAt})
	}
	writeJSON(w, http.StatusOK, answer)
}

// ownPrerollsJSON is the caller's choice for pre-rolls (see
// accounts.User.PrerollsOff), and whether the server lets them choose.
type ownPrerollsJSON struct {
	Off      bool `json:"off"`
	Optional bool `json:"optional"`
}

func (h *handler) newOwnPrerollsJSON(user accounts.User) ownPrerollsJSON {
	return ownPrerollsJSON{Off: user.PrerollsOff, Optional: h.Accounts.Settings().PrerollsOptional}
}

// ownPrerolls answers the caller's choice for pre-rolls.
func (h *handler) ownPrerolls(w http.ResponseWriter, r *http.Request) {
	user, err := h.Accounts.User(r.Context(), sessionFrom(r.Context()).User.ID)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.newOwnPrerollsJSON(user))
}

// setOwnPrerolls turns pre-rolls off or on for the caller, while the
// server lets users choose.
func (h *handler) setOwnPrerolls(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Off *bool `json:"off"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Off == nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if !h.Accounts.Settings().PrerollsOptional {
		writeError(w, http.StatusForbidden, "prerolls_required")
		return
	}
	session := sessionFrom(r.Context())
	user, err := h.Accounts.UpdateUser(r.Context(), session.User.ID, accounts.UserChanges{PrerollsOff: body.Off}, session.TokenHash)
	if accountError(w, err) {
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.newOwnPrerollsJSON(user))
}
