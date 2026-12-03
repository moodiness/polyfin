-- Each user's Next Up and Upcoming, kept for each series the user watches
-- or marked favorite (see package library, nextup.go): the episode Next
-- Up offers (next_id, with next_date, when the furthest episode played
-- was played, and back_at, set when that episode came out after it), the
-- one a rewatch offers, the one that comes next once out (coming_id, out
-- at coming_at), when the series' latest regular episode came out, and
-- its coming episodes, worked out from the series' episodes and the
-- user's data. listed tells whether the series' episodes were listed when
-- the row was worked out, at worked_at.
--
-- A row is stale while what it is made of changed since it was worked
-- out: changes counts the times it was marked so, so that a row marked
-- again while it is worked out stays stale. check_at is when the refresh
-- reads the series' episodes again, or tries again a stale row it could
-- not work out; NULL for a stale row nothing tried yet.
--
-- The table starts empty: Polyfin makes the rows of the histories
-- recorded before it at its next start (library.Service.FillNextUp),
-- once, while next_up_fill holds its row, and the changes of the users'
-- data make the others.
CREATE TABLE next_up_series (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    series_id uuid NOT NULL,
    stale boolean NOT NULL DEFAULT true,
    changes bigint NOT NULL DEFAULT 0,
    watched_at timestamptz,
    played boolean NOT NULL DEFAULT false,
    next_id uuid,
    next_date timestamptz,
    back_at timestamptz,
    rewatch_id uuid,
    rewatch_date timestamptz,
    coming_id uuid,
    coming_at timestamptz,
    released_at timestamptz,
    upcoming_ids uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(upcoming_ids) <= 100),
    upcoming_at timestamptz[] NOT NULL DEFAULT '{}',
    listed boolean NOT NULL DEFAULT false,
    worked_at timestamptz,
    check_at timestamptz,
    PRIMARY KEY (user_id, series_id),
    CHECK (cardinality(upcoming_ids) = cardinality(upcoming_at))
);

-- The refresh takes the stale rows, the latest watched first, then the
-- rows due; administrators' edits of a series mark its rows stale.
CREATE INDEX next_up_series_stale ON next_up_series (watched_at DESC NULLS LAST) WHERE stale;
CREATE INDEX next_up_series_due ON next_up_series (check_at) WHERE NOT stale;
CREATE INDEX next_up_series_series ON next_up_series (series_id);

-- The fill of the rows of the histories recorded before is pending until
-- Polyfin's next start, which takes this row away in the transaction of
-- the fill.
CREATE TABLE next_up_fill (pending boolean PRIMARY KEY CHECK (pending));
INSERT INTO next_up_fill VALUES (true);
