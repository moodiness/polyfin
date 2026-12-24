-- Optional folder and episode information in an NFO side file. A null
-- value marks a file last read before these fields were collected.
ALTER TABLE local_side_files ADD COLUMN details jsonb;
