-- +goose Up
-- The system settings that differ from their defaults, which are in
-- internal/service/settings.go. A name that mikao does not know belongs
-- to another version and is left alone.
CREATE TABLE settings (
    name text PRIMARY KEY,
    -- As commands and the audit log write it.
    value text NOT NULL
);
