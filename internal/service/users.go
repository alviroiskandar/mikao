package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/db"
)

// User is a mikao user, without the password hash.
type User struct {
	ID        uuid.UUID
	Name      string
	Role      authz.Role
	Disabled  bool
	CreatedAt time.Time
	// SessionGeneration goes up whenever the user's sessions must end.
	// A session keeps the one it began with, and is valid only while
	// the user exists, is enabled and still has the same.
	SessionGeneration int64
	// TOTP is whether a login needs a second step.
	TOTP bool
}

func newUser(row db.User) User {
	return User{
		ID:                row.ID,
		Name:              row.Name,
		Role:              row.Role,
		Disabled:          row.Disabled,
		CreatedAt:         row.CreatedAt,
		SessionGeneration: row.SessionGeneration,
		TOTP:              row.Totp,
	}
}

// Bootstrap creates the first superadmin. Only the command line may, and
// only while there is none.
func (s *Service) Bootstrap(ctx context.Context, actor Actor, name string, password config.Secret) (User, error) {
	if actor.kind != KindCommandLine {
		return User{}, ErrNotAllowed
	}
	return s.createUser(ctx, actor, name, authz.Superadmin, password, func(op *operation) error {
		exists, err := op.SuperadminExists(ctx)
		if err != nil {
			return fmt.Errorf("look for a superadmin: %w", err)
		}
		if exists {
			return ErrSuperadminExists
		}
		return nil
	})
}

// CreateUser creates an enabled user. That a name is taken shows even if
// the actor may not see who has it.
func (s *Service) CreateUser(ctx context.Context, actor Actor, name string, role authz.Role, password config.Secret) (User, error) {
	if err := s.mayTake(ctx, actor, authz.ManageUser); err != nil {
		return User{}, err
	}
	if !role.Valid() {
		return User{}, errRole
	}
	return s.createUser(ctx, actor, name, role, password, func(op *operation) error {
		if !op.allowed(authz.ManageUser, role) {
			return ErrNotAllowed
		}
		return nil
	})
}

func (s *Service) createUser(ctx context.Context, actor Actor, name string, role authz.Role, password config.Secret, check func(*operation) error) (User, error) {
	if err := checkName(name); err != nil {
		return User{}, err
	}
	// Whoever is refused must not occupy the hasher, which logins need.
	if err := s.read(ctx, actor, check); err != nil {
		return User{}, err
	}
	hash, err := s.hashNew(ctx, password)
	if err != nil {
		return User{}, err
	}
	var user db.User
	err = s.changeUsers(ctx, actor, func(op *operation) error {
		if err := check(op); err != nil {
			return err
		}
		user, err = op.CreateUser(ctx, db.CreateUserParams{
			ID: uuid.NewV7(), Name: name, Role: role, PasswordHash: hash,
		})
		if err != nil {
			return writeError(err)
		}
		return op.record(ctx, ActionUserCreate, &user.ID, user.Name, Details{"role": string(role)})
	})
	if err != nil {
		return User{}, err
	}
	return newUser(user), nil
}

// GetUser returns a user: oneself, or one the actor may manage.
func (s *Service) GetUser(ctx context.Context, actor Actor, id uuid.UUID) (User, error) {
	var user db.User
	err := s.read(ctx, actor, func(op *operation) (err error) {
		user, err = op.visibleUser(ctx, id)
		return err
	})
	if err != nil {
		return User{}, err
	}
	return newUser(user), nil
}

// FindUser is GetUser for a name, in upper or lower case.
func (s *Service) FindUser(ctx context.Context, actor Actor, name string) (User, error) {
	if checkName(name) != nil {
		return User{}, ErrNotFound
	}
	var user db.User
	err := s.read(ctx, actor, func(op *operation) (err error) {
		user, err = op.GetUserByName(ctx, name)
		return op.checkVisible(user, err)
	})
	if err != nil {
		return User{}, err
	}
	return newUser(user), nil
}

// ListUsers returns the users the actor may manage, ordered by name.
func (s *Service) ListUsers(ctx context.Context, actor Actor, request PageRequest) (Page[User], error) {
	rows, err := request.rows()
	if err != nil {
		return Page[User]{}, err
	}
	if request.After != "" && checkName(request.After) != nil {
		return Page[User]{}, errAfter
	}
	var users []db.User
	err = s.read(ctx, actor, func(op *operation) error {
		var roles []string
		for _, role := range manageableRoles(op.role) {
			roles = append(roles, string(role))
		}
		if roles == nil {
			return ErrNotAllowed
		}
		users, err = op.ListUsers(ctx, db.ListUsersParams{
			Roles: roles, After: request.After, MaxRows: rows,
		})
		if err != nil {
			return fmt.Errorf("list the users: %w", err)
		}
		return nil
	})
	if err != nil {
		return Page[User]{}, err
	}
	return newPage(users, rows,
		func(row db.User) (User, error) { return newUser(row), nil },
		func(row db.User) string { return row.Name })
}

// RenameUser gives a user another name.
func (s *Service) RenameUser(ctx context.Context, actor Actor, id uuid.UUID, name string) (User, error) {
	return s.changeUser(ctx, actor, id, authz.ManageUser, func(op *operation, user db.User) (db.User, error) {
		if err := checkName(name); err != nil {
			return db.User{}, err
		}
		if user.Name == name {
			return user, nil
		}
		renamed, err := op.RenameUser(ctx, db.RenameUserParams{ID: id, Name: name})
		if err != nil {
			return db.User{}, writeError(err)
		}
		return renamed, op.record(ctx, ActionUserRename, &id, name,
			Details{"from": user.Name, "to": name})
	})
}

// DisableUser keeps a user from logging in and ends their sessions.
func (s *Service) DisableUser(ctx context.Context, actor Actor, id uuid.UUID) (User, error) {
	return s.changeUser(ctx, actor, id, authz.ManageUser, func(op *operation, user db.User) (db.User, error) {
		if user.Disabled {
			return user, nil
		}
		if err := op.checkNotLast(ctx, user); err != nil {
			return db.User{}, err
		}
		disabled, err := op.DisableUser(ctx, id)
		if err != nil {
			return db.User{}, writeError(err)
		}
		op.endsAccess(id)
		return disabled, op.record(ctx, ActionUserDisable, &id, user.Name, nil)
	})
}

// EnableUser reverses DisableUser. The sessions stay ended.
func (s *Service) EnableUser(ctx context.Context, actor Actor, id uuid.UUID) (User, error) {
	return s.changeUser(ctx, actor, id, authz.ManageUser, func(op *operation, user db.User) (db.User, error) {
		if !user.Disabled {
			return user, nil
		}
		enabled, err := op.EnableUser(ctx, id)
		if err != nil {
			return db.User{}, writeError(err)
		}
		return enabled, op.record(ctx, ActionUserEnable, &id, user.Name, nil)
	})
}

// DeleteUser deletes a user for good, with their connections. Then it
// asks the servers to revoke the keys, and returns what became of each.
//
// Unlike RemoveConnection it deletes first: the deletion can be refused,
// and a user who stays must not lose their keys.
func (s *Service) DeleteUser(ctx context.Context, actor Actor, id uuid.UUID) ([]Revocation, error) {
	var deleted []db.Connection
	var apps []db.OauthApp
	user, err := s.changeUser(ctx, actor, id, authz.ManageUser, func(op *operation, user db.User) (db.User, error) {
		if err := op.checkNotLast(ctx, user); err != nil {
			return db.User{}, err
		}
		// Operations on connections lock the owner first, too.
		if _, err := op.GetUserForUpdate(ctx, id); err != nil {
			return db.User{}, fmt.Errorf("lock the user: %w", err)
		}
		if err := op.LockConnectionsOf(ctx, id); err != nil {
			return db.User{}, fmt.Errorf("lock the connections: %w", err)
		}
		// They are deleted with the connections.
		scheduled, err := op.CountScheduledPostsOf(ctx, id)
		if err != nil {
			return db.User{}, fmt.Errorf("count the scheduled posts: %w", err)
		}
		deleted, err = op.DeleteConnectionsOf(ctx, id)
		if err != nil {
			return db.User{}, connectionWriteError(err)
		}
		if apps, err = op.DeleteOAuthAppsOf(ctx, id); err != nil {
			return db.User{}, fmt.Errorf("delete the applications: %w", err)
		}
		if err := op.DeleteUser(ctx, id); err != nil {
			return db.User{}, writeError(err)
		}
		op.endsAccess(id)
		details := Details{"role": string(user.Role)}
		if len(deleted) > 0 {
			details["connections"] = strconv.Itoa(len(deleted))
		}
		if scheduled > 0 {
			details["scheduled_posts"] = strconv.FormatInt(scheduled, 10)
		}
		return user, op.record(ctx, ActionUserDelete, &id, user.Name, details)
	})
	if err != nil {
		return nil, err
	}
	return s.revokeAll(ctx, deleted, apps, user.Name), nil
}

// ChangeRole gives a user another role and ends their sessions.
func (s *Service) ChangeRole(ctx context.Context, actor Actor, id uuid.UUID, role authz.Role) (User, error) {
	return s.changeUser(ctx, actor, id, authz.ChangeRole, func(op *operation, user db.User) (db.User, error) {
		if !role.Valid() {
			return db.User{}, errRole
		}
		if user.Role == role {
			return user, nil
		}
		if err := op.checkNotLast(ctx, user); err != nil {
			return db.User{}, err
		}
		changed, err := op.ChangeUserRole(ctx, db.ChangeUserRoleParams{ID: id, Role: role})
		if err != nil {
			return db.User{}, writeError(err)
		}
		op.endsAccess(id)
		return changed, op.record(ctx, ActionUserChangeRole, &id, user.Name,
			Details{"from": string(user.Role), "to": string(role)})
	})
}

// ResetPassword gives a user another password and ends their sessions.
// It does not work on oneself: whoever finds an open session must not be
// able to take the user over without knowing the password. The second login
// step stays: whoever resets a password need not know that it is needed.
func (s *Service) ResetPassword(ctx context.Context, actor Actor, id uuid.UUID, password config.Secret) (User, error) {
	if actor.isUser(id) {
		return User{}, ErrNotAllowed
	}
	// As in createUser.
	err := s.read(ctx, actor, func(op *operation) error {
		_, err := op.userFor(ctx, id, authz.ManageUser)
		return err
	})
	if err != nil {
		return User{}, err
	}
	hash, err := s.hashNew(ctx, password)
	if err != nil {
		return User{}, err
	}
	return s.changeUser(ctx, actor, id, authz.ManageUser, func(op *operation, user db.User) (db.User, error) {
		changed, err := op.ChangeUserPassword(ctx, db.ChangeUserPasswordParams{ID: id, PasswordHash: hash})
		if err != nil {
			return db.User{}, writeError(err)
		}
		op.endsAccess(id)
		return changed, op.record(ctx, ActionUserResetPassword, &id, user.Name, nil)
	})
}

// changeUser runs an operation on an existing user, if the actor may take
// the action on them. change returns the user as they are afterwards.
func (s *Service) changeUser(ctx context.Context, actor Actor, id uuid.UUID, action authz.Action, change func(*operation, db.User) (db.User, error)) (User, error) {
	var user db.User
	err := s.changeUsers(ctx, actor, func(op *operation) (err error) {
		user, err = op.userFor(ctx, id, action)
		if err != nil {
			return err
		}
		user, err = change(op, user)
		return err
	})
	if err != nil {
		return User{}, err
	}
	return newUser(user), nil
}

// mayTake returns ErrNotAllowed if the actor may not take an action on
// anybody. What was sent is checked after that, so that the answer says nothing
// to those who may do nothing with it. The operation has to decide again, for
// whom it is about.
func (s *Service) mayTake(ctx context.Context, actor Actor, action authz.Action) error {
	return s.read(ctx, actor, func(op *operation) error {
		if !op.allowed(action, authz.User) {
			return ErrNotAllowed
		}
		return nil
	})
}

// userFor returns a user the actor may take the action on.
func (op *operation) userFor(ctx context.Context, id uuid.UUID, action authz.Action) (db.User, error) {
	user, err := op.visibleUser(ctx, id)
	if err != nil {
		return db.User{}, err
	}
	if !op.allowed(action, user.Role) {
		return db.User{}, ErrNotAllowed
	}
	return user, nil
}

// visibleUser returns a user the actor may see.
func (op *operation) visibleUser(ctx context.Context, id uuid.UUID) (db.User, error) {
	user, err := op.GetUser(ctx, id)
	if err := op.checkVisible(user, err); err != nil {
		return db.User{}, err
	}
	return user, nil
}

// checkVisible takes the result of reading a user, and returns an error
// unless the actor may see them: themselves, or one they may manage.
// Another one gives ErrNotFound, as if they did not exist.
func (op *operation) checkVisible(user db.User, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read the user: %w", err)
	}
	if !op.actor.isUser(user.ID) && !op.allowed(authz.ManageUser, user.Role) {
		return ErrNotFound
	}
	return nil
}

// checkNotLast returns ErrLastSuperadmin if the user is the only enabled
// superadmin. It must run in changeUsers.
func (op *operation) checkNotLast(ctx context.Context, user db.User) error {
	if user.Role != authz.Superadmin || user.Disabled {
		return nil
	}
	exists, err := op.OtherEnabledSuperadminExists(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("look for other superadmins: %w", err)
	}
	if !exists {
		return ErrLastSuperadmin
	}
	return nil
}

// writeError explains why a user could not be written.
func writeError(err error) error {
	var pgErr *pgconn.PgError
	const uniqueViolation = "23505"
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "users_name_key" {
		return ErrNameTaken
	}
	return fmt.Errorf("write the user: %w", err)
}

var (
	errRole  = &InputError{"role", "must be user, admin or superadmin"}
	errAfter = &InputError{"after", "does not name a page"}
)

// A name has only ASCII, so that no two look alike, and is shorter than
// the 36 characters of an id, so that commands can take either.
var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

func checkName(name string) error {
	if !namePattern.MatchString(name) {
		return &InputError{"name", "must have 1 to 32 letters (a-z), digits, dots, hyphens or underscores, and begin with a letter or digit"}
	}
	return nil
}

// NIST SP 800-63B-4 asks for 15 characters where a password is the only
// factor, and for no rules on what they are.
const (
	minPasswordCharacters = 15
	maxPasswordBytes      = 1024
)

// hashNew checks a new password and hashes it. It must not run inside a
// transaction, which would keep others waiting.
func (s *Service) hashNew(ctx context.Context, password config.Secret) (string, error) {
	text := password.Reveal()
	switch {
	case len(text) > maxPasswordBytes:
		return "", &InputError{"password", fmt.Sprintf("must have at most %d bytes", maxPasswordBytes)}
	case !utf8.ValidString(text):
		return "", &InputError{"password", "must be valid UTF-8"}
	case utf8.RuneCountInString(norm.NFC.String(text)) < minPasswordCharacters:
		return "", &InputError{"password", fmt.Sprintf("must have at least %d characters", minPasswordCharacters)}
	}
	hash, err := s.passwords.Hash(ctx, password)
	if err != nil {
		return "", fmt.Errorf("hash the password: %w", err)
	}
	return hash, nil
}
