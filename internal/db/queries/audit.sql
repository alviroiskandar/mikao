-- name: AddAuditEntry :exec
INSERT INTO audit_log (
    id, actor_kind, actor_id, actor_name,
    action, subject_id, subject_name, details
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListAuditEntries :many
-- Newest first, since the ids begin with the time.
SELECT * FROM audit_log
WHERE sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)
ORDER BY id DESC
LIMIT @max_rows;
