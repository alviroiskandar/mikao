-- name: AddAuditEntry :exec
INSERT INTO audit_log (
    id, actor_kind, actor_id, actor_name,
    action, subject_id, subject_name, details
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);
