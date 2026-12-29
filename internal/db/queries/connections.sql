-- name: CreateConnection :one
INSERT INTO connections (
    id, owner_id, origin, remote_id, username, display_name, avatar_url,
    encrypted_key, encryption_key_id,
    permissions_granted, permissions_missing, permissions_unknown,
    software, app_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING *;

-- name: LockNewConnections :exec
-- Makes an owner's new connections happen one after the other, until the
-- end of the transaction. Locking the user would not do: the acting user
-- is locked for sharing already, so that two would block each other.
SELECT pg_advisory_xact_lock(hashtextextended('new connection of ' || @owner_id::uuid, 0));

-- name: CountConnectionsOf :one
SELECT count(*) FROM connections WHERE owner_id = $1;

-- name: ListConnectionIDs :many
SELECT id FROM connections WHERE owner_id = $1;

-- name: GetConnection :one
SELECT * FROM connections WHERE id = $1;

-- name: GetConnectionForUpdate :one
SELECT * FROM connections WHERE id = $1 FOR UPDATE;

-- name: GetConnectionForShare :one
-- It does not change before the end of the transaction.
SELECT * FROM connections WHERE id = $1 FOR SHARE;

-- name: FindConnections :many
-- Several users may have connected the account.
SELECT * FROM connections
WHERE host = @host
    AND lower(username COLLATE "C") = lower(@username::text COLLATE "C")
    AND (sqlc.narg(owner_id)::uuid IS NULL OR owner_id = sqlc.narg(owner_id))
ORDER BY id
LIMIT 2;

-- name: ListConnections :many
SELECT sqlc.embed(connections), users.name AS owner_name
FROM connections
JOIN users ON users.id = connections.owner_id
WHERE users.role = ANY(@roles::text[])
    AND (sqlc.narg(owner_id)::uuid IS NULL OR connections.owner_id = sqlc.narg(owner_id))
    AND (sqlc.narg(after)::uuid IS NULL OR connections.id > sqlc.narg(after))
ORDER BY connections.id
LIMIT @max_rows;

-- name: SetConnectionDisabled :one
UPDATE connections
SET disabled_by_owner = @by_owner, disabled_by_administrator = @by_administrator
WHERE id = @id
RETURNING *;

-- name: UpdateCheckedConnection :exec
-- Does nothing if the key has been replaced since it was checked.
UPDATE connections
SET username = @username, display_name = @display_name, avatar_url = @avatar_url,
    permissions_granted = @permissions_granted,
    permissions_missing = @permissions_missing,
    permissions_unknown = @permissions_unknown,
    key_refused = false, checked_at = now()
WHERE id = @id AND key_generation = @key_generation;

-- name: ReplaceConnectionKey :one
UPDATE connections
SET encrypted_key = @encrypted_key, encryption_key_id = @encryption_key_id,
    app_id = @app_id,
    key_generation = key_generation + 1,
    username = @username, display_name = @display_name, avatar_url = @avatar_url,
    permissions_granted = @permissions_granted,
    permissions_missing = @permissions_missing,
    permissions_unknown = @permissions_unknown,
    key_refused = false, checked_at = now()
WHERE id = @id
RETURNING *;

-- name: MarkKeyRefused :exec
-- Does nothing if the key has been replaced since it was refused.
UPDATE connections SET key_refused = true
WHERE id = @id AND key_generation = @key_generation;

-- name: DeleteConnection :exec
DELETE FROM connections WHERE id = $1;

-- name: LockConnectionsOf :exec
-- In the order in which ListConnectionsToEncrypt locks them, so that the
-- two cannot block each other.
SELECT FROM connections WHERE owner_id = $1 ORDER BY id FOR UPDATE;

-- name: DeleteConnectionsOf :many
DELETE FROM connections WHERE owner_id = $1
RETURNING *;

-- name: CountEncryptionKeys :many
-- A key that Misskey refused is of no use, so nobody misses it if it can
-- no longer be decrypted.
SELECT encryption_key_id,
    count(*) FILTER (WHERE of = 'connection') AS connections,
    count(*) FILTER (WHERE of = 'connection' AND NOT key_refused) AS usable,
    count(*) FILTER (WHERE of = 'user') AS totp_users,
    count(*) FILTER (WHERE of = 'app') AS apps
FROM (
    SELECT encryption_key_id, 'connection' AS of, key_refused FROM connections
    UNION ALL
    SELECT encryption_key_id, 'user', false FROM totp_secrets
    UNION ALL
    SELECT encryption_key_id, 'app', false FROM oauth_apps
) AS encrypted
GROUP BY encryption_key_id
ORDER BY encryption_key_id;

-- name: ListConnectionsToEncrypt :many
SELECT id, encrypted_key, encryption_key_id FROM connections
WHERE encryption_key_id <> @current
ORDER BY id
FOR UPDATE;

-- name: EncryptConnection :exec
UPDATE connections
SET encrypted_key = @encrypted_key, encryption_key_id = @encryption_key_id
WHERE id = @id;

-- name: AbandonEncryptionKey :execrows
UPDATE connections SET key_refused = true
WHERE encryption_key_id = $1 AND NOT key_refused;

-- name: CreateMiAuthSession :exec
INSERT INTO miauth_sessions (session_hash, owner_id, origin, connection_id, expires_at)
VALUES (@session_hash, @owner_id, @origin, @connection_id, now() + @max_age::interval);

-- name: TakeMiAuthSession :one
DELETE FROM miauth_sessions
WHERE session_hash = @session_hash AND owner_id = @owner_id AND expires_at > now()
RETURNING *;

-- name: DeleteExpiredMiAuthSessions :exec
DELETE FROM miauth_sessions WHERE expires_at <= now();

-- name: DeleteOldestMiAuthSessions :exec
-- Keeps the latest ones of a user.
DELETE FROM miauth_sessions WHERE session_hash IN (
    SELECT m.session_hash FROM miauth_sessions AS m
    WHERE m.owner_id = @owner_id
    ORDER BY m.expires_at DESC
    OFFSET @kept::int
);

-- name: ListConnectionsAt :many
-- Those of an owner on one server.
SELECT * FROM connections WHERE owner_id = @owner_id AND origin = @origin ORDER BY id;
