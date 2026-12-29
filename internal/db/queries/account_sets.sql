-- name: LockNewAccountSets :exec
-- Makes an owner's new sets happen one after the other, until the end of the
-- transaction, like LockNewConnections.
SELECT pg_advisory_xact_lock(hashtextextended('new account set of ' || @owner_id::uuid, 0));

-- name: CountAccountSetsOf :one
SELECT count(*) FROM account_sets WHERE owner_id = $1;

-- name: CreateAccountSet :one
INSERT INTO account_sets (id, owner_id, name, saved_with)
VALUES (@id, @owner_id, @name, cardinality(@connection_ids::uuid[]))
RETURNING *;

-- name: ChangeAccountSet :one
UPDATE account_sets SET name = @name, saved_with = cardinality(@connection_ids::uuid[])
WHERE id = @id
RETURNING *;

-- name: DeleteAccountSet :exec
DELETE FROM account_sets WHERE id = $1;

-- name: GetAccountSetForUpdate :one
SELECT * FROM account_sets WHERE id = $1 FOR UPDATE;

-- name: ListAccountSets :many
SELECT * FROM account_sets WHERE owner_id = $1 ORDER BY lower(name), id;

-- name: FindAccountSets :many
-- Several users may have one with this name.
SELECT * FROM account_sets
WHERE lower(name) = lower(@name::text)
    AND (sqlc.narg(owner_id)::uuid IS NULL OR owner_id = sqlc.narg(owner_id))
ORDER BY id
LIMIT 2;

-- name: AddAccountSetMembers :exec
INSERT INTO account_set_members (set_id, connection_id)
SELECT @set_id, unnest(@connection_ids::uuid[]);

-- name: DeleteAccountSetMembers :exec
DELETE FROM account_set_members WHERE set_id = $1;

-- name: ListAccountSetMembers :many
-- The oldest connection first, like everywhere.
SELECT m.set_id, sqlc.embed(connections)
FROM account_set_members AS m
JOIN connections ON connections.id = m.connection_id
WHERE m.set_id = ANY(@set_ids::uuid[])
ORDER BY m.set_id, connections.id;
