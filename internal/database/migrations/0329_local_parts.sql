-- A movie in parts, whose videos each hold a part of it, is one file of
-- its folder, its first part's: parts are the paths of its parts in their
-- order, the first the file's own, NULL for a file that holds a whole
-- video. part_durations are how long each part plays, in seconds, once a
-- scan probed them all, as duration is for a file.
ALTER TABLE local_files
    ADD COLUMN parts text[] CHECK (parts IS NULL OR cardinality(parts) >= 2),
    ADD COLUMN part_durations double precision[]
        CHECK (part_durations IS NULL OR cardinality(part_durations) = cardinality(parts));
