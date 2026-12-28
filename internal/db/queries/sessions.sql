-- name: CreateSession :exec
INSERT INTO sessions (id, user_id, token_hash, generation, address, user_agent, expires_at)
VALUES (@id, @user_id, @token_hash, @generation, @address, @user_agent, now() + @max_idle::interval);

-- name: GetSession :one
-- Finds the session only while it is valid. It is stale if its last use
-- has to be written again.
SELECT
    sessions.id,
    (sessions.last_used_at < now() - @written_every::interval)::boolean AS stale,
    sqlc.embed(users)
FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = @token_hash
    AND sessions.expires_at > now()
    AND sessions.generation = users.session_generation
    AND NOT users.disabled;

-- name: UseSession :exec
-- Of several requests at once, the first writes and the others do not.
UPDATE sessions
SET last_used_at = now(), address = @address, user_agent = @user_agent,
    expires_at = LEAST(created_at + @max_age::interval, now() + @max_idle::interval)
WHERE id = @id AND last_used_at < now() - @written_every::interval;

-- name: ListSessions :many
SELECT sessions.* FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.user_id = @user_id
    AND sessions.expires_at > now()
    AND sessions.generation = users.session_generation
    AND NOT users.disabled
ORDER BY sessions.last_used_at DESC, sessions.id DESC;

-- name: DeleteSession :execrows
DELETE FROM sessions WHERE id = @id AND user_id = @user_id;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = @user_id AND id <> @kept;

-- name: DeleteOldestSessions :exec
-- Keeps the sessions of a user that were used last.
DELETE FROM sessions WHERE id IN (
    SELECT s.id FROM sessions AS s
    WHERE s.user_id = @user_id
    ORDER BY s.last_used_at DESC, s.id DESC
    OFFSET @kept::int
);

-- name: DeleteEndedSessions :exec
DELETE FROM sessions USING users
WHERE users.id = sessions.user_id
    AND (sessions.expires_at <= now() OR sessions.generation <> users.session_generation);

-- name: AddKnownBrowser :exec
INSERT INTO known_browsers (token_hash, user_id, expires_at)
VALUES (@token_hash, @user_id, now() + @max_age::interval);

-- name: IsKnownBrowser :one
SELECT EXISTS (
    SELECT FROM known_browsers
    JOIN users ON users.id = known_browsers.user_id
    WHERE known_browsers.token_hash = @token_hash
        AND known_browsers.expires_at > now()
        AND lower(users.name COLLATE "C") = lower(@name::text COLLATE "C")
);

-- name: DeleteKnownBrowser :exec
DELETE FROM known_browsers WHERE token_hash = @token_hash AND user_id = @user_id;

-- name: DeleteOtherKnownBrowsers :exec
DELETE FROM known_browsers WHERE user_id = @user_id AND token_hash <> @kept;

-- name: DeleteOldestKnownBrowsers :exec
DELETE FROM known_browsers WHERE token_hash IN (
    SELECT b.token_hash FROM known_browsers AS b
    WHERE b.user_id = @user_id
    ORDER BY b.expires_at DESC
    OFFSET @kept::int
);

-- name: DeleteExpiredKnownBrowsers :exec
DELETE FROM known_browsers WHERE expires_at <= now();
