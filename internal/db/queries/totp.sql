-- Operations on a user lock the user before the tables here, so that two of
-- them cannot block each other. Those on encryption keys lock no user, and
-- the secrets after the connections, as the deletion of a user does.

-- name: TurnOnTOTP :one
UPDATE users
SET totp = true, session_generation = session_generation + 1
WHERE id = $1
RETURNING *;

-- name: TurnOffTOTP :one
UPDATE users
SET totp = false, session_generation = session_generation + 1
WHERE id = $1
RETURNING *;

-- name: AddTOTPSecret :exec
INSERT INTO totp_secrets (user_id, encrypted_secret, encryption_key_id, last_step)
VALUES (@user_id, @encrypted_secret, @encryption_key_id, @last_step);

-- name: GetTOTPSecretForUpdate :one
-- Of two logins at once, the second waits here and then sees which code
-- the first has used.
SELECT * FROM totp_secrets WHERE user_id = $1 FOR UPDATE;

-- name: TOTPSecretExists :one
SELECT EXISTS (SELECT FROM totp_secrets WHERE user_id = $1);

-- name: UseTOTPStep :exec
UPDATE totp_secrets SET last_step = @last_step WHERE user_id = @user_id;

-- name: DeleteTOTPSecret :exec
DELETE FROM totp_secrets WHERE user_id = $1;

-- name: ListTOTPSecretsToEncrypt :many
SELECT user_id, encrypted_secret, encryption_key_id FROM totp_secrets
WHERE encryption_key_id <> @current
ORDER BY user_id
FOR UPDATE;

-- name: EncryptTOTPSecret :exec
UPDATE totp_secrets
SET encrypted_secret = @encrypted_secret, encryption_key_id = @encryption_key_id
WHERE user_id = @user_id;

-- name: AbandonTOTPSecrets :execrows
-- The users still need a second step, for which they have their recovery
-- codes.
DELETE FROM totp_secrets WHERE encryption_key_id = $1;

-- name: AddRecoveryCodes :exec
INSERT INTO recovery_codes (user_id, code_hash)
SELECT @user_id, unnest(@code_hashes::bytea[]);

-- name: UseRecoveryCode :execrows
-- Of two logins at once with the same code, one deletes it.
DELETE FROM recovery_codes WHERE user_id = @user_id AND code_hash = @code_hash;

-- name: CountRecoveryCodes :one
SELECT count(*) FROM recovery_codes WHERE user_id = $1;

-- name: DeleteRecoveryCodes :exec
DELETE FROM recovery_codes WHERE user_id = $1;
