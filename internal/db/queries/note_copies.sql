-- name: RecordNoteCopy :exec
INSERT INTO note_copies (connection_id, note_id, crosspost_id)
VALUES (@connection_id, @note_id, @crosspost_id)
ON CONFLICT DO NOTHING;

-- name: ForgetNoteCopy :exec
DELETE FROM note_copies WHERE connection_id = @connection_id AND note_id = @note_id;

-- name: ListOtherCopies :many
-- The notes that were posted together with one. All are of the same user, whom
-- it is asked for all the same.
SELECT sqlc.embed(connections), other.note_id
FROM note_copies AS one
JOIN note_copies AS other ON other.crosspost_id = one.crosspost_id
    AND other.connection_id <> one.connection_id
JOIN connections ON connections.id = other.connection_id
WHERE one.connection_id = @connection_id AND one.note_id = @note_id
    AND connections.owner_id = @owner_id
ORDER BY connections.id;
