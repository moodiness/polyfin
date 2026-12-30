-- Existing accounts keep their web layout. An empty choice follows the server.
ALTER TABLE settings ADD COLUMN combine_watching_apps boolean NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN watching_apps text NOT NULL DEFAULT ''
    CHECK (watching_apps IN ('', 'combined', 'separate'));
