-- name: ClaimSubmission :execrows
-- Of several requests with one key, one gets a row. The others wait until
-- it is committed.
INSERT INTO submissions (connection_id, key_hash, content_hash)
VALUES (@connection_id, @key_hash, @content_hash)
ON CONFLICT DO NOTHING;

-- name: GetSubmission :one
-- One that is older than what sending can take was cut off, so nobody knows
-- what became of it.
SELECT
    content_hash,
    note_id,
    (outcome_unknown OR created_at < now() - @sending::interval)::boolean AS unknown
FROM submissions
WHERE connection_id = @connection_id AND key_hash = @key_hash;

-- name: FinishSubmission :exec
UPDATE submissions
SET note_id = @note_id, outcome_unknown = @outcome_unknown
WHERE connection_id = @connection_id AND key_hash = @key_hash;

-- name: ReleaseSubmission :exec
DELETE FROM submissions WHERE connection_id = @connection_id AND key_hash = @key_hash;

-- name: DeleteOldSubmissions :exec
DELETE FROM submissions WHERE created_at < now() - @kept::interval;
