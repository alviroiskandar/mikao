-- +goose Up
-- Whether a login needs a second step: a code from an authenticator app or
-- a recovery code. It says so by itself, whatever the tables below have,
-- so that nobody who loses a secret loses the second step with it.
ALTER TABLE users ADD COLUMN totp boolean NOT NULL DEFAULT false;

CREATE TABLE totp_secrets (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    -- What the app and mikao share, encrypted with the key of that id in
    -- the key file and bound to the id of the user.
    encrypted_secret bytea NOT NULL,
    encryption_key_id text NOT NULL,
    -- The time step of the last code that was accepted. Neither that code
    -- nor an older one is accepted again.
    last_step bigint NOT NULL
);
CREATE INDEX totp_secrets_encryption_key_id_idx ON totp_secrets (encryption_key_id);

-- The recovery codes that have not been used.
CREATE TABLE recovery_codes (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 of the code, which only the user has.
    code_hash bytea NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);
