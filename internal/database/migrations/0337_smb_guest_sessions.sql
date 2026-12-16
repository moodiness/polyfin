-- An SMB share with a user whose server signs it in as a guest, or
-- anonymously, who cannot sign, fails with guest_session, unless
-- share_allow_guest takes such a session, unsigned. No share takes one
-- until an administrator allows it.
ALTER TABLE local_folders
    ADD COLUMN share_allow_guest boolean NOT NULL DEFAULT false,
    DROP CONSTRAINT local_folders_error_check,
    ADD CONSTRAINT local_folders_error_check
        CHECK (error IN ('', 'missing', 'unreadable', 'not_folder', 'unreachable', 'refused', 'host_key_changed', 'host_key_dsa',
            'dsa_private_key', 'guest_session', 'too_deep', 'too_many_folders', 'too_many_files', 'listing_too_large', 'too_slow'));
