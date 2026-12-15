-- The items kept unconfined while they name a source that may reach public
-- addresses only, a member's own or one not on the local network, as a
-- title looked up by its identifier kept the poster of a member's own
-- addon before it took the confinement of the addon that described it.
-- They are confined, as their source's rule tells (see the library's
-- Reconfine); confinement is set only, and the items that name no source
-- stay as they are.
WITH confined AS (SELECT (SELECT jsonb_agg(get_byte(uuid_send(a.id), n) ORDER BY n) FROM generate_series(0, 15) AS n) AS addon
    FROM addons a
    WHERE (a.owner_id IS NOT NULL AND NOT coalesce((SELECT owner.is_administrator FROM users owner WHERE owner.id = a.owner_id), false))
        OR a.network IS DISTINCT FROM 'local')
UPDATE items i SET data = i.data || '{"confined": true}'
FROM confined
WHERE i.data->'addon' = confined.addon AND NOT coalesce((i.data->>'confined')::boolean, false);
