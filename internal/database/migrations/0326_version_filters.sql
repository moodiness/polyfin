-- The version filters of a user, or of the members of a group who follow
-- it in the section versions, hiding more of a title's versions than the
-- server's version rules: hiddenReleases, hiddenCodecs, largerGb, words and
-- audioLanguages (see accounts.VersionFilters). Empty hides nothing, every
-- user's and group's default.
ALTER TABLE users ADD COLUMN version_filters jsonb NOT NULL DEFAULT '{}'
    CHECK (jsonb_typeof(version_filters) = 'object');
ALTER TABLE user_groups ADD COLUMN version_filters jsonb NOT NULL DEFAULT '{}'
    CHECK (jsonb_typeof(version_filters) = 'object');

-- The section versions joins those a member follows their group in, or
-- keeps as their own. A member who kept every section as their own keeps
-- this one too.
ALTER TABLE users DROP CONSTRAINT users_own_sections_check;
UPDATE users SET own_sections = own_sections || ARRAY['versions']
    WHERE group_id IS NOT NULL
        AND own_sections @> ARRAY['access', 'playback', 'parental', 'libraries', 'genres', 'hours', 'channels'];
ALTER TABLE users ADD CONSTRAINT users_own_sections_check
    CHECK (own_sections <@ ARRAY['access', 'playback', 'parental', 'libraries', 'genres', 'hours', 'channels', 'versions']::text[]);
