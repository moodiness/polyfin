package database

import "testing"

func TestListedGuideMappingsPreserveExistingChoices(t *testing.T) {
	t.Parallel()
	pool, migrations := migratedUpTo(t, "listed_guide_mappings")
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `WITH a AS (
		INSERT INTO addons (manifest_url, manifest, position)
		VALUES ('https://tv.example/manifest.json', '{}', 1) RETURNING id
	), l AS (
		INSERT INTO libraries (addon_id, catalog_type, catalog_id, position)
		SELECT id, 'tv', 'live', 1 FROM a RETURNING addon_id
	), g AS (
		INSERT INTO live_guides (addon_id, catalog_type, catalog_id, position, url)
		SELECT addon_id, 'tv', 'live', 1, 'https://tv.example/guide.xml' FROM l RETURNING id, addon_id
	)
	INSERT INTO live_guide_maps (addon_id, catalog_type, catalog_id, channel_id, guide_id, xmltv_id, manual)
	SELECT addon_id, 'tv', 'live', gen_random_uuid(), CASE WHEN x IS NOT NULL THEN id END, x, manual
	FROM g CROSS JOIN (VALUES ('one', false), ('two', true), (NULL, true)) choices(x, manual)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var kept bool
	if err := pool.QueryRow(ctx, `SELECT count(*) = 3 AND bool_and(listed)
		AND bool_or(NOT manual AND xmltv_id = 'one') AND bool_or(manual AND xmltv_id = 'two')
		AND bool_or(manual AND guide_id IS NULL) FROM live_guide_maps`).Scan(&kept); err != nil || !kept {
		t.Fatalf("existing mappings: %v, %v", kept, err)
	}
}
