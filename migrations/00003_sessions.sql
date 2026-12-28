-- +goose Up
CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 of the token, which only the browser has.
    token_hash bytea NOT NULL UNIQUE,
    -- The session_generation the user had at the login.
    generation bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Written every few minutes at most, with the two columns below.
    last_used_at timestamptz NOT NULL DEFAULT now(),
    address inet NOT NULL,
    user_agent text NOT NULL,
    -- When the session ends if it is not used again.
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

-- Browsers in which a user has logged in before. Failed logins elsewhere
-- cannot keep the user out of these.
CREATE TABLE known_browsers (
    -- SHA-256 of a token of its own, which outlives the sessions.
    token_hash bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX known_browsers_user_id_idx ON known_browsers (user_id);
