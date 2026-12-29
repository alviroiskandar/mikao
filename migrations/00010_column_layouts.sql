-- +goose Up
-- How a user has arranged the columns of advanced mode. Who has never
-- done so has no row.
CREATE TABLE column_layouts (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    -- Counts the changes, so that none replaces another one unseen.
    version bigint NOT NULL,
    -- As internal/service/columns.go writes it. It names connections by
    -- their ids, also those that have been removed since.
    layout jsonb NOT NULL
);
