-- A signed-in device belongs to one user. Signing out removes its
-- preferences with it. Zero preserves the existing app and account limits.
ALTER TABLE devices
    ADD COLUMN home_mbps smallint NOT NULL DEFAULT 0 CHECK (home_mbps BETWEEN 0 AND 1000),
    ADD COLUMN remote_mbps smallint NOT NULL DEFAULT 0 CHECK (remote_mbps BETWEEN 0 AND 1000),
    ADD COLUMN home_adaptive boolean NOT NULL DEFAULT false,
    ADD COLUMN remote_adaptive boolean NOT NULL DEFAULT false;
