package accounts

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidRequest = errors.New("invalid content request")
	ErrOpenRequest    = errors.New("already requested")
	ErrRequestLimit   = errors.New("too many requests today")
	ErrRequestChanged = errors.New("content request no longer open in this state")
)

// RequestTitle is a movie or series someone wants. Details may specify
// episodes, language or quality, including for titles outside the catalog.
type RequestTitle struct {
	Kind    string        `json:"kind"`
	Title   string        `json:"title"`
	Year    int           `json:"year"`
	Details string        `json:"details"`
	Match   *RequestMatch `json:"match,omitempty"`
}

type ContentRequest struct {
	RequestTitle
	ID        string        `json:"id"`
	Requester string        `json:"requester,omitempty"`
	Status    string        `json:"status"`
	Reply     string        `json:"reply"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
	Check     *RequestCheck `json:"check,omitempty"`
	CheckedAt *time.Time    `json:"checkedAt,omitempty"`
}

func validRequestText(text string, limit int) bool {
	return utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	})
}

// RequestContent serializes the daily limit per account. The group policy
// and membership are read together, at submission rather than at sign-in.
func (s *Store) RequestContent(ctx context.Context, user ID, title RequestTitle) (ContentRequest, error) {
	if title.Match != nil {
		return ContentRequest{}, ErrInvalidRequest
	}
	return s.saveRequest(ctx, user, title, nil)
}

func (s *Store) saveRequest(ctx context.Context, user ID, title RequestTitle, check *RequestCheck) (ContentRequest, error) {
	title.Title = strings.Join(strings.Fields(title.Title), " ")
	title.Details = strings.TrimSpace(strings.ReplaceAll(title.Details, "\r\n", "\n"))
	if (title.Kind != "movie" && title.Kind != "series") || title.Title == "" || !validRequestText(title.Title, 200) ||
		!validRequestText(title.Details, 500) || title.Year != 0 && (title.Year < 1870 || title.Year > 2200) {
		return ContentRequest{}, ErrInvalidRequest
	}
	request := ContentRequest{RequestTitle: title, Check: check}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", user); err != nil {
			return err
		}
		var limited bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM content_requests WHERE user_id=$1
            AND created_at >= now()-interval '24 hours' OFFSET 19)`, user).Scan(&limited); err != nil {
			return err
		}
		if limited {
			return ErrRequestLimit
		}
		var id ID
		err := tx.QueryRow(ctx, `INSERT INTO content_requests (user_id, kind, title, year, details, status, criteria, availability, checked_at)
            SELECT u.id, $2, $3, $4, $5, CASE WHEN $7::jsonb->>'state'='available' THEN 'fulfilled'
                WHEN g.auto_approve_requests THEN 'approved' ELSE 'pending' END,
                $6::jsonb, $7::jsonb, CASE WHEN $6::jsonb IS NOT NULL THEN now() END
            FROM users u LEFT JOIN user_groups g ON u.group_id=g.id WHERE u.id=$1
            ON CONFLICT DO NOTHING RETURNING id,status,created_at,updated_at,checked_at`, user, title.Kind, title.Title, title.Year, title.Details, title.Match, check).
			Scan(&id, &request.Status, &request.CreatedAt, &request.UpdatedAt, &request.CheckedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrOpenRequest
		}
		request.ID = id.String()
		return err
	})
	return request, err
}

const RequestPageSize = 25

// ContentRequests only names requesters in the administrators' queue.
// A missing owner selects that queue, never a zero-valued account ID.
func (s *Store) ContentRequests(ctx context.Context, owner *ID, closed bool, offset int) ([]ContentRequest, bool, error) {
	query := `SELECT r.id, r.kind, r.title, r.year, r.details, r.status, r.reply, r.created_at, r.updated_at, r.criteria, r.availability, r.checked_at, `
	args := []any{RequestPageSize + 1, offset}
	if owner == nil {
		query += `u.name FROM content_requests r JOIN users u ON u.id=r.user_id WHERE `
	} else {
		query += `'' FROM content_requests r WHERE r.user_id=$3 AND `
		args = append(args, *owner)
	}
	if closed {
		query += `r.status NOT IN ('pending','approved') `
	} else {
		query += `r.status IN ('pending','approved') `
	}
	rows, err := s.db.Query(ctx, query+"ORDER BY r.created_at DESC,r.id LIMIT $1 OFFSET $2", args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := make([]ContentRequest, 0, RequestPageSize)
	for rows.Next() {
		if len(items) == RequestPageSize {
			return items, true, nil
		}
		var id ID
		var item ContentRequest
		if err := rows.Scan(&id, &item.Kind, &item.Title, &item.Year, &item.Details, &item.Status, &item.Reply, &item.CreatedAt, &item.UpdatedAt,
			&item.Match, &item.Check, &item.CheckedAt, &item.Requester); err != nil {
			return nil, false, err
		}
		item.ID = id.String()
		items = append(items, item)
	}
	return items, false, rows.Err()
}

// ReviewRequest compares the state the administrator saw in the same
// statement as the change. A second reviewer cannot overwrite a decision.
func (s *Store) ReviewRequest(ctx context.Context, id ID, from, to, reply string) error {
	reply = strings.TrimSpace(strings.ReplaceAll(reply, "\r\n", "\n"))
	allowed := from == "pending" && to == "approved" ||
		(from == "pending" || from == "approved") && (to == "declined" || to == "fulfilled")
	if !allowed || !validRequestText(reply, 500) {
		return ErrInvalidRequest
	}
	result, err := s.db.Exec(ctx, `UPDATE content_requests SET status=$3, reply=$4, updated_at=now()
		WHERE id=$1 AND status=$2 AND ($3 <> 'fulfilled' OR criteria IS NULL)`, id, from, to, reply)
	if err == nil && result.RowsAffected() == 0 {
		return ErrRequestChanged
	}
	return err
}

// CancelRequest retains any reply. Other people's requests and nonexistent
// ones have the same answer.
func (s *Store) CancelRequest(ctx context.Context, user, id ID) error {
	result, err := s.db.Exec(ctx, `UPDATE content_requests SET status='cancelled', updated_at=now()
        WHERE user_id=$1 AND id=$2 AND status IN ('pending','approved')`, user, id)
	if err == nil && result.RowsAffected() == 0 {
		return ErrRequestChanged
	}
	return err
}

type RequestGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Automatic bool   `json:"automatic"`
}

func (s *Store) RequestGroups(ctx context.Context) ([]RequestGroup, error) {
	rows, err := s.db.Query(ctx, `SELECT replace(id::text,'-',''),name,auto_approve_requests FROM user_groups ORDER BY lower(name),id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RequestGroup])
}

func (s *Store) SetRequestGroup(ctx context.Context, id ID, automatic bool) error {
	result, err := s.db.Exec(ctx, `UPDATE user_groups SET auto_approve_requests=$2 WHERE id=$1`, id, automatic)
	if err == nil && result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}
