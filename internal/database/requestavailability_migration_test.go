package database

import "testing"

func TestRequestAvailabilityMigrationPreservesManualRequests(t *testing.T) {
	t.Parallel()
	pool, migrations := migratedUpTo(t, "request_availability")
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `WITH u AS (INSERT INTO users(name,password_hash) VALUES ('Test','x') RETURNING id)
 INSERT INTO content_requests (user_id,kind,title,year,details,status,reply)
 SELECT id,'movie','Bay',2019,'Special edition','approved','Soon' FROM u`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var kept bool
	if err := pool.QueryRow(ctx, `SELECT details='Special edition' AND status='approved' AND reply='Soon'
 AND criteria IS NULL AND availability IS NULL AND checked_at IS NULL FROM content_requests`).Scan(&kept); err != nil || !kept {
		t.Fatalf("manual request: %v %v", kept, err)
	}
}
