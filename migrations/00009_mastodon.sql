-- +goose Up
-- An application that mikao has registered at a Mastodon server, for one of
-- its own users. The server keeps it for good, and it takes the secret to
-- revoke the tokens that it got.
CREATE TABLE oauth_apps (
    id uuid PRIMARY KEY,
    -- Without ON DELETE, as in connections: revoking takes the secret.
    owner_id uuid NOT NULL REFERENCES users (id),
    -- As netguard writes it, such as https://mastodon.example.com.
    origin text NOT NULL,
    -- The page of mikao to which the server sends the browser back, without
    -- the query, or urn:ietf:wg:oauth:2.0:oob if it shows a code instead.
    callback text NOT NULL,
    -- All that the application may ask for, separated by spaces.
    scopes text NOT NULL,
    client_id text NOT NULL,
    -- Encrypted with the key of that id in the key file and bound to the id
    -- of this row.
    encrypted_secret bytea NOT NULL,
    encryption_key_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, origin, callback, scopes)
);
CREATE INDEX oauth_apps_encryption_key_id_idx ON oauth_apps (encryption_key_id);

ALTER TABLE connections
    ADD COLUMN software text NOT NULL DEFAULT 'misskey' CHECK (software IN ('misskey', 'mastodon')),
    -- The application that got the token. Null for Misskey, and if the
    -- application is lost: then mikao cannot revoke the token.
    ADD COLUMN app_id uuid REFERENCES oauth_apps (id) ON DELETE SET NULL,
    ADD CHECK (software = 'mastodon' OR app_id IS NULL);
CREATE INDEX connections_app_id_idx ON connections (app_id);

-- Approvals that somebody has begun in a browser.
CREATE TABLE oauth_approvals (
    -- SHA-256 of the state, which comes back from the server with the code.
    state_hash bytea PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    app_id uuid NOT NULL REFERENCES oauth_apps (id) ON DELETE CASCADE,
    -- The connection that gets the token, or null for a new one.
    connection_id uuid REFERENCES connections (id) ON DELETE CASCADE,
    -- What proves to the server that the code belongs to this approval.
    -- Encrypted like the secret above and bound to state_hash.
    encrypted_verifier bytea NOT NULL,
    encryption_key_id text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX oauth_approvals_owner_id_idx ON oauth_approvals (owner_id);
CREATE INDEX oauth_approvals_app_id_idx ON oauth_approvals (app_id);
CREATE INDEX oauth_approvals_connection_id_idx ON oauth_approvals (connection_id);

-- Whoever gets or gives up a token of a user on a Mastodon server reserves
-- that for a while: the server gives the same token out again, so one that
-- is about to be revoked could just be in use anew.
CREATE TABLE oauth_reservations (
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    origin text NOT NULL,
    -- Made up by whoever holds it.
    claim uuid NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (owner_id, origin)
);
