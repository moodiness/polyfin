-- The quality badges drawn over movies' posters while poster_badges is
-- on, from what the versions' analyses verify: which of them, none by
-- default; where along the poster's bottom edge; and how.
ALTER TABLE settings
    ADD COLUMN poster_quality text[] NOT NULL DEFAULT '{}',
    ADD COLUMN poster_quality_place text NOT NULL DEFAULT 'bottom-left',
    ADD COLUMN poster_quality_style text NOT NULL DEFAULT 'pills';
