-- A title's overviews in every language TMDB has one in, from its
-- translations, by language ("fr-FR", or "fr" when TMDB gives no region),
-- and its original language, an ISO 639-1 code, '' when TMDB gives none.
-- NULL until they are read, which makes the row due: the rows kept before
-- are read again once.
ALTER TABLE title_credits
    ADD COLUMN overviews jsonb CHECK (jsonb_typeof(overviews) = 'object'),
    ADD COLUMN original_language text;
