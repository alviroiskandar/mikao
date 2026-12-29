package service

import (
	"context"
	"errors"
	"time"
	"uuid"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/misskey"
)

// A connection stops being usable in DisableConnection, RemoveConnection,
// DeleteUser, AbandonEncryptionKey and markRefused, and its key changes in
// replaceKey. Each of them calls endsAccess or mayHaveEnded, since a running
// server may hold a stream of Misskey open with the key.

// DisableConnection keeps a connection from being used, until whoever did
// it enables it. The owner acts as the owner, anybody else as an
// administrator.
func (s *Service) DisableConnection(ctx context.Context, actor Actor, id uuid.UUID) (Connection, error) {
	return s.changeConnection(ctx, actor, id, func(op *operation, c ownedConnection) (ownedConnection, error) {
		byOwner, byAdministrator := c.DisabledByOwner, c.DisabledByAdministrator
		if op.mayManage(c.owner) {
			byAdministrator = true
		} else {
			byOwner = true
		}
		return op.setDisabled(ctx, c, byOwner, byAdministrator, ActionConnectionDisable)
	})
}

// EnableConnection reverses DisableConnection. An administrator cannot
// undo what the owner did, nor the owner what an administrator did. The
// command line undoes both.
func (s *Service) EnableConnection(ctx context.Context, actor Actor, id uuid.UUID) (Connection, error) {
	return s.changeConnection(ctx, actor, id, func(op *operation, c ownedConnection) (ownedConnection, error) {
		manages, uses := op.mayManage(c.owner), op.mayUse(c.OwnerID)
		if c.DisabledByAdministrator && !manages {
			return ownedConnection{}, ErrDisabledByAdministrator
		}
		if c.DisabledByOwner && !c.DisabledByAdministrator && !uses {
			return ownedConnection{}, ErrNotAllowed
		}
		return op.setDisabled(ctx, c, c.DisabledByOwner && !uses, false, ActionConnectionEnable)
	})
}

func (op *operation) setDisabled(ctx context.Context, c ownedConnection, byOwner, byAdministrator bool, action Action) (ownedConnection, error) {
	if byOwner == c.DisabledByOwner && byAdministrator == c.DisabledByAdministrator {
		return c, nil
	}
	changed, err := op.SetConnectionDisabled(ctx, db.SetConnectionDisabledParams{
		ID: c.ID, ByOwner: byOwner, ByAdministrator: byAdministrator,
	})
	if err != nil {
		return ownedConnection{}, connectionWriteError(err)
	}
	c.Connection = changed
	op.endsAccess(c.OwnerID)
	return c, op.record(ctx, action, &c.ID, c.address(), c.details())
}

// changeConnection runs an operation on a connection that the actor may
// see. change returns the connection as it is afterwards.
func (s *Service) changeConnection(ctx context.Context, actor Actor, id uuid.UUID, change func(*operation, ownedConnection) (ownedConnection, error)) (Connection, error) {
	var c ownedConnection
	err := s.change(ctx, actor, func(op *operation) (err error) {
		c, err = op.lockConnection(ctx, id)
		if err != nil {
			return err
		}
		c, err = change(op, c)
		return err
	})
	if err != nil {
		return Connection{}, err
	}
	return c.present(), nil
}

// useConnection calls use with the account of a connection. Whatever is
// done with a Misskey account goes through here: only its owner and the
// command line may, and only while the connection is active. For others
// it does not exist, even if they may manage it.
//
// action says what is done, for the audit log. Only the command line's
// use is recorded, before it happens. If Misskey refuses the key, the
// connection becomes invalid.
func (s *Service) useConnection(ctx context.Context, actor Actor, id uuid.UUID, action Action, use func(context.Context, *activeAccount) error) error {
	c, err := s.beginUse(ctx, actor, id, action, ownedConnection.usable)
	if err != nil {
		return err
	}
	account, err := s.activeAccount(c.Connection)
	if err != nil {
		return err
	}
	err = use(ctx, account)
	if errors.Is(err, misskey.ErrKeyRefused) {
		return errors.Join(err, s.markRefused(ctx, c.Connection))
	}
	return err
}

func (s *Service) beginUse(ctx context.Context, actor Actor, id uuid.UUID, action Action, check func(ownedConnection) error) (ownedConnection, error) {
	run := s.read
	if actor.kind == KindCommandLine {
		run = s.change
	}
	var c ownedConnection
	err := run(ctx, actor, func(op *operation) (err error) {
		c, err = op.connection(ctx, id)
		if err != nil {
			return err
		}
		if !op.mayUse(c.OwnerID) {
			return ErrNotFound
		}
		if err := check(c); err != nil {
			return err
		}
		if err := Software(c.Software).abilities().allow(action); err != nil {
			return err
		}
		if err := c.present().approved(action); err != nil {
			return err
		}
		if actor.kind != KindCommandLine {
			return nil
		}
		return op.record(ctx, action, &c.ID, c.address(), c.details())
	})
	return c, err
}

// enabled returns an error if the connection is disabled.
func (c ownedConnection) enabled() error {
	switch {
	case c.DisabledByAdministrator:
		return ErrDisabledByAdministrator
	case c.DisabledByOwner:
		return ErrDisabled
	}
	return nil
}

// usable returns an error unless the connection is active.
func (c ownedConnection) usable() error {
	if err := c.enabled(); err != nil {
		return err
	}
	if c.KeyRefused {
		return ErrKeyInvalid
	}
	return nil
}

// afterwards is how long something may take that must be finished even if
// the caller has given up.
const afterwards = 20 * time.Second

func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), afterwards)
}

// markRefused makes a connection invalid, unless it has got another key
// since it was read.
func (s *Service) markRefused(ctx context.Context, c db.Connection) error {
	ctx, cancel := detached(ctx)
	defer cancel()
	err := db.New(s.pool).MarkKeyRefused(ctx, db.MarkKeyRefusedParams{ID: c.ID, KeyGeneration: c.KeyGeneration})
	if err != nil {
		return connectionWriteError(err)
	}
	s.access.mayHaveEnded(ctx, c.OwnerID)
	return nil
}

// CheckConnection asks the server again about the account and what the
// key allows. If the key is refused, that is no error: the connection is
// invalid then. One that was invalid becomes active if its key works.
func (s *Service) CheckConnection(ctx context.Context, actor Actor, id uuid.UUID) (Connection, error) {
	c, err := s.beginUse(ctx, actor, id, ActionConnectionCheck, ownedConnection.enabled)
	if err != nil {
		return Connection{}, err
	}
	server, err := s.keyClient(ctx, c.Connection)
	if err != nil {
		return Connection{}, err
	}
	account, err := s.inspect(ctx, server)
	switch {
	case errors.Is(err, misskey.ErrKeyRefused),
		// Only a server that began anew has given the key to another one.
		err == nil && account.id != c.RemoteID:
		if err := s.markRefused(ctx, c.Connection); err != nil {
			return Connection{}, err
		}
	case err != nil:
		return Connection{}, err
	default:
		err := db.New(s.pool).UpdateCheckedConnection(ctx, db.UpdateCheckedConnectionParams{
			ID:                 id,
			KeyGeneration:      c.KeyGeneration,
			Username:           account.username,
			DisplayName:        account.displayName,
			AvatarUrl:          account.avatarURL,
			PermissionsGranted: permissionNames(account.permissions.Granted),
			PermissionsMissing: permissionNames(account.permissions.Missing),
			PermissionsUnknown: permissionNames(account.permissions.Unknown),
		})
		if err != nil {
			return Connection{}, connectionWriteError(err)
		}
	}
	// As it is now, whatever else has changed it.
	return s.GetConnection(ctx, actor, id)
}

// ReplaceKey gives a connection another key for the same account. It is
// valid afterwards, but stays disabled if it was. The key it had is
// revoked on the server, unless it is the same.
func (s *Service) ReplaceKey(ctx context.Context, actor Actor, id uuid.UUID, key config.Secret) (Revocation, error) {
	token, err := parseKey(key)
	if err != nil {
		return Revocation{}, err
	}
	c, err := s.replaceable(ctx, actor, id)
	if err != nil {
		return Revocation{}, err
	}
	if Software(c.Software) == SoftwareMastodon {
		return Revocation{}, errNoTokens
	}
	origin, err := s.origin(c.Connection)
	if err != nil {
		return Revocation{}, err
	}
	account, err := s.inspect(ctx, s.clientFor(c.OwnerID, origin, token))
	if err != nil {
		return Revocation{}, keyError(err)
	}
	return s.replaceKey(ctx, actor, id, newKey{key: token, software: SoftwareMisskey, by: "key"}, account)
}

// replaceable returns a connection whose key the actor may replace.
func (s *Service) replaceable(ctx context.Context, actor Actor, id uuid.UUID) (c ownedConnection, err error) {
	err = s.read(ctx, actor, func(op *operation) error {
		c, err = op.connection(ctx, id)
		if err != nil {
			return err
		}
		return op.checkReplaceable(c)
	})
	return c, err
}

func (op *operation) checkReplaceable(c ownedConnection) error {
	if !op.mayUse(c.OwnerID) {
		return ErrNotAllowed
	}
	if c.DisabledByAdministrator && !op.mayManage(c.owner) {
		return ErrDisabledByAdministrator
	}
	return nil
}

func (s *Service) replaceKey(ctx context.Context, actor Actor, id uuid.UUID, key newKey, account remoteAccount) (Revocation, error) {
	encrypted, err := s.encryptKey(id, key.key)
	if err != nil {
		return Revocation{}, err
	}
	var before db.Connection
	after, err := s.changeConnection(ctx, actor, id, func(op *operation, c ownedConnection) (ownedConnection, error) {
		if err := op.checkReplaceable(c); err != nil {
			return ownedConnection{}, err
		}
		if account.id != c.RemoteID || string(key.software) != c.Software {
			return ownedConnection{}, ErrOtherAccount
		}
		before = c.Connection
		c.Connection, err = op.ReplaceConnectionKey(ctx, db.ReplaceConnectionKeyParams{
			ID:                 id,
			EncryptedKey:       encrypted.Data,
			EncryptionKeyID:    encrypted.KeyID,
			AppID:              key.app,
			Username:           account.username,
			DisplayName:        account.displayName,
			AvatarUrl:          account.avatarURL,
			PermissionsGranted: permissionNames(account.permissions.Granted),
			PermissionsMissing: permissionNames(account.permissions.Missing),
			PermissionsUnknown: permissionNames(account.permissions.Unknown),
		})
		if err != nil {
			return ownedConnection{}, connectionWriteError(err)
		}
		op.endsAccess(c.OwnerID)
		details := c.details()
		details["by"] = key.by
		return c, op.record(ctx, ActionConnectionReplaceKey, &c.ID, c.address(), details)
	})
	if err != nil {
		return Revocation{}, err
	}
	result := Revocation{Connection: after}
	if old, err := s.decryptKey(before); err != nil || old.Reveal() != key.key.Reveal() {
		result.Err = s.revoke(ctx, before)
	}
	return result, nil
}
