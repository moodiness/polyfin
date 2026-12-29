-- A presentation choice only. Keep both lists for existing and new users.
ALTER TABLE users ADD COLUMN combine_continue_watching boolean NOT NULL DEFAULT false;
