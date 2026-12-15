-- The memory, in MiB, the encodings may hold FFmpeg's output in, all
-- together, until they write it to segments; 0 takes a share of the
-- server's memory.
ALTER TABLE settings
    ADD COLUMN remux_memory_mib integer NOT NULL DEFAULT 0
        CHECK (remux_memory_mib = 0 OR remux_memory_mib BETWEEN 256 AND 65536);
