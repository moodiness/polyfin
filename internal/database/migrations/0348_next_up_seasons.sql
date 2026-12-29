-- Ordered episode titles give Next Up a short list of seasons to compare
-- across series. Rebuild the hints from kept descriptions, leaving the
-- existing picks available while the background refresh catches up.
ALTER TABLE next_up_series ADD COLUMN season_keys bigint[];
UPDATE next_up_series SET stale = true, changes = changes + 1, check_at = NULL WHERE listed AND NOT stale;
