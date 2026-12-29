-- +goose Up
-- Which notes of one's accounts are the same cross post. A row is there as long
-- as mikao has not deleted the note, so that all can be deleted together. What
-- the notes say is not here.
CREATE TABLE note_copies (
    connection_id uuid NOT NULL REFERENCES connections (id) ON DELETE CASCADE,
    -- The id of the note on the server of the account.
    note_id text NOT NULL,
    crosspost_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (connection_id, note_id)
);
CREATE INDEX note_copies_crosspost_id_idx ON note_copies (crosspost_id);

-- Those that were scheduled together are known for a week. Of the ones that
-- were posted at once nothing says that they belong together.
INSERT INTO note_copies (connection_id, note_id, crosspost_id)
SELECT connection_id, note_id, crosspost_id FROM scheduled_posts
WHERE crosspost_id IS NOT NULL AND state = 'posted' AND note_id <> ''
ON CONFLICT DO NOTHING;
