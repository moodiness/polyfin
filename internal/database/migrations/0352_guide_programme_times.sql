-- A common title can match thousands of programmes across channels.
-- Read the first page in start order, checking the end time and guide
-- in the index so past shows and other guides need no heap visit.
CREATE INDEX live_guide_programmes_times ON live_guide_programmes (starts_at, ends_at, guide_id);
