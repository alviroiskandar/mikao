-- name: LockSettings :exec
-- Makes changes to settings happen one after the other, until the end of
-- the transaction. Reading them is not held up. A row lock would not do:
-- a setting with its default has no row.
LOCK TABLE settings IN SHARE ROW EXCLUSIVE MODE;

-- name: GetSetting :one
SELECT value FROM settings WHERE name = $1;

-- name: StoreSetting :exec
INSERT INTO settings (name, value) VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE SET value = excluded.value;

-- name: DeleteSetting :exec
DELETE FROM settings WHERE name = $1;
