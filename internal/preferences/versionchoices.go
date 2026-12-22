package preferences

import (
	"context"

	"github.com/moodiness/polyfin/internal/accounts"
)

// VersionChoices returns the version chosen for each movie or episode.
// A nil map means the user has not opted in. Read both in one snapshot.
func (s *Store) VersionChoices(ctx context.Context, user accounts.ID) (map[accounts.ID]accounts.ID, error) {
	rows, err := s.db.Query(ctx, `SELECT c.item_id, c.version_id
		FROM version_choice_users u LEFT JOIN version_choices c USING (user_id)
		WHERE u.user_id = $1`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var choices map[accounts.ID]accounts.ID
	for rows.Next() {
		var item, version *accounts.ID
		if err := rows.Scan(&item, &version); err != nil {
			return nil, err
		}
		if choices == nil {
			choices = make(map[accounts.ID]accounts.ID)
		}
		if item != nil {
			choices[*item] = *version
		}
	}
	return choices, rows.Err()
}

const forgetVersions = "DELETE FROM version_choice_users WHERE user_id = $1"

// SetRememberVersions enables personal version ordering or forgets it.
func (s *Store) SetRememberVersions(ctx context.Context, user accounts.ID, enabled bool) error {
	query := forgetVersions
	if enabled {
		query = "INSERT INTO version_choice_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING"
	}
	_, err := s.db.Exec(ctx, query, user)
	return err
}

// PutVersionChoice cannot turn the setting on, even if a report arrives
// after the user disabled it.
func (s *Store) PutVersionChoice(ctx context.Context, user, item, version accounts.ID) error {
	_, err := s.db.Exec(ctx, `INSERT INTO version_choices (user_id, item_id, version_id)
		SELECT user_id, $2, $3 FROM version_choice_users WHERE user_id = $1
		ON CONFLICT (user_id, item_id) DO UPDATE SET version_id = excluded.version_id
		WHERE version_choices.version_id <> excluded.version_id`, user, item, version)
	return err
}
