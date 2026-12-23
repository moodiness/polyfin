package database

import "testing"

func TestSeriesGroupsMigrationPreservesExactChoicesWithoutOptingIn(t *testing.T) {
	t.Parallel()
	pool, migrations := migratedUpTo(t, "series_version_groups")
	ctx := t.Context()
	var version string
	if err := pool.QueryRow(ctx, `WITH viewer AS (
		INSERT INTO users (name, password_hash) VALUES ('kim', 'x') RETURNING id
	), enabled AS (
		INSERT INTO version_choice_users (user_id) SELECT id FROM viewer RETURNING user_id
	) INSERT INTO version_choices (user_id, item_id, version_id)
		SELECT user_id, gen_random_uuid(), gen_random_uuid() FROM enabled RETURNING version_id`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var kept bool
	if err := pool.QueryRow(ctx, `SELECT version_id = $1 AND NOT series_groups AND series_id IS NULL AND group_id IS NULL
		FROM version_choice_users JOIN version_choices USING (user_id)`, version).Scan(&kept); err != nil || !kept {
		t.Fatalf("existing choice preserved with groups off: %v, %v", kept, err)
	}
}
