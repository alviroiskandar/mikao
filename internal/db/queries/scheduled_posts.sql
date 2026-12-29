-- name: LockNewScheduledPosts :exec
-- Makes an owner's new scheduled posts happen one after the other, until
-- the end of the transaction, like LockNewConnections.
SELECT pg_advisory_xact_lock(hashtextextended('new scheduled post of ' || @owner_id::uuid, 0));

-- name: CountScheduledPostsOf :one
-- Counts those of a user that still have a text.
SELECT count(*) FROM scheduled_posts
JOIN connections ON connections.id = scheduled_posts.connection_id
WHERE connections.owner_id = $1 AND scheduled_posts.content IS NOT NULL;

-- name: CountScheduledPostsFor :one
SELECT count(*) FROM scheduled_posts WHERE connection_id = $1 AND content IS NOT NULL;

-- name: CountScheduledProblems :many
-- Counts those that wait for a decision of the owner, and those that were
-- posted with a problem that the owner has not confirmed to know.
SELECT scheduled_posts.connection_id, count(*) AS problems FROM scheduled_posts
JOIN connections ON connections.id = scheduled_posts.connection_id
WHERE connections.owner_id = @owner_id
    AND (scheduled_posts.state IN ('failed', 'unknown')
        OR scheduled_posts.state = 'posted' AND scheduled_posts.problem <> ''
        OR scheduled_posts.state = 'sending' AND scheduled_posts.claimed_at < now() - @sending::interval)
GROUP BY scheduled_posts.connection_id;

-- name: CreateScheduledPost :one
INSERT INTO scheduled_posts (id, connection_id, key_hash, state, content, due_at, next_try_at)
VALUES (@id, @connection_id, @key_hash, 'pending', @content, @due_at, @due_at)
RETURNING *;

-- name: FindScheduledPostByKey :one
SELECT * FROM scheduled_posts WHERE connection_id = @connection_id AND key_hash = @key_hash;

-- name: GetScheduledPost :one
-- One that is abandoned was being sent by a process that has ended. Nobody
-- knows what became of it, even if no scheduler has written that down yet.
SELECT sqlc.embed(scheduled_posts),
    (state = 'sending' AND claimed_at < now() - @sending::interval)::boolean AS abandoned
FROM scheduled_posts
WHERE id = @id AND connection_id = @connection_id;

-- name: GetScheduledPostForUpdate :one
SELECT sqlc.embed(scheduled_posts),
    (state = 'sending' AND claimed_at < now() - @sending::interval)::boolean AS abandoned
FROM scheduled_posts
WHERE id = @id AND connection_id = @connection_id
FOR UPDATE;

-- name: ListScheduledPosts :many
SELECT sqlc.embed(scheduled_posts),
    (state = 'sending' AND claimed_at < now() - @sending::interval)::boolean AS abandoned
FROM scheduled_posts
WHERE connection_id = @connection_id AND content IS NOT NULL
ORDER BY due_at, id;

-- name: ListPostedLately :many
-- First those with a problem that the owner has not confirmed to know, as
-- they are counted until then.
SELECT * FROM scheduled_posts
WHERE connection_id = @connection_id AND state = 'posted'
ORDER BY problem <> '' DESC, changed_at DESC, id DESC
LIMIT @max_rows;

-- name: ChangeScheduledPost :one
-- What the owner decides. Whoever had a claim has lost it.
UPDATE scheduled_posts
SET state = @state, content = @content, due_at = @due_at, next_try_at = @due_at,
    attempts = 0, version = version + 1, claim = NULL,
    problem = '', problem_detail = '',
    -- That of a posted one is the time of posting.
    changed_at = CASE WHEN scheduled_posts.state = 'posted' THEN changed_at ELSE now() END
WHERE id = @id
RETURNING *;

-- name: ReserveScheduledPost :one
-- Finds the first one that is due and may be sent now. It stays 'pending'
-- while it is prepared, and somebody else takes it if that takes too long.
UPDATE scheduled_posts
SET claim = @claim, claimed_at = now(), attempts = attempts + 1
WHERE id = (
    SELECT due.id FROM scheduled_posts AS due
    JOIN connections ON connections.id = due.connection_id
    JOIN users ON users.id = connections.owner_id
    WHERE due.state = 'pending'
        AND due.next_try_at <= now()
        AND due.due_at >= now() - @sent_within::interval
        AND (due.claim IS NULL OR due.claimed_at < now() - @reserved::interval)
        AND NOT (users.disabled OR connections.disabled_by_owner
            OR connections.disabled_by_administrator OR connections.key_refused)
        AND connections.id <> ALL(@busy_connections::uuid[])
        AND connections.owner_id <> ALL(@busy_owners::uuid[])
        AND connections.origin <> ALL(@busy_servers::text[])
    ORDER BY due.due_at, due.id
    LIMIT 1
    FOR UPDATE OF due SKIP LOCKED
)
RETURNING *;

-- name: BeginSendingScheduledPost :execrows
-- Not now(), as the transaction may have waited for another one.
UPDATE scheduled_posts
SET state = 'sending', claimed_at = clock_timestamp(), changed_at = now()
WHERE id = @id AND claim = @claim AND state = 'pending'
    AND due_at >= now() - @sent_within::interval;

-- name: FinishScheduledPost :one
-- Does nothing if the claim is lost, and returns 0. It also writes down which
-- notes belong together, as the posts are forgotten after a week.
WITH finished AS (
    UPDATE scheduled_posts
    SET state = @state::text, note_id = @note_id, problem = @problem, problem_detail = @problem_detail,
        content = CASE WHEN @state::text = 'posted' THEN NULL ELSE content END,
        version = version + 1, changed_at = now()
    WHERE id = @id AND claim = @claim AND state = ANY(@from_states::text[])
    RETURNING connection_id, note_id, crosspost_id, state
), recorded AS (
    INSERT INTO note_copies (connection_id, note_id, crosspost_id)
    SELECT connection_id, note_id, crosspost_id FROM finished
    WHERE state = 'posted' AND note_id <> '' AND crosspost_id IS NOT NULL
    ON CONFLICT DO NOTHING
)
SELECT count(*) FROM finished;

-- name: PostponeScheduledPost :execrows
-- For one that was not sent for certain. Does nothing if the claim is lost.
UPDATE scheduled_posts
SET state = 'pending', claim = NULL, next_try_at = now() + @wait::interval,
    problem = @problem, problem_detail = '', changed_at = now()
WHERE id = @id AND claim = @claim AND state IN ('pending', 'sending');

-- name: HoldScheduledPosts :exec
-- The server's limit is one for the whole account.
UPDATE scheduled_posts SET next_try_at = now() + @wait::interval, problem = 'rate_limited'
WHERE connection_id = @connection_id AND state = 'pending' AND claim IS NULL
    AND next_try_at < now() + @wait::interval;

-- name: GiveUpAbandonedScheduledPosts :execrows
-- Keeps the claim: a sender that was only slow may still tell the outcome.
UPDATE scheduled_posts
SET state = 'unknown', problem = 'interrupted', problem_detail = '',
    version = version + 1, changed_at = now()
WHERE state = 'sending' AND claimed_at < now() - @sending::interval;

-- name: FailMissedScheduledPosts :execrows
UPDATE scheduled_posts
SET state = 'failed', claim = NULL, version = version + 1, changed_at = now(),
    problem = CASE
        WHEN users.disabled OR connections.disabled_by_owner
            OR connections.disabled_by_administrator OR connections.key_refused THEN 'account_unusable'
        WHEN scheduled_posts.problem <> '' THEN scheduled_posts.problem
        ELSE 'missed'
    END
FROM connections
JOIN users ON users.id = connections.owner_id
WHERE connections.id = scheduled_posts.connection_id
    AND scheduled_posts.state = 'pending'
    AND scheduled_posts.due_at < now() - @sent_within::interval
    AND (scheduled_posts.claim IS NULL OR scheduled_posts.claimed_at < now() - @reserved::interval);

-- name: DeleteOldScheduledPosts :exec
DELETE FROM scheduled_posts
WHERE state IN ('posted', 'cancelled') AND changed_at < now() - @kept::interval;

-- name: SetCrosspostOf :exec
UPDATE scheduled_posts SET crosspost_id = @crosspost_id::uuid WHERE id = ANY(@ids::uuid[]);

-- name: ListTogether :many
-- The posts of some groups, with their accounts.
SELECT sqlc.embed(scheduled_posts), connections.username, connections.host,
    (scheduled_posts.state = 'sending' AND scheduled_posts.claimed_at < now() - @sending::interval)::boolean AS abandoned
FROM scheduled_posts
JOIN connections ON connections.id = scheduled_posts.connection_id
WHERE scheduled_posts.crosspost_id = ANY(@crosspost_ids::uuid[])
ORDER BY scheduled_posts.crosspost_id, connections.id;
