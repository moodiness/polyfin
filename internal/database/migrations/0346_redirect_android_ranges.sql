-- Keep seeking through Polyfin on existing and new servers. Administrators
-- can opt in to the normal direct play policy for Android HTTPS ranges.
ALTER TABLE settings ADD COLUMN redirect_android_ranges boolean NOT NULL DEFAULT false;
