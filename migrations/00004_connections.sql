-- +goose Up
-- A connection joins a user to an account on a Misskey server.
CREATE TABLE connections (
    id uuid PRIMARY KEY,
    -- Without ON DELETE, so that nobody deletes a user and forgets that
    -- the keys must be revoked.
    owner_id uuid NOT NULL REFERENCES users (id),
    -- As netguard writes it, such as https://misskey.example.com.
    origin text NOT NULL,
    host text NOT NULL GENERATED ALWAYS AS (split_part(origin, '://', 2)) STORED,

    -- The account, as the server last described it.
    remote_id text NOT NULL,
    username text NOT NULL,
    display_name text NOT NULL,
    avatar_url text NOT NULL,

    -- The access token, encrypted with the key of that id in the key
    -- file and bound to the id of this row.
    encrypted_key bytea NOT NULL,
    encryption_key_id text NOT NULL,
    -- Goes up when the token is replaced, but not when the same one is
    -- encrypted anew.
    key_generation bigint NOT NULL DEFAULT 1,

    -- Together, all permissions that mikao asked for.
    permissions_granted text[] NOT NULL,
    permissions_missing text[] NOT NULL,
    permissions_unknown text[] NOT NULL,

    -- Each is a fact of its own, so that undoing one leaves the others.
    disabled_by_owner boolean NOT NULL DEFAULT false,
    disabled_by_administrator boolean NOT NULL DEFAULT false,
    key_refused boolean NOT NULL DEFAULT false,

    created_at timestamptz NOT NULL DEFAULT now(),
    -- When the server last described the account and the permissions.
    checked_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX connections_account_key ON connections (owner_id, origin, remote_id);
-- <username>@<host> names one connection of an owner.
CREATE UNIQUE INDEX connections_name_key ON connections (owner_id, host, lower(username COLLATE "C"));
CREATE INDEX connections_encryption_key_id_idx ON connections (encryption_key_id);

-- Requests for approval by MiAuth that have not been completed.
CREATE TABLE miauth_sessions (
    -- SHA-256 of the session. Whoever knows the session can collect the
    -- key, so it is not stored.
    session_hash bytea PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    origin text NOT NULL,
    -- The connection that gets the key, or null for a new one.
    connection_id uuid REFERENCES connections (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX miauth_sessions_owner_id_idx ON miauth_sessions (owner_id);
CREATE INDEX miauth_sessions_connection_id_idx ON miauth_sessions (connection_id);
