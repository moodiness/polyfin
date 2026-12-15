-- The memory, in MiB, that what one import of a user's own watch data
-- reads may take; 0 takes a share of the server's memory.
ALTER TABLE settings
    ADD COLUMN import_memory_mib integer NOT NULL DEFAULT 0
        CHECK (import_memory_mib = 0 OR import_memory_mib BETWEEN 64 AND 65536);
