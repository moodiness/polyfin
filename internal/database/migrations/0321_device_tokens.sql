-- The access tokens of each signed-in device, apart from the device: an app
-- that signs in several times at once from one device identifier keeps a
-- working token for each sign-in, on the one device. A sign-in retires the
-- device's tokens issued well before it, as Jellyfin signs out the device's
-- earlier sign-ins (see accounts.SignInDevice). Only a SHA-256 hash of each
-- token is stored, as before.
CREATE TABLE device_tokens (
    token_hash bytea PRIMARY KEY,
    device uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_tokens_device_idx ON device_tokens (device, created_at);

INSERT INTO device_tokens (token_hash, device, created_at) SELECT token_hash, id, created_at FROM devices;

ALTER TABLE devices DROP COLUMN token_hash;
