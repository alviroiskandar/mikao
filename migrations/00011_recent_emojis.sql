-- +goose Up
-- The emoji that were last used with a connection, the newest first, as the
-- picker offers them: an emoji, or ":name:" for a custom one of the server.
CREATE TABLE recent_emojis (
    connection_id uuid PRIMARY KEY REFERENCES connections (id) ON DELETE CASCADE,
    emojis text[] NOT NULL
);
