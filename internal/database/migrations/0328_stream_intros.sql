-- Whether the intros and the credits of streamed episodes, those of
-- addons and IPTV sources, are looked for in the audio the source cache
-- holds of them, where neither their chapters nor the segment databases
-- give them.
ALTER TABLE settings
    ADD COLUMN stream_intros boolean NOT NULL DEFAULT true;

-- The fingerprints of the audio of streamed episodes' files, by version,
-- as the source cache held them: part is the part of the file they are
-- of, from start_ms; frames are 4 bytes each, little-endian. complete is
-- false when the cache held the part only up to where the frames stop.
-- season, episode and number are the episode's: its season's other
-- episodes are what the part is compared with. size is the file's.
CREATE TABLE stream_fingerprints (
    version uuid NOT NULL,
    part text NOT NULL CHECK (part <> ''),
    size bigint NOT NULL CHECK (size >= 0),
    season uuid NOT NULL,
    episode uuid NOT NULL,
    number integer NOT NULL,
    start_ms bigint NOT NULL CHECK (start_ms >= 0),
    complete boolean NOT NULL,
    frames bytea NOT NULL,
    read_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (version, part)
);
CREATE INDEX stream_fingerprints_season ON stream_fingerprints (season, part, read_at);

-- The longest stretch of audio two versions of different episodes of a
-- season share in a part, where it is in each, the version a before b:
-- null when they share none. A fingerprint read again loses its matches.
CREATE TABLE stream_matches (
    part text NOT NULL,
    a uuid NOT NULL,
    b uuid NOT NULL,
    a_start_ms bigint,
    a_end_ms bigint,
    b_start_ms bigint,
    b_end_ms bigint,
    CHECK (a < b),
    CHECK ((a_start_ms IS NULL) = (a_end_ms IS NULL) AND (a_start_ms IS NULL) = (b_start_ms IS NULL)
        AND (a_start_ms IS NULL) = (b_end_ms IS NULL)),
    PRIMARY KEY (part, a, b),
    FOREIGN KEY (a, part) REFERENCES stream_fingerprints (version, part) ON DELETE CASCADE,
    FOREIGN KEY (b, part) REFERENCES stream_fingerprints (version, part) ON DELETE CASCADE
);
CREATE INDEX stream_matches_b ON stream_matches (part, b);

-- The segments found in the audio of each version, of the file of size,
-- where its season's other episodes agreed (see package audiosegments):
-- start_ms and end_ms are null when none was. They outlive the
-- fingerprints they were found with.
CREATE TABLE stream_segments (
    version uuid NOT NULL,
    type text NOT NULL CHECK (type <> ''),
    size bigint NOT NULL,
    season uuid NOT NULL,
    start_ms bigint,
    end_ms bigint,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((start_ms IS NULL) = (end_ms IS NULL) AND (start_ms IS NULL OR 0 <= start_ms AND start_ms < end_ms)),
    PRIMARY KEY (version, type)
);
CREATE INDEX stream_segments_season ON stream_segments (season, type);
