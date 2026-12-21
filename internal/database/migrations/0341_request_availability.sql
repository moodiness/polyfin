-- Unlinked requests keep their free text and the existing review workflow.
-- Catalog IDs identify what the requester chose. No stream URLs are kept.
ALTER TABLE content_requests
    ADD COLUMN criteria jsonb,
    ADD COLUMN availability jsonb,
    ADD COLUMN checked_at timestamptz,
    ADD CONSTRAINT request_tracking CHECK (
        (criteria IS NULL AND availability IS NULL AND checked_at IS NULL)
        OR (criteria IS NOT NULL AND availability IS NOT NULL AND checked_at IS NOT NULL
            AND criteria ? 'itemId' AND availability ? 'state'
            AND availability->>'state' IN ('available', 'missing', 'unknown'))
    );

DROP INDEX content_requests_open;
CREATE UNIQUE INDEX content_requests_open ON content_requests (user_id, kind, lower(title), year)
    WHERE status IN ('pending', 'approved') AND criteria IS NULL;
CREATE UNIQUE INDEX content_requests_linked ON content_requests (user_id, criteria)
    WHERE status IN ('pending', 'approved') AND criteria IS NOT NULL;
CREATE INDEX content_requests_due ON content_requests (user_id, checked_at, id)
    WHERE status IN ('pending', 'approved') AND criteria IS NOT NULL;
