-- A music playlist's image is a square one of its first albums' covers
-- (see library.personalImages), which square keeps: its tag, given
-- before a restart, is found again after it.
ALTER TABLE personal_images ADD COLUMN square boolean NOT NULL DEFAULT false;
