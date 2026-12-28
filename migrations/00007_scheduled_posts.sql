-- +goose Up
-- Notes to post later. This row is also the record of posting it: it says
-- 'sending' before the server is asked, and never leaves that state for
-- 'pending' unless the server is known not to have posted it.
CREATE TABLE scheduled_posts (
    id uuid PRIMARY KEY,
    -- Whoever removes a connection removes its posts.
    connection_id uuid NOT NULL REFERENCES connections (id) ON DELETE CASCADE,
    -- SHA-256 of the key of the draft that it was; see submissions.
    key_hash bytea NOT NULL,
    state text NOT NULL
        CHECK (state IN ('pending', 'sending', 'posted', 'failed', 'unknown', 'cancelled')),
    -- What to post. Null once it was posted or cancelled. Not jsonb, which
    -- does not take every character.
    content json CHECK ((content IS NULL) = (state IN ('posted', 'cancelled'))),
    -- The time that somebody has chosen, and when to try next, which is
    -- later after a failure.
    due_at timestamptz NOT NULL,
    next_try_at timestamptz NOT NULL,
    attempts int NOT NULL DEFAULT 0,
    -- Goes up when the content, the time or the outcome changes, so that
    -- nobody decides on what they have not seen.
    version bigint NOT NULL DEFAULT 1,
    -- Made up by whoever prepares or sends it. Only they may write the
    -- outcome, and only as long as it stands here.
    claim uuid,
    -- When the claim was made, or when sending began.
    claimed_at timestamptz NOT NULL DEFAULT now(),
    -- Why it failed, is unknown or has to be tried again, or empty.
    problem text NOT NULL DEFAULT '',
    problem_detail text NOT NULL DEFAULT '',
    -- Misskey's id of the note, or empty as long as it is not known.
    note_id text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    changed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (connection_id, key_hash)
);
CREATE INDEX scheduled_posts_next_try_at_idx ON scheduled_posts (next_try_at) WHERE state = 'pending';
CREATE INDEX scheduled_posts_claimed_at_idx ON scheduled_posts (claimed_at) WHERE state = 'sending';
