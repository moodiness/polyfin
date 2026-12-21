package accounts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/localization"
)

// A series request names a fixed, inclusive episode range. The last episode
// in a partial catalog is not necessarily the end of the season.
type RequestMatch struct {
	ItemID string `json:"itemId"`
	// Either language may be left open. Audio also accepts "original"
	// and the regional dubs in localization.AudioVariants.
	AudioLanguage    string `json:"audioLanguage,omitempty"`
	SubtitleLanguage string `json:"subtitleLanguage,omitempty"`
	MinHeight        int    `json:"minHeight,omitempty"`
	HDR              bool   `json:"hdr,omitempty"`
	Season           int    `json:"season,omitempty"`
	First            int    `json:"first,omitempty"`
	Last             int    `json:"last,omitempty"`
}

const (
	RequestAvailable = "available"
	RequestMissing   = "missing"
	RequestUnknown   = "unknown"
	// Bound both the cost of one submission and the work per user per pass.
	requestBudget = 32
)

type RequestCheck struct {
	State string `json:"state"`
	// Episodes still waiting, including those with incomplete answers.
	Waiting []int `json:"waiting,omitempty"`
}

func (m RequestMatch) valid() bool {
	id, err := ParseID(m.ItemID)
	if err != nil || id == (ID{}) || id.String() != m.ItemID || m.MinHeight != 0 && m.MinHeight != 1080 && m.MinHeight != 2160 {
		return false
	}
	validLanguage := func(code string) bool {
		return code == "" || len(code) <= 3 && localization.KnownLanguage(code) && FilterLanguage(code)
	}
	if !validLanguage(m.SubtitleLanguage) || !validLanguage(m.AudioLanguage) && m.AudioLanguage != "original" && !localization.AudioVariantOffered(m.AudioLanguage) {
		return false
	}
	if m.First == 0 {
		return m.Season == 0 && m.Last == 0
	}
	return m.Season >= 0 && m.Season <= 9999 && m.First > 0 && m.Last >= m.First && m.Last <= 99999 && m.Last-m.First < requestBudget
}

// Summary uses only the validated criteria, never a user's private note.
func (m RequestMatch) Summary(locale string) string {
	var parts []string
	if m.First != 0 {
		episode := fmt.Sprintf("S%02dE%02d", m.Season, m.First)
		if m.Last != m.First {
			episode += fmt.Sprintf("–E%02d", m.Last)
		}
		parts = append(parts, episode)
	}
	name := func(code string) string {
		return cmp.Or(display.Tags(language.Make(locale)).Name(language.Make(code)), code)
	}
	if m.AudioLanguage == "original" {
		parts = append(parts, i18n.Text{"Original audio", "Version originale", "Originalton", "Audio original", "Audio originale", "Áudio original"}.In(locale))
	} else if m.AudioLanguage != "" {
		audio := i18n.Text{"Audio in %s", "Audio en %s", "Audio auf %s", "Audio en %s", "Audio in %s", "Áudio em %s"}
		parts = append(parts, fmt.Sprintf(audio.In(locale), name(m.AudioLanguage)))
	}
	if m.SubtitleLanguage != "" {
		subs := i18n.Text{"Subtitles in %s", "Sous-titres en %s", "Untertitel auf %s", "Subtítulos en %s", "Sottotitoli in %s", "Legendas em %s"}
		parts = append(parts, fmt.Sprintf(subs.In(locale), name(m.SubtitleLanguage)))
	}
	switch m.MinHeight {
	case 1080:
		parts = append(parts, "1080p+")
	case 2160:
		parts = append(parts, "4K")
	}
	if m.HDR {
		parts = append(parts, "HDR")
	}
	return strings.Join(parts, " · ")
}

// RequestFinder derives the name and year from the user's catalog and
// checks all the requested episodes without opening a stream.
type RequestFinder func(context.Context, User, RequestMatch) (RequestTitle, RequestCheck, error)

// RequestFromCatalog checks the quota and duplicates before contacting any
// source. saveRequest checks both atomically again after the network calls.
func (s *Store) RequestFromCatalog(ctx context.Context, user User, match RequestMatch, find RequestFinder) (ContentRequest, error) {
	if find == nil || !match.valid() || user.Refused(s.now()) {
		return ContentRequest{}, ErrInvalidRequest
	}
	// Different ISO codes for the same language must share a duplicate
	// key. Keep regional dubs distinct from the language as a whole.
	if localization.KnownLanguage(match.AudioLanguage) {
		match.AudioLanguage = localization.LanguageTag(match.AudioLanguage)
	}
	if match.SubtitleLanguage != "" {
		match.SubtitleLanguage = localization.LanguageTag(match.SubtitleLanguage)
	}
	var limited, duplicate bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM content_requests WHERE user_id=$1 AND created_at>=now()-interval '24 hours' OFFSET 19),
 EXISTS (SELECT FROM content_requests WHERE user_id=$1 AND criteria=$2 AND status IN ('pending','approved'))`, user.ID, match).Scan(&limited, &duplicate)
	if err != nil {
		return ContentRequest{}, err
	}
	if limited {
		return ContentRequest{}, ErrRequestLimit
	}
	if duplicate {
		return ContentRequest{}, ErrOpenRequest
	}
	title, check, err := find(ctx, user, match)
	if err != nil {
		return ContentRequest{}, err
	}
	title.Match = &match
	return s.saveRequest(ctx, user.ID, title, &check)
}

// CheckRequests shares the watchlist schedule, including its off switch.
// Never hold a connection during provider calls. The comparison on checked_at
// gives only one checker the right to notify, even if a run overlaps a manual
// decision or another check.
func (s *Store) CheckRequests(ctx context.Context, user User, before time.Time, find RequestFinder, tell func(context.Context, User, RequestMatch)) error {
	if user.Refused(s.now()) || find == nil {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT id,criteria,checked_at FROM content_requests
 WHERE user_id=$1 AND criteria IS NOT NULL AND status IN ('pending','approved') AND checked_at<$2
 ORDER BY checked_at,id LIMIT $3`, user.ID, before, requestBudget)
	if err != nil {
		return err
	}
	type dueRequest struct {
		ID      ID
		Match   RequestMatch
		Checked time.Time
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[dueRequest])
	if err != nil {
		return err
	}
	budget := requestBudget
	var problems []error
	for _, row := range due {
		m := row.Match
		if !m.valid() {
			continue
		}
		budget -= m.Last - m.First + 1
		if budget < 0 {
			break
		}
		_, check, err := find(ctx, user, m)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// A hidden or removed title must never be reported available.
			if !errors.Is(err, ErrInvalidRequest) {
				problems = append(problems, err)
			}
			check = RequestCheck{State: RequestUnknown}
		}
		ready := check.State == RequestAvailable
		result, err := s.db.Exec(ctx, `UPDATE content_requests SET availability=$4, checked_at=now(),
    status=CASE WHEN $5 THEN 'fulfilled' ELSE status END,
    updated_at=CASE WHEN $5 THEN now() ELSE updated_at END
    WHERE id=$1 AND user_id=$2 AND checked_at=$3 AND status IN ('pending','approved')`, row.ID, user.ID, row.Checked, check, ready)
		if err != nil {
			return err
		}
		if ready && result.RowsAffected() == 1 && tell != nil {
			tell(ctx, user, m)
		}
	}
	return errors.Join(problems...)
}
