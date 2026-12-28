-- name: AppliedMigrations :many
-- goose adds a row with version 0 when it creates the table.
SELECT version_id
FROM goose_db_version
WHERE is_applied AND version_id > 0
ORDER BY version_id;
