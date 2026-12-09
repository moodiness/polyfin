-- An SFTP folder whose saved host key, or the only one its server offers,
-- is a DSA key fails with host_key_dsa; one whose private key is a DSA
-- key with dsa_private_key. Neither is accepted any more.
ALTER TABLE local_folders
    DROP CONSTRAINT local_folders_error_check,
    ADD CONSTRAINT local_folders_error_check
        CHECK (error IN ('', 'missing', 'unreadable', 'not_folder', 'unreachable', 'refused', 'host_key_changed', 'host_key_dsa',
            'dsa_private_key', 'too_deep', 'too_many_folders', 'too_many_files', 'listing_too_large', 'too_slow'));
