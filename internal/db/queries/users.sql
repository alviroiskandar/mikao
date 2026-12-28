-- name: LockUsers :exec
-- Makes changes to users happen one after the other, until the end of
-- the transaction. Reading them is not held up.
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserForShare :one
-- Changes to this user wait until the end of the transaction, and this
-- waits for one that is under way.
SELECT * FROM users WHERE id = $1 FOR SHARE;

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: GetUserByName :one
SELECT * FROM users
WHERE lower(name COLLATE "C") = lower(@name::text COLLATE "C");

-- name: ListUsers :many
SELECT * FROM users
WHERE role = ANY(@roles::text[])
    AND lower(name COLLATE "C") > lower(@after::text COLLATE "C")
ORDER BY lower(name COLLATE "C")
LIMIT @max_rows;

-- name: SuperadminExists :one
SELECT EXISTS (SELECT FROM users WHERE role = 'superadmin');

-- name: OtherEnabledSuperadminExists :one
SELECT EXISTS (
    SELECT FROM users
    WHERE role = 'superadmin' AND NOT disabled AND id <> $1
);

-- name: CreateUser :one
INSERT INTO users (id, name, role, password_hash)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: RenameUser :one
UPDATE users SET name = $2 WHERE id = $1
RETURNING *;

-- name: EnableUser :one
UPDATE users SET disabled = false WHERE id = $1
RETURNING *;

-- name: DisableUser :one
UPDATE users
SET disabled = true, session_generation = session_generation + 1
WHERE id = $1
RETURNING *;

-- name: ChangeUserRole :one
UPDATE users
SET role = $2, session_generation = session_generation + 1
WHERE id = $1
RETURNING *;

-- name: ChangeUserPassword :one
UPDATE users
SET password_hash = $2, session_generation = session_generation + 1
WHERE id = $1
RETURNING *;

-- name: UpgradePasswordHash :exec
-- Replaces a hash by a new one of the same password. Does nothing if the
-- password has been changed in the meantime.
UPDATE users SET password_hash = @new_hash
WHERE id = @id AND password_hash = @old_hash;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = $1;
