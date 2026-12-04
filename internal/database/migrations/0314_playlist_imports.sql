-- Playlists imported from music services and files (see package
-- playlistimport). user_id is whose playlist it is, started_by who
-- started the import: the user, or an administrator who chose them, NULL
-- once that account is gone. source is where its songs come from, and
-- source_ref names them there: a ListenBrainz playlist's identifier, a
-- Last.fm user's loved or top tracks ("loved:<user>",
-- "top:<period>:<count>:<user>"), a Spotify playlist's identifier or
-- "liked", '' for a file. state is reading the source, matching its
-- songs, ready to be previewed, saved as playlist_id, or failed for
-- problem; done counts the entries matched of total. A saved playlist
-- may follow its source, daily or weekly: synced_at is its last sync,
-- with what it added and removed, the entries it found no song for, and
-- its problem, '' when it went well; next_sync_at is when the next one is
-- due.
CREATE TABLE playlist_imports (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    started_by uuid REFERENCES users (id) ON DELETE SET NULL,
    source text NOT NULL CHECK (source IN ('file', 'listenbrainz', 'lastfm', 'spotify')),
    source_ref text NOT NULL DEFAULT '' CHECK (octet_length(source_ref) <= 1024),
    name text NOT NULL CHECK (char_length(name) <= 500),
    state text NOT NULL DEFAULT 'reading' CHECK (state IN ('reading', 'matching', 'ready', 'saved', 'failed')),
    problem text NOT NULL DEFAULT '',
    total integer NOT NULL DEFAULT 0 CHECK (total >= 0),
    done integer NOT NULL DEFAULT 0 CHECK (done >= 0),
    playlist_id uuid REFERENCES playlists (id) ON DELETE CASCADE,
    follow text NOT NULL DEFAULT '' CHECK (follow IN ('', 'daily', 'weekly')),
    synced_at timestamptz,
    sync_added integer NOT NULL DEFAULT 0,
    sync_removed integer NOT NULL DEFAULT 0,
    sync_unmatched integer NOT NULL DEFAULT 0,
    sync_problem text NOT NULL DEFAULT '',
    next_sync_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (follow = '' OR source <> 'file')
);
CREATE INDEX playlist_imports_user ON playlist_imports (user_id);
CREATE INDEX playlist_imports_started_by ON playlist_imports (started_by);
CREATE INDEX playlist_imports_playlist ON playlist_imports (playlist_id);
CREATE INDEX playlist_imports_due ON playlist_imports (next_sync_at) WHERE follow <> '';

-- The entries of an import, in the source's order: key tells the same
-- entry from one read of the source to the next; title, artist, album,
-- duration_ms and isrc are what the source says of it. status is how
-- the song chosen, item_id, matched it, NULL until matched: matched,
-- likely, or not_found without one. candidates are the songs found, best
-- first, as JSON. choice is what the user decided: '' as matched,
-- picked for a song they chose, left_out for an entry they left out of
-- the playlist or removed from it. entry_id is the playlist entry it
-- became once saved.
CREATE TABLE playlist_import_entries (
    import_id uuid NOT NULL REFERENCES playlist_imports (id) ON DELETE CASCADE,
    position integer NOT NULL CHECK (position >= 0),
    key text NOT NULL,
    title text NOT NULL DEFAULT '',
    artist text NOT NULL DEFAULT '',
    album text NOT NULL DEFAULT '',
    duration_ms integer NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    isrc text NOT NULL DEFAULT '',
    status text CHECK (status IN ('matched', 'likely', 'not_found')),
    item_id uuid,
    candidates jsonb NOT NULL DEFAULT '[]',
    choice text NOT NULL DEFAULT '' CHECK (choice IN ('', 'picked', 'left_out')),
    entry_id uuid,
    PRIMARY KEY (import_id, position)
);

-- A song's ISRC, from its tags, for the songs of music folders read
-- since.
ALTER TABLE local_tracks ADD COLUMN isrc text NOT NULL DEFAULT '';

-- Spotify: the app an administrator registered, whose users connect
-- their account to import their playlists. spotify_client_secret is
-- sealed as the other secrets of the settings, '' for none.
ALTER TABLE settings
    ADD COLUMN spotify_client_id text NOT NULL DEFAULT '' CHECK (octet_length(spotify_client_id) <= 256 AND spotify_client_id ~ '^[!-~]*$'),
    ADD COLUMN spotify_client_secret text NOT NULL DEFAULT '' CHECK (octet_length(spotify_client_secret) <= 512 AND spotify_client_secret ~ '^[!-~]*$');

-- A user's Spotify account, connected to import their playlists: its
-- refresh token, sealed, and its name there.
CREATE TABLE spotify_connections (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    refresh_token text NOT NULL,
    account text NOT NULL DEFAULT '',
    connected_at timestamptz NOT NULL DEFAULT now(),
    problem text NOT NULL DEFAULT ''
);
