-- +goose Up
-- Notes that somebody asked to post, so that asking again does not post a
-- second one. A row is committed before the server is asked, and deleted if
-- the server refuses.
CREATE TABLE submissions (
    connection_id uuid NOT NULL REFERENCES connections (id) ON DELETE CASCADE,
    -- SHA-256 of a random key that whoever asks has made up for this note.
    key_hash bytea NOT NULL,
    -- An HMAC of the content under that key, which is not stored: nobody
    -- can find out from here what was posted.
    content_hash bytea NOT NULL,
    -- Misskey's id of the note, or empty as long as it is not known.
    note_id text NOT NULL DEFAULT '',
    outcome_unknown boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (connection_id, key_hash)
);
CREATE INDEX submissions_created_at_idx ON submissions (created_at);
