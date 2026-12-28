-- name: FindOAuthApp :one
SELECT * FROM oauth_apps
WHERE owner_id = @owner_id AND origin = @origin AND callback = @callback AND scopes = @scopes;

-- name: GetOAuthApp :one
SELECT * FROM oauth_apps WHERE id = $1;

-- name: CreateOAuthApp :one
INSERT INTO oauth_apps (id, owner_id, origin, callback, scopes, client_id, encrypted_secret, encryption_key_id)
VALUES (@id, @owner_id, @origin, @callback, @scopes, @client_id, @encrypted_secret, @encryption_key_id)
RETURNING *;

-- name: DeleteOAuthApp :exec
DELETE FROM oauth_apps WHERE id = $1;

-- name: DeleteOAuthAppsOf :many
DELETE FROM oauth_apps WHERE owner_id = $1
RETURNING *;

-- name: ListOAuthAppsToEncrypt :many
SELECT id, encrypted_secret, encryption_key_id FROM oauth_apps
WHERE encryption_key_id <> @current
ORDER BY id
FOR UPDATE;

-- name: EncryptOAuthApp :exec
UPDATE oauth_apps
SET encrypted_secret = @encrypted_secret, encryption_key_id = @encryption_key_id
WHERE id = @id;

-- name: AbandonOAuthApps :execrows
DELETE FROM oauth_apps WHERE encryption_key_id = $1;

-- name: CreateOAuthApproval :exec
INSERT INTO oauth_approvals (state_hash, owner_id, app_id, connection_id, encrypted_verifier, encryption_key_id, expires_at)
VALUES (@state_hash, @owner_id, @app_id, @connection_id, @encrypted_verifier, @encryption_key_id, now() + @max_age::interval);

-- name: TakeOAuthApproval :one
DELETE FROM oauth_approvals
WHERE state_hash = @state_hash AND owner_id = @owner_id AND expires_at > now()
RETURNING *;

-- name: DeleteExpiredOAuthApprovals :exec
DELETE FROM oauth_approvals WHERE expires_at <= now();

-- name: DeleteOldestOAuthApprovals :exec
-- Keeps the latest ones of a user.
DELETE FROM oauth_approvals WHERE state_hash IN (
    SELECT a.state_hash FROM oauth_approvals AS a
    WHERE a.owner_id = @owner_id
    ORDER BY a.expires_at DESC
    OFFSET @kept::int
);

-- name: ListOAuthApprovalsToEncrypt :many
SELECT state_hash, encrypted_verifier, encryption_key_id FROM oauth_approvals
WHERE encryption_key_id <> @current
ORDER BY state_hash
FOR UPDATE;

-- name: EncryptOAuthApproval :exec
UPDATE oauth_approvals
SET encrypted_verifier = @encrypted_verifier, encryption_key_id = @encryption_key_id
WHERE state_hash = @state_hash;

-- name: AbandonOAuthApprovals :exec
DELETE FROM oauth_approvals WHERE encryption_key_id = $1;

-- name: ReserveOAuth :execrows
-- Succeeds if nobody has a reservation that still counts.
INSERT INTO oauth_reservations AS r (owner_id, origin, claim, expires_at)
VALUES (@owner_id, @origin, @claim, now() + @lasting::interval)
ON CONFLICT (owner_id, origin) DO UPDATE
SET claim = excluded.claim, expires_at = excluded.expires_at
WHERE r.expires_at <= now();

-- name: EndOAuthReservation :exec
DELETE FROM oauth_reservations WHERE owner_id = @owner_id AND origin = @origin AND claim = @claim;

-- name: ListTokensOn :many
-- The access tokens that a user has on a Mastodon server.
SELECT * FROM connections
WHERE owner_id = @owner_id AND origin = @origin AND software = 'mastodon'
ORDER BY id;
