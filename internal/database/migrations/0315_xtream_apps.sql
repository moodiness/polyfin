-- The Xtream API for IPTV apps: an app signs in with a user name and a
-- password of its own, an app link of the xtream kind, under the same
-- setting and permission as the links of the iptv kind. The user name is
-- generated and unique; only the hash of the password is kept, as of
-- every link's secret. Links of the other kinds have no user name.
ALTER TABLE app_links DROP CONSTRAINT app_links_kind_check,
    ADD CONSTRAINT app_links_kind_check CHECK (kind IN ('iptv', 'stremio', 'subsonic', 'xtream')),
    ADD COLUMN user_name text UNIQUE,
    ADD CONSTRAINT app_links_user_name_check CHECK ((kind = 'xtream') = (user_name IS NOT NULL AND user_name <> ''));

-- Xtream apps name channels, movies, series, episodes and categories by
-- integers: each item Polyfin names by a UUID gets the next integer the
-- first time an app is given it, and keeps it. A category is named by a
-- UUID of its own (a library's, or one made from a group's name).
CREATE TABLE xtream_ids (
    id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    item_id uuid NOT NULL UNIQUE
);
