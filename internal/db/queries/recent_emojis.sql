-- name: GetRecentEmojis :one
SELECT emojis FROM recent_emojis WHERE connection_id = $1;

-- name: UseEmoji :exec
-- It becomes the first, and those beyond the limit are forgotten.
INSERT INTO recent_emojis AS r (connection_id, emojis)
VALUES (@connection_id, ARRAY[@emoji::text])
ON CONFLICT (connection_id) DO UPDATE
SET emojis = (ARRAY[@emoji::text] || array_remove(r.emojis, @emoji::text))[1:@kept::integer];
