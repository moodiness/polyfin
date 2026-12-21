package database

import "testing"

// Existing groups must opt in to automatic approval. Upgrading keeps
// each user's group and the server's chosen order of versions.
func TestContentRequestsMigrationKeepsGroupsOnManualReview(t *testing.T) {
	t.Parallel()
	pool, migrations := migratedUpTo(t, "content_requests")
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		UPDATE settings SET version_order = '{reliability,language}';
		WITH g AS (INSERT INTO user_groups (name) VALUES ('Family') RETURNING id)
		INSERT INTO users (name, password_hash, group_id) SELECT 'Alex', 'x', id FROM g`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var automatic, keptOrder bool
	if err := pool.QueryRow(ctx, `
		SELECT g.auto_approve_requests, s.version_order = '{reliability,language}'
		FROM users u JOIN user_groups g ON u.group_id = g.id CROSS JOIN settings s
		WHERE u.name = 'Alex' AND g.name = 'Family'`).Scan(&automatic, &keptOrder); err != nil {
		t.Fatal(err)
	}
	if automatic || !keptOrder {
		t.Fatalf("after upgrade: automatic approval %v, version order kept %v", automatic, keptOrder)
	}
}
