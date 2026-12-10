-- AniSkip and Anime Skip, two segment databases that know anime by their
-- MyAnimeList and AniList entries. They come first in the order of
-- preference, as they answer only about anime: existing servers get them
-- first, turned on, unless every other database is turned off, as a
-- server that asks none keeps asking none. animeskip_client_id is the
-- client ID Anime Skip is asked with, '' for none, which leaves it unasked,
-- sealed as the other secrets of the settings.
ALTER TABLE settings
    ADD COLUMN animeskip_client_id text NOT NULL DEFAULT ''
        CHECK (octet_length(animeskip_client_id) <= 512 AND animeskip_client_id ~ '^[ -~]*$'),
    DROP CONSTRAINT settings_segment_order_check,
    DROP CONSTRAINT settings_segment_sources_off_check;
UPDATE settings SET
    segment_order = ARRAY['aniskip', 'animeskip'] || segment_order,
    segment_sources_off = CASE WHEN segment_sources_off @> ARRAY['theintrodb', 'introdb', 'publicmetadb', 'skipdb']
        THEN ARRAY['aniskip', 'animeskip'] || segment_sources_off ELSE segment_sources_off END;
ALTER TABLE settings
    ADD CONSTRAINT settings_segment_order_check CHECK (
        cardinality(segment_order) = 6
        AND segment_order @> ARRAY['aniskip', 'animeskip', 'theintrodb', 'introdb', 'publicmetadb', 'skipdb']
    ),
    ALTER COLUMN segment_order SET DEFAULT ARRAY['aniskip', 'animeskip', 'theintrodb', 'introdb', 'publicmetadb', 'skipdb'],
    ADD CONSTRAINT settings_segment_sources_off_check CHECK (
        segment_sources_off <@ ARRAY['aniskip', 'animeskip', 'theintrodb', 'introdb', 'publicmetadb', 'skipdb']
        AND cardinality(array_positions(segment_sources_off, 'aniskip')) <= 1
        AND cardinality(array_positions(segment_sources_off, 'animeskip')) <= 1
        AND cardinality(array_positions(segment_sources_off, 'theintrodb')) <= 1
        AND cardinality(array_positions(segment_sources_off, 'introdb')) <= 1
        AND cardinality(array_positions(segment_sources_off, 'publicmetadb')) <= 1
        AND cardinality(array_positions(segment_sources_off, 'skipdb')) <= 1
    );
