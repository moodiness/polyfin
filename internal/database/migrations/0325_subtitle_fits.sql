-- How well each addon subtitle synced to a version fits the version's
-- speech, as timed: fit is the share of its lines' time within the
-- stretches looked at that falls on speech, and fit_peak how far that
-- timing stands above the subtitle shifted by up to a minute either way,
-- in standard deviations. fit is null until measured: the subtitles synced
-- before are measured when next read. fit_peak is null when too few of
-- the subtitle's lines fall within the stretches to tell.
ALTER TABLE subtitle_syncs
    ADD COLUMN fit real,
    ADD COLUMN fit_peak real;
