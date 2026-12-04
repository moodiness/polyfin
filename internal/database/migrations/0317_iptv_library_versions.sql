-- Whether an Xtream source offers its movies and episodes as versions of
-- the same titles in the other libraries: addon catalogs, other sources,
-- local folders (see package iptv, copies.go). Off by default.
ALTER TABLE iptv_sources ADD COLUMN library_versions boolean NOT NULL DEFAULT false;

-- What matching a title of the other libraries reads of each entry, from
-- its name as the list gives it: match_name, its name as matching
-- compares it (see iptv.FoldName), filled while its source offers its
-- titles so, '' otherwise; language, the ISO 639-2 code of the audio
-- language its name or category gives, '' for none; low_quality, a
-- camera copy or a telesync by its name. Titles stored before this
-- migration have them once their list is downloaded again, as turning
-- the option on does.
ALTER TABLE iptv_titles ADD COLUMN match_name text NOT NULL DEFAULT '',
    ADD COLUMN language text NOT NULL DEFAULT '',
    ADD COLUMN low_quality boolean NOT NULL DEFAULT false;

-- The titles of an IMDb id, and those of a name, that matching looks up
-- beside the TMDB id's (see iptv_titles_tmdb).
CREATE INDEX iptv_titles_imdb ON iptv_titles (addon_id, type, imdb) WHERE imdb <> '';
CREATE INDEX iptv_titles_match ON iptv_titles (addon_id, type, match_name) WHERE match_name <> '';
