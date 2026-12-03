-- Playlists for IPTV apps: an M3U playlist and an XMLTV guide of a user's
-- Live TV channels, at addresses that hold a link of the user's own.
-- iptv_playlists turns them on for the server, off by default: off, no
-- link is made and every one is refused, without being deleted. The
-- users' and the groups' iptv_playlists let a user make links, off by
-- default for every user, administrators included.
ALTER TABLE settings ADD COLUMN iptv_playlists boolean NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN iptv_playlists boolean NOT NULL DEFAULT false;
ALTER TABLE user_groups ADD COLUMN iptv_playlists boolean NOT NULL DEFAULT false;

-- A link a user gives an app, of a kind that names the routes it opens
-- (iptv: the playlist, the guide and their streams), and named after the
-- app's device. Only the hash of its token's secret is kept. last_used_at
-- is when it last opened a route, to the minute. A link goes with its
-- user, and is deleted when it is revoked.
CREATE TABLE app_links (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('iptv')),
    name text NOT NULL CHECK (name <> '' AND char_length(name) <= 64),
    secret_hash bytea NOT NULL CHECK (length(secret_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE INDEX app_links_user ON app_links (user_id, created_at DESC);
