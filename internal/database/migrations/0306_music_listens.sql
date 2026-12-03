-- One row per song a user listened to, by the rule of the scrobbles: it
-- played for half its length or 4 minutes, whichever comes first, and lasts
-- more than 30 seconds. It keeps the song and what it was called then (its
-- name, album and artists, each artist's item beside its name), the app and
-- device it played on, when it started and ended, and how long it played,
-- in seconds, pauses and skips left out. Listens start with this version.
CREATE TABLE music_listens (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    song_id uuid NOT NULL,
    name text NOT NULL,
    album_id uuid,
    album text NOT NULL DEFAULT '',
    artist_ids uuid[] NOT NULL DEFAULT '{}',
    artists text[] NOT NULL DEFAULT '{}' CHECK (cardinality(artists) = cardinality(artist_ids)),
    app text NOT NULL DEFAULT '',
    device text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL,
    ended_at timestamptz NOT NULL CHECK (ended_at >= started_at),
    played_seconds integer NOT NULL CHECK (played_seconds >= 0)
);

CREATE INDEX music_listens_started ON music_listens (started_at);
CREATE INDEX music_listens_user ON music_listens (user_id, started_at);

-- The listens of each user summed by the hour they started in, in UTC: the
-- listening time and the busiest hours read these rather than every
-- listen.
CREATE TABLE music_listen_hours (
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    hour timestamptz NOT NULL CHECK (date_trunc('hour', hour, 'UTC') = hour),
    listens integer NOT NULL CHECK (listens > 0),
    played_seconds bigint NOT NULL CHECK (played_seconds >= 0),
    PRIMARY KEY (user_id, hour)
);

CREATE INDEX music_listen_hours_hour ON music_listen_hours (hour);

-- The listens of each user summed by the month they started in, in UTC,
-- for each song, album and artist listened to: the most listened read
-- these rather than every listen. Name is the latest one, with a detail
-- (a song's artists, an album's artist), as of last_at, the start of its
-- latest listen.
CREATE TABLE music_listen_months (
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    month date NOT NULL CHECK (extract(day FROM month) = 1),
    kind text NOT NULL CHECK (kind IN ('song', 'album', 'artist')),
    id uuid NOT NULL,
    name text NOT NULL,
    detail text NOT NULL DEFAULT '',
    listens integer NOT NULL CHECK (listens > 0),
    played_seconds bigint NOT NULL CHECK (played_seconds >= 0),
    last_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, month, kind, id)
);

CREATE INDEX music_listen_months_month ON music_listen_months (month, kind);

-- The same sums over every listen kept, by user and song, album or
-- artist: all the history, and a long period less the listens before it,
-- read these rather than every month. Retention takes away from them the
-- listens it deletes.
CREATE TABLE music_listen_totals (
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('song', 'album', 'artist')),
    id uuid NOT NULL,
    name text NOT NULL,
    detail text NOT NULL DEFAULT '',
    listens integer NOT NULL CHECK (listens >= 0),
    played_seconds bigint NOT NULL CHECK (played_seconds >= 0),
    last_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, kind, id)
);

CREATE INDEX music_listen_totals_kind ON music_listen_totals (kind);

-- Whether the item is a song, so that the songs a user played are listed
-- by the date and the count of their plays without reading their other
-- items. Adding the column leaves the rows as they are, and the indexes
-- start empty; the songs of the users listed in user_data_songs_unmarked,
-- those who had user data before, are marked after the start, in the
-- background, a batch at a time from after (see
-- library.Service.MarkSongs). Until then, their played songs are listed
-- as before this version. user_data_songs_unmarked stays, empty, once
-- every user is marked. A later migration may drop it only after marking,
-- in SQL, the songs of the users it still lists: an install can go from
-- 0.102.0 past both at once, before the marking runs.
ALTER TABLE user_data ADD COLUMN song boolean NOT NULL DEFAULT false;

CREATE INDEX user_data_songs_played ON user_data (user_id, last_played_at DESC NULLS LAST, item_id) WHERE song AND played;
CREATE INDEX user_data_songs_count ON user_data (user_id, play_count DESC, last_played_at DESC NULLS LAST, item_id) WHERE song AND played;

CREATE TABLE user_data_songs_unmarked (
    user_id uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    after uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000'
);

INSERT INTO user_data_songs_unmarked (user_id)
SELECT u.id FROM users u WHERE EXISTS (SELECT FROM user_data d WHERE d.user_id = u.id);
