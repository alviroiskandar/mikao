-- +goose Up
-- Choices of accounts that somebody has saved, to post from all of them.
CREATE TABLE account_sets (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name text NOT NULL,
    -- How many accounts it was saved with. Those that are removed since are
    -- missing in account_set_members, and their owner has to learn of that.
    saved_with int NOT NULL CHECK (saved_with > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX account_sets_name_idx ON account_sets (owner_id, lower(name));

CREATE TABLE account_set_members (
    set_id uuid NOT NULL REFERENCES account_sets (id) ON DELETE CASCADE,
    connection_id uuid NOT NULL REFERENCES connections (id) ON DELETE CASCADE,
    PRIMARY KEY (set_id, connection_id)
);
CREATE INDEX account_set_members_connection_id_idx ON account_set_members (connection_id);
