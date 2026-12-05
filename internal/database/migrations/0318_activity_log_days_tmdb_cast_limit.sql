-- How many days the activity log keeps its entries, 0 for every one, and
-- how many actors, crew members and guest stars a title takes from TMDB.
ALTER TABLE settings
    ADD COLUMN activity_log_days integer NOT NULL DEFAULT 30 CHECK (activity_log_days BETWEEN 0 AND 3650),
    ADD COLUMN tmdb_cast_limit integer NOT NULL DEFAULT 15 CHECK (tmdb_cast_limit BETWEEN 1 AND 100);
