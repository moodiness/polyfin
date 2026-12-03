-- Subtitles made by speech recognition, on a user's request, for a version
-- of a movie or an episode: its audio sent, in chunks, to the speech
-- recognition endpoint an administrator sets. speech_url is its base
-- address, '' for none, which leaves the feature off; speech_key the
-- bearer key sent to it, sealed as the other secrets of the settings, ''
-- for none; speech_model the model asked for, '' to let the endpoint
-- choose; speech_jobs how many subtitles are made at once. The users' and
-- the groups' speech_subtitles let a user ask for one: given to the
-- administrators, as their other permissions are, and to no one else.
ALTER TABLE settings
    ADD COLUMN speech_url text NOT NULL DEFAULT '',
    ADD COLUMN speech_key text NOT NULL DEFAULT '',
    ADD COLUMN speech_model text NOT NULL DEFAULT '',
    ADD COLUMN speech_jobs integer NOT NULL DEFAULT 1 CHECK (speech_jobs BETWEEN 1 AND 8);
ALTER TABLE users ADD COLUMN speech_subtitles boolean NOT NULL DEFAULT false;
ALTER TABLE user_groups ADD COLUMN speech_subtitles boolean NOT NULL DEFAULT false;
UPDATE users SET speech_subtitles = is_administrator;

-- One subtitle of a version in a language, an ISO 639-2/B code, and the
-- job making it: waiting, running, done, failed or cancelled. item_id is
-- the version's title, title how the job list names it, and requested_by
-- who asked, NULL once that account is gone. Progress is the seconds of
-- the version's audio transcribed out of length_seconds. A job that
-- failed tells why in failure, and in error what the endpoint or FFmpeg
-- said, if anything. A subtitle done holds its WebVTT text in data, which
-- no other state holds. size is the version's size when it was asked, 0
-- when unknown: a version listed with another size has changed, and its
-- subtitle goes. listed_at is when the subtitle was last listed for its
-- version, to the day: one no version listed for long goes.
CREATE TABLE speech_subtitles (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    version_id uuid NOT NULL,
    item_id uuid NOT NULL,
    language text NOT NULL CHECK (language ~ '^[a-z]{3}$'),
    title text NOT NULL DEFAULT '' CHECK (char_length(title) <= 512),
    requested_by uuid REFERENCES users (id) ON DELETE SET NULL,
    state text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'running', 'done', 'failed', 'cancelled')),
    done_seconds integer NOT NULL DEFAULT 0 CHECK (done_seconds >= 0),
    length_seconds integer NOT NULL DEFAULT 0 CHECK (length_seconds >= 0),
    failure text NOT NULL DEFAULT ''
        CHECK (failure IN ('', 'version_gone', 'no_audio', 'no_timestamps', 'endpoint', 'audio', 'too_large')),
    error text NOT NULL DEFAULT '' CHECK (char_length(error) <= 1024),
    size bigint NOT NULL DEFAULT 0 CHECK (size >= 0),
    data bytea CHECK (octet_length(data) BETWEEN 1 AND 8388608),
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    listed_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((state = 'done') = (data IS NOT NULL)),
    CHECK ((state = 'failed') = (failure <> '')),
    UNIQUE (version_id, language)
);
CREATE INDEX speech_subtitles_item ON speech_subtitles (item_id) WHERE state = 'done';
CREATE INDEX speech_subtitles_waiting ON speech_subtitles (created_at) WHERE state = 'waiting';
