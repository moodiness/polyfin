-- The programmes of Replay kept before their guide's confinement was kept
-- with them: those whose thumbnail a guide gives that may name public
-- addresses only, as its catalog's addon is a member's own or is not on the
-- local network, are reached that way from now on.
UPDATE items i SET data = i.data || '{"guideConfined": true}'
FROM (SELECT DISTINCT p.icon FROM live_guide_programmes p
        JOIN live_guides g ON g.id = p.guide_id
        JOIN addons a ON a.id = g.addon_id
    WHERE p.icon <> ''
        AND ((a.owner_id IS NOT NULL AND NOT coalesce((SELECT owner.is_administrator FROM users owner WHERE owner.id = a.owner_id), false))
            OR a.network IS DISTINCT FROM 'local')) confined
WHERE i.kind = 'replay' AND i.data->'video'->>'thumbnail' = confined.icon;
