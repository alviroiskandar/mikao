-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    role text NOT NULL CHECK (role IN ('user', 'admin', 'superadmin')),
    password_hash text NOT NULL,
    disabled boolean NOT NULL DEFAULT false,
    -- Goes up whenever the user's sessions must end. A session is valid
    -- only while it has the same number.
    session_generation bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Names differ in more than case. Without the collation, what lower()
-- does would depend on the locale of the database.
CREATE UNIQUE INDEX users_name_key ON users (lower(name COLLATE "C"));

-- Entries outlive what they are about, so they hold copies of the names
-- and no foreign keys.
CREATE TABLE audit_log (
    id uuid PRIMARY KEY,
    -- Not now(), the start of the transaction, which may then have
    -- waited for another one.
    at timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- user, command_line, ...
    actor_kind text NOT NULL,
    -- Only for the kind user.
    actor_id uuid,
    -- A user's name, or the operating system user of the command line.
    actor_name text NOT NULL,
    -- <kind of the subject>.<what was done>
    action text NOT NULL,
    -- Null if the kind of subject has no ids.
    subject_id uuid,
    subject_name text NOT NULL,
    details jsonb NOT NULL
);
