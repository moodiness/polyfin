-- How many seconds at most the details of a movie or an episode an app
-- opens wait for its first version when none is offered, 0 for none.
ALTER TABLE settings
    ADD COLUMN first_version_wait integer NOT NULL DEFAULT 0
        CHECK (first_version_wait = 0 OR first_version_wait BETWEEN 5 AND 30);
