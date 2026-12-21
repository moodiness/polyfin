-- Requests are private to the requester and administrators. Changing a
-- group's policy affects new requests only.
ALTER TABLE user_groups ADD COLUMN auto_approve_requests boolean NOT NULL DEFAULT false;

CREATE TABLE content_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('movie', 'series')),
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    year integer NOT NULL CHECK (year = 0 OR year BETWEEN 1870 AND 2200),
    details text NOT NULL CHECK (length(details) <= 500),
    status text NOT NULL CHECK (status IN ('pending', 'approved', 'declined', 'fulfilled', 'cancelled')),
    reply text NOT NULL DEFAULT '' CHECK (length(reply) <= 500),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX content_requests_open ON content_requests (user_id, kind, lower(title), year)
    WHERE status IN ('pending', 'approved');
CREATE INDEX content_requests_user ON content_requests (user_id, created_at DESC, id);
CREATE INDEX content_requests_queue ON content_requests (created_at DESC, id)
    WHERE status IN ('pending', 'approved');
CREATE INDEX content_requests_history ON content_requests (created_at DESC, id);
