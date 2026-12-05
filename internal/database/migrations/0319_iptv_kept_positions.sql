-- A download writes only the entries, titles and episodes that changed.
-- Each keeps its position while its order among the others holds, and one
-- added or moved between two others takes a position between theirs (see
-- package iptv, keptOrder): positions are no longer whole numbers.
ALTER TABLE iptv_entries ALTER COLUMN position TYPE double precision;
ALTER TABLE iptv_titles ALTER COLUMN position TYPE double precision;
ALTER TABLE iptv_episodes ALTER COLUMN position TYPE double precision;
