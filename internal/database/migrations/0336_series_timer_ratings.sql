-- A series timer keeps the rating and the genres of the programme it was
-- made from, as a timer does, for parental control and blocked genres to
-- hide it from the users they hide the programme from. Those made before
-- keep NULL: their programme's are not known, and only their owner and
-- administrators see them.
ALTER TABLE live_series_timers
    ADD COLUMN rating text,
    ADD COLUMN genres text[];
