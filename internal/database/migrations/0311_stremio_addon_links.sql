-- An addon for Stremio and Nuvio apps: the titles of a user's libraries of
-- Polyfin's own sources, their recordings and their Live TV channels, at
-- addresses that hold a link of the user's own, of the stremio kind.
-- stremio_addon turns it on for the server, off by default: off, no link
-- is made and every one is refused, without being deleted. The users' and
-- the groups' stremio_addon let a user make links, off by default for
-- every user, administrators included.
ALTER TABLE settings ADD COLUMN stremio_addon boolean NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN stremio_addon boolean NOT NULL DEFAULT false;
ALTER TABLE user_groups ADD COLUMN stremio_addon boolean NOT NULL DEFAULT false;

-- Links may be of the stremio kind too.
ALTER TABLE app_links DROP CONSTRAINT app_links_kind_check,
    ADD CONSTRAINT app_links_kind_check CHECK (kind IN ('iptv', 'stremio'));
