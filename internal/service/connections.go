package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/secret"
)

// ConnectionState says whether a connection can be used.
type ConnectionState string

// The states. If several apply, the first in this order counts.
const (
	// StateDisabled is by an administrator or by the owner.
	StateDisabled ConnectionState = "disabled"
	// StateInvalid means that Misskey refused the key.
	StateInvalid ConnectionState = "invalid"
	StateActive  ConnectionState = "active"
)

// Values returns the states as text, for the TypeScript of the pages.
func (ConnectionState) Values() []string {
	return []string{string(StateDisabled), string(StateInvalid), string(StateActive)}
}

// Party is who disabled a connection.
type Party string

// The parties. An administrator goes before the owner if both did.
const (
	PartyOwner         Party = "owner"
	PartyAdministrator Party = "administrator"
)

// Values returns the parties as text, for the TypeScript of the pages.
func (Party) Values() []string {
	return []string{string(PartyOwner), string(PartyAdministrator)}
}

// Connection joins a user to an account on a Misskey server. It does not
// hold the key.
type Connection struct {
	ID        uuid.UUID
	OwnerID   uuid.UUID
	OwnerName string
	// Origin is the server's URL, such as https://misskey.example.com.
	Origin string
	Host   string
	// RemoteID is Misskey's id of the account.
	RemoteID    string
	Username    string
	DisplayName string // may be empty
	AvatarURL   string // may be empty
	Permissions misskey.KeyPermissions
	Software    Software
	State       ConnectionState
	DisabledBy  Party // empty unless State is StateDisabled
	CreatedAt   time.Time
	// CheckedAt is when the server last described the account and the
	// permissions.
	CheckedAt time.Time
}

// Lacks returns the permissions that mikao has to ask the server for in a new
// approval before it can do what takes them. For a Misskey server it returns
// none: only the server knows, and refuses what a key does not allow.
func (c Connection) Lacks() []misskey.Permission {
	if c.Software != SoftwareMastodon {
		return []misskey.Permission{}
	}
	return append([]misskey.Permission{}, c.Permissions.Missing...)
}

// Address returns <username>@<host>, which is unique among the
// connections of an owner.
func (c Connection) Address() string { return address(c.Username, c.Host) }

func address(username, host string) string { return username + "@" + host }

func newConnection(row db.Connection, ownerName string) Connection {
	c := Connection{
		ID:          row.ID,
		OwnerID:     row.OwnerID,
		OwnerName:   ownerName,
		Origin:      row.Origin,
		Host:        row.Host,
		RemoteID:    row.RemoteID,
		Username:    row.Username,
		DisplayName: row.DisplayName,
		AvatarURL:   row.AvatarUrl,
		Permissions: misskey.KeyPermissions{
			Granted: permissions(row.PermissionsGranted),
			Missing: permissions(row.PermissionsMissing),
			Unknown: permissions(row.PermissionsUnknown),
		},
		Software:  Software(row.Software),
		State:     StateActive,
		CreatedAt: row.CreatedAt,
		CheckedAt: row.CheckedAt,
	}
	if c.Software == SoftwareMastodon {
		c.Permissions = knownPermissions(row.PermissionsGranted)
	}
	switch {
	case row.DisabledByAdministrator:
		c.State, c.DisabledBy = StateDisabled, PartyAdministrator
	case row.DisabledByOwner:
		c.State, c.DisabledBy = StateDisabled, PartyOwner
	case row.KeyRefused:
		c.State = StateInvalid
	}
	return c
}

func permissions(names []string) []misskey.Permission {
	list := make([]misskey.Permission, len(names))
	for i, name := range names {
		list[i] = misskey.Permission(name)
	}
	return list
}

func permissionNames(list []misskey.Permission) []string {
	names := make([]string, len(list))
	for i, p := range list {
		names[i] = string(p)
	}
	return names
}

// ownedConnection is a connection as read in a transaction.
type ownedConnection struct {
	db.Connection
	owner db.User
}

func (c ownedConnection) address() string { return address(c.Username, c.Host) }

func (c ownedConnection) present() Connection { return newConnection(c.Connection, c.owner.Name) }

func (c ownedConnection) details() Details {
	details := Details{"owner": c.owner.Name}
	if c.Software != string(SoftwareMisskey) {
		details["software"] = c.Software
	}
	return details
}

// mayUse reports whether the actor may do with an owner's accounts what
// the owner may.
func (op *operation) mayUse(ownerID uuid.UUID) bool {
	return op.actor.kind == KindCommandLine ||
		op.actor.isUser(ownerID) && op.allowed(authz.UseOwnAccounts, "")
}

// mayManage reports whether the actor may view, disable and remove the
// connections of an owner as an administrator. Nobody is their own, or a
// superadmin could undo what another one has disabled.
func (op *operation) mayManage(owner db.User) bool {
	return !op.actor.isUser(owner.ID) && op.allowed(authz.ManageConnections, owner.Role)
}

// connection returns a connection the actor may see.
func (op *operation) connection(ctx context.Context, id uuid.UUID) (ownedConnection, error) {
	return op.readConnection(ctx, id, op.GetConnection, op.GetUser)
}

// lockConnection is connection for an operation that changes it. Neither
// the connection nor the owner changes before the operation ends.
func (op *operation) lockConnection(ctx context.Context, id uuid.UUID) (ownedConnection, error) {
	return op.readConnection(ctx, id, op.GetConnectionForUpdate, op.GetUserForShare)
}

func (op *operation) readConnection(
	ctx context.Context, id uuid.UUID,
	get func(context.Context, uuid.UUID) (db.Connection, error),
	getUser func(context.Context, uuid.UUID) (db.User, error),
) (ownedConnection, error) {
	// The owner never changes. It is locked before the connection, as
	// DeleteUser does, so that the two cannot block each other.
	found, err := op.GetConnection(ctx, id)
	if err != nil {
		return ownedConnection{}, connectionReadError(err)
	}
	owner, err := getUser(ctx, found.OwnerID)
	if err != nil {
		return ownedConnection{}, connectionReadError(err)
	}
	if !op.mayUse(owner.ID) && !op.mayManage(owner) {
		return ownedConnection{}, ErrNotFound
	}
	c, err := get(ctx, id)
	if err != nil {
		return ownedConnection{}, connectionReadError(err)
	}
	return ownedConnection{c, owner}, nil
}

func connectionReadError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("read the connection: %w", err)
}

// owner returns the user for whom the actor wants to connect an account.
func (op *operation) owner(ctx context.Context, id uuid.UUID, getUser func(context.Context, uuid.UUID) (db.User, error)) (db.User, error) {
	owner, err := getUser(ctx, id)
	if err := op.checkVisible(owner, err); err != nil {
		return db.User{}, err
	}
	if !op.mayUse(id) {
		return db.User{}, ErrNotAllowed
	}
	return owner, nil
}

// GetConnection returns one of the actor's connections, or one that they
// may manage as an administrator.
func (s *Service) GetConnection(ctx context.Context, actor Actor, id uuid.UUID) (Connection, error) {
	var c ownedConnection
	err := s.read(ctx, actor, func(op *operation) (err error) {
		c, err = op.connection(ctx, id)
		return err
	})
	if err != nil {
		return Connection{}, err
	}
	return c.present(), nil
}

// FindConnection is GetConnection for <username>@<host>. A user who names
// no owner means themselves. The command line may name none, which gives
// ErrSeveralOwners if it takes one to tell which connection is meant.
func (s *Service) FindConnection(ctx context.Context, actor Actor, address string, owner *uuid.UUID) (Connection, error) {
	at := strings.LastIndex(address, "@")
	if at < 0 || !usernamePattern.MatchString(address[:at]) {
		return Connection{}, ErrNotFound
	}
	host := strings.ToLower(address[at+1:])
	// It can be written in several ways. If the server is no longer
	// allowed, only the usual one works.
	if s.guard != nil {
		if origin, err := s.guard.Parse(host); err == nil {
			host = origin.Host()
		}
	}
	if !hostPattern.MatchString(host) {
		return Connection{}, ErrNotFound
	}
	if owner == nil && actor.kind == KindUser {
		owner = &actor.userID
	}
	var c ownedConnection
	err := s.read(ctx, actor, func(op *operation) error {
		found, err := op.FindConnections(ctx, db.FindConnectionsParams{
			Host: host, Username: address[:at], OwnerID: owner,
		})
		switch {
		case err != nil:
			return fmt.Errorf("find the connection: %w", err)
		case len(found) == 0:
			return ErrNotFound
		case len(found) > 1:
			return ErrSeveralOwners
		}
		c, err = op.connection(ctx, found[0].ID)
		return err
	})
	if err != nil {
		return Connection{}, err
	}
	return c.present(), nil
}

// ListConnections returns the connections of an owner, the oldest first:
// the actor's own or those of a user they may manage. Without an owner it
// returns everything that an administrator may manage.
func (s *Service) ListConnections(ctx context.Context, actor Actor, owner *uuid.UUID, request PageRequest) (Page[Connection], error) {
	rows, err := request.rows()
	if err != nil {
		return Page[Connection]{}, err
	}
	var after *uuid.UUID
	if request.After != "" {
		id, err := uuid.Parse(request.After)
		if err != nil {
			return Page[Connection]{}, errAfter
		}
		after = &id
	}
	var found []db.ListConnectionsRow
	err = s.read(ctx, actor, func(op *operation) error {
		var roles []string
		for _, role := range authz.Roles {
			if op.allowed(authz.ManageConnections, role) {
				roles = append(roles, string(role))
			}
		}
		if owner != nil {
			user, err := op.visibleUser(ctx, *owner)
			if err != nil {
				return err
			}
			if !op.mayUse(user.ID) && !op.mayManage(user) {
				return ErrNotFound
			}
			roles = []string{string(user.Role)}
		}
		if roles == nil {
			return ErrNotAllowed
		}
		found, err = op.ListConnections(ctx, db.ListConnectionsParams{
			Roles: roles, OwnerID: owner, After: after, MaxRows: rows,
		})
		if err != nil {
			return fmt.Errorf("list the connections: %w", err)
		}
		return nil
	})
	if err != nil {
		return Page[Connection]{}, err
	}
	return newPage(found, rows,
		func(row db.ListConnectionsRow) (Connection, error) {
			return newConnection(row.Connection, row.OwnerName), nil
		},
		func(row db.ListConnectionsRow) string { return row.Connection.ID.String() })
}

// Connect connects an account with a key that its user made in Misskey.
// Only the owner may, and the command line for anybody.
func (s *Service) Connect(ctx context.Context, actor Actor, ownerID uuid.UUID, server string, key config.Secret) (Connection, error) {
	token, err := parseKey(key)
	if err != nil {
		return Connection{}, err
	}
	origin, err := s.parseServer(server)
	if err != nil {
		return Connection{}, err
	}
	err = s.read(ctx, actor, func(op *operation) error {
		if _, err := op.owner(ctx, ownerID, op.GetUser); err != nil {
			return err
		}
		return op.checkNewConnection(ctx, ownerID, origin)
	})
	if err != nil {
		return Connection{}, err
	}
	// Before the key is shown to it.
	software, err := s.checkNewServer(ctx, ownerID, origin)
	if err != nil {
		return Connection{}, err
	}
	if software == SoftwareMastodon {
		return Connection{}, errNoTokens
	}
	account, err := s.inspect(ctx, s.clientFor(ownerID, origin, token))
	if err != nil {
		return Connection{}, keyError(err)
	}
	return s.createConnection(ctx, actor, ownerID, origin, newKey{key: token, software: SoftwareMisskey, by: "key"}, account)
}

// errNoTokens is for a server where mikao could not revoke a token that
// somebody else got, nor see what it allows.
var errNoTokens = &InputError{"server", "runs Mastodon, where mikao cannot be given an access token; have it ask the server for one"}

// newKey is a key that a connection gets, and how mikao got it.
type newKey struct {
	key      misskey.Key
	software Software
	app      *uuid.UUID // that got it, on a Mastodon server
	by       string     // for the audit log
}

func (s *Service) createConnection(ctx context.Context, actor Actor, ownerID uuid.UUID, origin netguard.Origin, key newKey, account remoteAccount) (Connection, error) {
	id := uuid.NewV7()
	encrypted, err := s.encryptKey(id, key.key)
	if err != nil {
		return Connection{}, err
	}
	var c ownedConnection
	err = s.change(ctx, actor, func(op *operation) (err error) {
		c.owner, err = op.owner(ctx, ownerID, op.GetUserForShare)
		if err != nil {
			return err
		}
		// Another one that is made at the same time has to count.
		if err := op.LockNewConnections(ctx, ownerID); err != nil {
			return fmt.Errorf("lock the user's new connections: %w", err)
		}
		// The settings may have changed while the server was asked.
		if err := op.checkNewConnection(ctx, ownerID, origin); err != nil {
			return err
		}
		c.Connection, err = op.CreateConnection(ctx, db.CreateConnectionParams{
			ID:                 id,
			OwnerID:            ownerID,
			Origin:             origin.String(),
			RemoteID:           account.id,
			Username:           account.username,
			DisplayName:        account.displayName,
			AvatarUrl:          account.avatarURL,
			EncryptedKey:       encrypted.Data,
			EncryptionKeyID:    encrypted.KeyID,
			PermissionsGranted: permissionNames(account.permissions.Granted),
			PermissionsMissing: permissionNames(account.permissions.Missing),
			PermissionsUnknown: permissionNames(account.permissions.Unknown),
			Software:           string(key.software),
			AppID:              key.app,
		})
		if err != nil {
			return connectionWriteError(err)
		}
		details := c.details()
		details["by"] = key.by
		return op.record(ctx, ActionConnectionCreate, &c.ID, c.address(), details)
	})
	if err != nil {
		return Connection{}, err
	}
	return c.present(), nil
}

// connectionWriteError explains why a connection could not be written.
func connectionWriteError(err error) error {
	var pgErr *pgconn.PgError
	const uniqueViolation = "23505"
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation &&
		slices.Contains([]string{"connections_account_key", "connections_name_key"}, pgErr.ConstraintName) {
		return ErrAlreadyConnected
	}
	return fmt.Errorf("write the connection: %w", err)
}

// A stored key is bound to the id of its connection.
func (s *Service) encryptKey(id uuid.UUID, key misskey.Key) (secret.Value, error) {
	value, err := s.keys.Encrypt([]byte(key.Reveal()), id[:])
	if err != nil {
		return secret.Value{}, fmt.Errorf("encrypt the key: %w", err)
	}
	return value, nil
}

func (s *Service) decryptKey(c db.Connection) (misskey.Key, error) {
	plain, err := s.keys.Decrypt(secret.Value{KeyID: c.EncryptionKeyID, Data: c.EncryptedKey}, c.ID[:])
	if err != nil {
		return misskey.Key{}, fmt.Errorf("decrypt the key of %s: %w", address(c.Username, c.Host), err)
	}
	return misskey.NewKey(string(plain)), nil
}

// usernamePattern is what Misskey allows in the name of its own users,
// but for the length.
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,128}$`)

// hostPattern has every host that netguard writes, and nothing that a
// query cannot take.
var hostPattern = regexp.MustCompile(`^[a-z0-9.:\[\]-]+$`)
