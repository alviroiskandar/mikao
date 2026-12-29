-- +goose Up
-- What the posts that were scheduled together have in common, or null. Each
-- is sent for itself; this is only for showing and changing them together.
ALTER TABLE scheduled_posts ADD COLUMN crosspost_id uuid;
CREATE INDEX scheduled_posts_crosspost_id_idx ON scheduled_posts (crosspost_id) WHERE crosspost_id IS NOT NULL;
