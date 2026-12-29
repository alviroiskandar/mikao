-- name: GetColumnLayout :one
SELECT version, layout FROM column_layouts WHERE user_id = $1;

-- name: StoreColumnLayout :execrows
-- Changes nothing if the version is not the one that was seen, which is 0
-- as long as there is none. Of two changes at once, the second waits here and
-- then finds another version.
INSERT INTO column_layouts (user_id, version, layout)
SELECT @user_id, 1, @layout WHERE @seen::bigint = 0
    OR EXISTS (SELECT FROM column_layouts WHERE user_id = @user_id)
ON CONFLICT (user_id) DO UPDATE
SET version = column_layouts.version + 1, layout = excluded.layout
WHERE column_layouts.version = @seen;
