-- The Subsonic API for music apps, at /rest/, where apps sign in with
-- the user's name and an app password of theirs: an app link of the
-- subsonic kind. subsonic_apps turns the API on for the server, off by
-- default: off, no app password is made and every one is refused, without
-- being deleted. The users' and the groups' subsonic_apps let a user make
-- app passwords, off by default for every user, administrators included.
ALTER TABLE settings ADD COLUMN subsonic_apps boolean NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN subsonic_apps boolean NOT NULL DEFAULT false;
ALTER TABLE user_groups ADD COLUMN subsonic_apps boolean NOT NULL DEFAULT false;

-- Links may be app passwords for Subsonic apps. Their token-based sign-in
-- hashes the password with a salt of the app's, so that Polyfin needs the
-- password itself: an app password keeps it in password, encrypted with
-- the server's secret key as the other stored secrets are, besides the
-- hash every link keeps, here the SHA-256 of the password, which finds it.
-- Links of the other kinds keep none.
ALTER TABLE app_links DROP CONSTRAINT app_links_kind_check,
    ADD CONSTRAINT app_links_kind_check CHECK (kind IN ('iptv', 'stremio', 'subsonic')),
    ADD COLUMN password text,
    ADD CONSTRAINT app_links_password_check CHECK ((kind = 'subsonic') = (password IS NOT NULL AND password <> ''));
CREATE UNIQUE INDEX app_links_subsonic_secret ON app_links (secret_hash) WHERE kind = 'subsonic';

-- Subsonic apps list albums a window at a time: those of the local music
-- folders by name, or by album artist and name, read from these indexes
-- rather than from every song, and what Polyfin keeps of the music addons
-- by kind and name.
CREATE INDEX local_tracks_album_names ON local_tracks (lower(album), album_id, addon_id) WHERE reason = '';
CREATE INDEX local_tracks_album_artists ON local_tracks (lower(album_artist), lower(album), album_id, addon_id) WHERE reason = '';
CREATE INDEX items_kept_music ON items (kind, (lower(data->'music'->>'title')), id) WHERE data ? 'music';

-- The play queue a Subsonic app saves for its user, to take it up again
-- on another device: the songs, the one playing and where it was, in
-- milliseconds, when it was saved and by which app. One per user, which
-- goes with them.
CREATE TABLE subsonic_play_queues (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    songs uuid[] NOT NULL CHECK (cardinality(songs) <= 1000),
    current uuid,
    position_ms bigint NOT NULL DEFAULT 0 CHECK (position_ms >= 0),
    changed_at timestamptz NOT NULL DEFAULT now(),
    changed_by text NOT NULL DEFAULT '' CHECK (char_length(changed_by) <= 100)
);
