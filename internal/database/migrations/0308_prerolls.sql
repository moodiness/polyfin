-- Pre-rolls: short videos administrators upload, which apps that ask for
-- intros play before movies and episodes (see package prerolls).
-- prerolls_optional lets users turn pre-rolls off for themselves, on by
-- default; a user's prerolls_off is their own choice, off by default, and
-- counts only while the server lets them choose.
ALTER TABLE settings ADD COLUMN prerolls_optional boolean NOT NULL DEFAULT true;
ALTER TABLE users ADD COLUMN prerolls_off boolean NOT NULL DEFAULT false;

-- A clip: its name, and its file in the data folder's prerolls folder,
-- named after the clip, with its size and its length as ffprobe read it
-- when it was uploaded.
CREATE TABLE preroll_clips (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (name <> '' AND char_length(name) <= 100),
    file text NOT NULL UNIQUE CHECK (file ~ '^[0-9a-f]{32}\.(mp4|m4v|mkv|mov|webm|ts|m2ts|avi|mpg|mpeg)$'),
    size bigint NOT NULL CHECK (size > 0),
    runtime_ms bigint NOT NULL CHECK (runtime_ms > 0),
    added_at timestamptz NOT NULL DEFAULT now()
);

-- A rule: which plays its clips go before, the first rule in position
-- order that plays winning. before names the titles (movies, episodes or
-- both); genres and ratings, when not empty, the genres and content
-- ratings a title must have one of; from_day and to_day, month * 100 +
-- day, the days of every year it plays, both empty for all year;
-- user_ids and group_ids, when either is not empty, the users it plays
-- for, by themselves or by their group. per_play is how many of its clips
-- play, shuffled or in turn, and every_hours how long it waits before
-- playing again for a user, 0 for every play.
CREATE TABLE preroll_rules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    position integer NOT NULL,
    name text NOT NULL CHECK (name <> '' AND char_length(name) <= 100),
    enabled boolean NOT NULL DEFAULT true,
    before text NOT NULL CHECK (before IN ('movies', 'episodes', 'both')),
    genres text[] NOT NULL DEFAULT '{}',
    ratings text[] NOT NULL DEFAULT '{}',
    from_day smallint CHECK (from_day BETWEEN 101 AND 1231),
    to_day smallint CHECK (to_day BETWEEN 101 AND 1231),
    user_ids uuid[] NOT NULL DEFAULT '{}',
    group_ids uuid[] NOT NULL DEFAULT '{}',
    per_play smallint NOT NULL CHECK (per_play BETWEEN 1 AND 3),
    shuffle boolean NOT NULL DEFAULT true,
    every_hours integer NOT NULL DEFAULT 0 CHECK (every_hours BETWEEN 0 AND 8760),
    CHECK ((from_day IS NULL) = (to_day IS NULL))
);

-- The clips of a rule, in their order; a clip deleted leaves its rules.
CREATE TABLE preroll_rule_clips (
    rule_id uuid NOT NULL REFERENCES preroll_rules (id) ON DELETE CASCADE,
    clip_id uuid NOT NULL REFERENCES preroll_clips (id) ON DELETE CASCADE,
    position integer NOT NULL,
    PRIMARY KEY (rule_id, clip_id)
);

CREATE INDEX preroll_rule_clips_clip ON preroll_rule_clips (clip_id);

-- When a rule last played for a user, and the position of the clip it
-- plays next for them when it plays its clips in turn.
CREATE TABLE preroll_plays (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    rule_id uuid NOT NULL REFERENCES preroll_rules (id) ON DELETE CASCADE,
    played_at timestamptz NOT NULL,
    next_clip integer NOT NULL DEFAULT 0 CHECK (next_clip >= 0),
    PRIMARY KEY (user_id, rule_id)
);

CREATE INDEX preroll_plays_rule ON preroll_plays (rule_id);
