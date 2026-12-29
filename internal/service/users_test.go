package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/service"
)

// userOperations are the operations on an existing user. Each changes
// something if it is run on an enabled user with a second login step, except
// get and enable.
var userOperations = map[string]func(context.Context, *service.Service, service.Actor, uuid.UUID) error{
	"get": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		_, err := s.GetUser(ctx, a, id)
		return err
	},
	"rename": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		_, err := s.RenameUser(ctx, a, id, "renamed")
		return err
	},
	"disable": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		_, err := s.DisableUser(ctx, a, id)
		return err
	},
	"enable": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		_, err := s.EnableUser(ctx, a, id)
		return err
	},
	"delete": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		_, err := s.DeleteUser(ctx, a, id)
		return err
	},
	"change role": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		role := authz.Admin
		if user, err := s.GetUser(ctx, commandLine, id); err == nil && user.Role == role {
			role = authz.User
		}
		_, err := s.ChangeRole(ctx, a, id, role)
		return err
	},
	"reset password": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		_, err := s.ResetPassword(ctx, a, id, newSecret)
		return err
	},
	"disable totp": func(ctx context.Context, s *service.Service, a service.Actor, id uuid.UUID) error {
		_, err := s.DisableTOTP(ctx, a, id)
		return err
	},
}

// offeredFor says which of the UserActions stands for each operation.
var offeredFor = map[string]func(service.UserActions) bool{
	"rename":         func(a service.UserActions) bool { return a.Manage },
	"disable":        func(a service.UserActions) bool { return a.Manage },
	"enable":         func(a service.UserActions) bool { return a.Manage },
	"delete":         func(a service.UserActions) bool { return a.Manage },
	"change role":    func(a service.UserActions) bool { return a.ChangeRole },
	"reset password": func(a service.UserActions) bool { return a.ResetPassword },
	"disable totp":   func(a service.UserActions) bool { return a.DisableTOTP },
}

// Who may do what to whom, and what those who may not are told.
func TestPermissions(t *testing.T) {
	t.Parallel()
	const ok, denied, hidden = "<nil>", "not allowed", "not found"
	type row [5]string // on oneself, a user, an admin, a superadmin, nobody
	var (
		onlySelf  = row{ok, hidden, hidden, hidden, hidden}
		nobody    = row{denied, hidden, hidden, hidden, hidden}
		users     = row{denied, ok, hidden, hidden, hidden}
		anybody   = row{ok, ok, ok, ok, hidden}
		allOthers = row{denied, ok, ok, ok, hidden}
	)
	matrix := map[authz.Role]map[string]row{
		authz.User: {
			"get": onlySelf, "rename": nobody, "disable": nobody, "enable": nobody,
			"delete": nobody, "change role": nobody, "reset password": nobody, "disable totp": nobody,
		},
		authz.Admin: {
			"get":    {ok, ok, hidden, hidden, hidden},
			"rename": users, "disable": users, "enable": users, "delete": users,
			"change role":    {denied, denied, hidden, hidden, hidden},
			"reset password": users, "disable totp": users,
		},
		authz.Superadmin: {
			"get": anybody, "rename": anybody, "disable": anybody, "enable": anybody,
			"delete": anybody, "change role": anybody, "reset password": allOthers,
			"disable totp": allOthers,
		},
	}
	for actorRole, operations := range matrix {
		t.Run(string(actorRole), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.add("root", authz.Superadmin) // So that nobody else is the last one.
			for name, run := range userOperations {
				want, found := operations[name]
				if !found {
					t.Fatalf("the matrix lacks %q", name)
				}
				for i := range want {
					actor := f.add("actor", actorRole)
					actor.TOTP = true
					subject := actor.ID
					offered, offers := offeredFor[name]
					switch i {
					case 0:
						offers = offers && offered(service.ActionsOn(actor, actor))
					case 1, 2, 3:
						user := f.add("subject", authz.Roles[i-1])
						user.TOTP = true
						subject = user.ID
						offers = offers && offered(service.ActionsOn(actor, user))
					case 4:
						subject = uuid.NewV7()
						offers = false
					}
					if name != "get" && offers != (want[i] == ok) {
						t.Errorf("%s, column %d: offered: %v", name, i, offers)
					}
					f.exec("UPDATE users SET totp = true")
					entries := f.countAudit()
					err := run(t.Context(), f.Service, service.AsUser(actor.ID), subject)
					if got := fmt.Sprint(err); got != want[i] {
						t.Errorf("%s, column %d: got %q, want %q", name, i, got, want[i])
					}
					changed := err == nil && name != "get" && name != "enable"
					if got := f.countAudit() - entries; changed != (got == 1) || got > 1 {
						t.Errorf("%s, column %d: %d audit entries", name, i, got)
					}
					f.exec("DELETE FROM users WHERE name <> 'root'")
				}
			}
		})
	}
	t.Run("command line", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.add("root", authz.Superadmin)
		for name, run := range userOperations {
			for _, role := range authz.Roles {
				if err := run(t.Context(), f.Service, commandLine, f.add("subject", role).ID); err != nil {
					t.Errorf("%s of %s: %v", name, role, err)
				}
				f.exec("DELETE FROM users WHERE name <> 'root'")
			}
			if err := run(t.Context(), f.Service, commandLine, uuid.NewV7()); !errors.Is(err, service.ErrNotFound) {
				t.Errorf("%s of nobody: %v", name, err)
			}
		}
	})
}

func TestCreateUserPermissions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	allowed := map[authz.Role][]authz.Role{
		authz.User:       nil,
		authz.Admin:      {authz.User},
		authz.Superadmin: {authz.User, authz.Admin, authz.Superadmin},
	}
	for actorRole, may := range allowed {
		user := f.add("actor-"+string(actorRole), actorRole)
		actor := service.AsUser(user.ID)
		administration := service.AdministrationBy(user)
		if !slices.Equal(administration.Roles, may) {
			t.Errorf("%s is offered %v", actorRole, administration.Roles)
		}
		if _, err := f.ListAudit(t.Context(), actor, service.PageRequest{}); administration.ReadAudit != (err == nil) {
			t.Errorf("%s is offered the audit log: %v, but reading it: %v", actorRole, administration.ReadAudit, err)
		}
		if _, err := f.ListConnections(t.Context(), actor, nil, service.PageRequest{}); administration.ManageConnections != (err == nil) {
			t.Errorf("%s is offered connections: %v, but listing them: %v", actorRole, administration.ManageConnections, err)
		}
		if _, err := f.ListSettings(t.Context(), actor); administration.ChangeSettings != (err == nil) {
			t.Errorf("%s is offered the settings: %v, but reading them: %v", actorRole, administration.ChangeSettings, err)
		}
		for _, role := range authz.Roles {
			user, err := f.CreateUser(t.Context(), actor, string(actorRole)+"-"+string(role), role, goodSecret)
			if !slices.Contains(may, role) {
				if !errors.Is(err, service.ErrNotAllowed) {
					t.Errorf("%s creates %s: got %v", actorRole, role, err)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s creates %s: %v", actorRole, role, err)
			} else if user.Role != role || user.Disabled || user != f.get(user.ID) {
				t.Errorf("%s creates %s: got %+v", actorRole, role, user)
			}
		}
	}
}

// Hashing takes a turn that logins wait for. A short password is refused
// where it would be hashed, so another error shows that it never came to
// that.
func TestRefusedBeforeHashing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("root", authz.Superadmin)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	short := config.NewSecret("short")
	_, createErr := f.CreateUser(t.Context(), service.AsUser(alice.ID), "new", authz.User, short)
	_, ownErr := f.ResetPassword(t.Context(), service.AsUser(alice.ID), alice.ID, short)
	_, otherErr := f.ResetPassword(t.Context(), service.AsUser(alice.ID), bob.ID, short)
	_, bootstrapErr := f.Bootstrap(t.Context(), commandLine, "new", short)
	for _, test := range []struct{ got, want error }{
		{createErr, service.ErrNotAllowed},
		{ownErr, service.ErrNotAllowed},
		{otherErr, service.ErrNotFound},
		{bootstrapErr, service.ErrSuperadminExists},
	} {
		if !errors.Is(test.got, test.want) {
			t.Errorf("got %v, want %v", test.got, test.want)
		}
	}
}

// The actor's state counts as it is now, not as it was at the login.
func TestActorsLoseTheirRights(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("root", authz.Superadmin)
	subject := f.add("subject", authz.User)
	for name, change := range map[string]string{
		"disabled": "UPDATE users SET disabled = true WHERE id = $1",
		"demoted":  "UPDATE users SET role = 'user' WHERE id = $1",
		"deleted":  "DELETE FROM users WHERE id = $1",
	} {
		user := f.add(name, authz.Superadmin)
		actor := service.AsUser(user.ID)
		if _, err := f.GetUser(t.Context(), actor, subject.ID); err != nil {
			t.Fatal(err)
		}
		f.exec(change, user.ID)
		if _, err := f.CreateUser(t.Context(), actor, "new", authz.User, goodSecret); !errors.Is(err, service.ErrNotAllowed) {
			t.Errorf("%s: got %v", name, err)
		}
		if _, err := f.GetUser(t.Context(), actor, subject.ID); err == nil {
			t.Errorf("%s: still sees others", name)
		}
	}
}

func TestInvalidActors(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for name, actor := range map[string]service.Actor{
		"zero":           {},
		"nameless shell": service.AsCommandLine(""),
	} {
		if _, err := f.ListUsers(t.Context(), actor, service.PageRequest{}); err == nil {
			t.Errorf("%s: got no error", name)
		}
	}
}

// Those who may do nothing with an answer learn nothing from it about what they
// sent.
func TestPermissionBeforeInput(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	user, other := f.add("somebody", authz.User), f.add("other", authz.User)
	actor := service.AsUser(user.ID)
	_, err := f.CreateUser(t.Context(), actor, "", authz.User, goodSecret)
	wantError(t, "create with a bad name", err, service.ErrNotAllowed)
	_, err = f.CreateUser(t.Context(), actor, "new", "king", goodSecret)
	wantError(t, "create with a bad role", err, service.ErrNotAllowed)
	_, err = f.RenameUser(t.Context(), actor, other.ID, "")
	wantError(t, "rename", err, service.ErrNotFound)
	_, err = f.ChangeRole(t.Context(), actor, other.ID, "king")
	wantError(t, "change the role", err, service.ErrNotFound)
	for _, name := range []string{"new-connections", "none"} {
		_, err = f.GetSetting(t.Context(), actor, name)
		wantError(t, "read "+name, err, service.ErrNotAllowed)
		_, err = f.ChangeSetting(t.Context(), actor, name, "x", nil)
		wantError(t, "change "+name, err, service.ErrNotAllowed)
		_, err = f.ResetSetting(t.Context(), actor, name)
		wantError(t, "reset "+name, err, service.ErrNotAllowed)
	}
}

func TestBootstrap(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	user := f.add("somebody", authz.User)
	if _, err := f.Bootstrap(t.Context(), service.AsUser(user.ID), "root", goodSecret); !errors.Is(err, service.ErrNotAllowed) {
		t.Errorf("as a user: got %v", err)
	}
	root, err := f.Bootstrap(t.Context(), commandLine, "root", goodSecret)
	if err != nil {
		t.Fatal(err)
	}
	if root.Role != authz.Superadmin || root.Disabled {
		t.Errorf("got %+v", root)
	}
	if _, err := f.Bootstrap(t.Context(), commandLine, "second", goodSecret); !errors.Is(err, service.ErrSuperadminExists) {
		t.Errorf("again: got %v", err)
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, name := range []string{"a", "0", "Alice", "a.b-c_d", strings.Repeat("x", 32)} {
		if got := f.add(name, authz.User).Name; got != name {
			t.Errorf("%q became %q", name, got)
		}
	}
	bob := f.add("bob", authz.User)
	for _, name := range []string{"", "-a", ".a", "_a", "a b", "a\n", "a\x00", "\u0430lice", "a@b", strings.Repeat("x", 33)} {
		_, createErr := f.CreateUser(t.Context(), commandLine, name, authz.User, goodSecret)
		_, renameErr := f.RenameUser(t.Context(), commandLine, bob.ID, name)
		for _, err := range []error{createErr, renameErr} {
			if input := new(service.InputError); !errors.As(err, &input) || input.Field != "name" {
				t.Errorf("%q: got %v", name, err)
			}
		}
	}

	// The same name in other case is taken, except for its owner.
	entries := f.countAudit()
	if _, err := f.CreateUser(t.Context(), commandLine, "aLICE", authz.User, goodSecret); !errors.Is(err, service.ErrNameTaken) {
		t.Errorf("create: got %v", err)
	}
	if _, err := f.RenameUser(t.Context(), commandLine, bob.ID, "ALICE"); !errors.Is(err, service.ErrNameTaken) {
		t.Errorf("rename: got %v", err)
	}
	if got := f.countAudit(); got != entries {
		t.Errorf("failed operations left %d audit entries", got-entries)
	}
	if user, err := f.RenameUser(t.Context(), commandLine, bob.ID, "Bob"); err != nil || user.Name != "Bob" {
		t.Errorf("change of case: got %q, %v", user.Name, err)
	}
}

func TestInvalidInput(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	user := f.add("bob", authz.User)
	for name, secret := range map[string]string{
		"14 characters":               strings.Repeat("\u00e9", 14),
		"14 characters, not composed": strings.Repeat("e\u0301", 14),
		"more than 1024 bytes":        strings.Repeat("x", 1025),
		"no UTF-8":                    strings.Repeat("\xff", 20),
	} {
		_, createErr := f.CreateUser(t.Context(), commandLine, "new", authz.User, config.NewSecret(secret))
		_, resetErr := f.ResetPassword(t.Context(), commandLine, user.ID, config.NewSecret(secret))
		_, changeErr := f.ChangeOwnPassword(t.Context(), service.AsUser(user.ID), service.Proof{Password: goodSecret}, config.NewSecret(secret), laptop)
		for _, err := range []error{createErr, resetErr, changeErr} {
			if input := new(service.InputError); !errors.As(err, &input) || input.Field != "password" {
				t.Errorf("%s: got %v", name, err)
			}
		}
	}
	for _, secret := range []string{strings.Repeat("\u00e9", 15), strings.Repeat("x", 1024)} {
		if _, err := f.ResetPassword(t.Context(), commandLine, user.ID, config.NewSecret(secret)); err != nil {
			t.Errorf("%d bytes: %v", len(secret), err)
		}
	}

	_, createErr := f.CreateUser(t.Context(), commandLine, "new", "root", goodSecret)
	_, changeErr := f.ChangeRole(t.Context(), commandLine, user.ID, "")
	for _, err := range []error{createErr, changeErr} {
		if input := new(service.InputError); !errors.As(err, &input) || input.Field != "role" {
			t.Errorf("role: got %v", err)
		}
	}
}

// Whoever may get a user by id may find them by name, and nobody else.
func TestFindUser(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	actors := map[string]service.Actor{"command line": commandLine}
	var users []service.User
	for _, role := range authz.Roles {
		user := f.add("The-"+string(role), role)
		users = append(users, user)
		actors[string(role)] = service.AsUser(user.ID)
	}
	for name, actor := range actors {
		for _, user := range users {
			want, wantErr := f.GetUser(t.Context(), actor, user.ID)
			for _, spelling := range []string{user.Name, strings.ToLower(user.Name), strings.ToUpper(user.Name)} {
				got, err := f.FindUser(t.Context(), actor, spelling)
				if got != want || !errors.Is(err, wantErr) {
					t.Errorf("%s finds %s: got %+v, %v; want %+v, %v", name, spelling, got, err, want, wantErr)
				}
			}
		}
		for _, missing := range []string{"nobody", "", "the user", "nul\x00", "\xff", users[0].ID.String()} {
			if _, err := f.FindUser(t.Context(), actor, missing); !errors.Is(err, service.ErrNotFound) {
				t.Errorf("%s finds %q: got %v", name, missing, err)
			}
		}
	}
}

func TestListUsers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	root := f.add("root", authz.Superadmin)
	admin := f.add("admin", authz.Admin)
	var plain service.User
	for _, name := range []string{"Dora", "carl", "Bea", "alf", "eve"} {
		plain = f.add(name, authz.User)
	}
	list := func(actor service.Actor, limit int) (pages []string) {
		request := service.PageRequest{Limit: limit}
		for {
			page, err := f.ListUsers(t.Context(), actor, request)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, user := range page.Items {
				names = append(names, user.Name)
			}
			pages = append(pages, strings.Join(names, " "))
			if page.Next == "" {
				return pages
			}
			request.After = page.Next
		}
	}
	for _, test := range []struct {
		actor service.Actor
		limit int
		want  []string
	}{
		{service.AsUser(admin.ID), 0, []string{"alf Bea carl Dora eve"}},
		{service.AsUser(admin.ID), 2, []string{"alf Bea", "carl Dora", "eve"}},
		{service.AsUser(admin.ID), 5, []string{"alf Bea carl Dora eve"}},
		{service.AsUser(root.ID), 200, []string{"admin alf Bea carl Dora eve root"}},
		{commandLine, 4, []string{"admin alf Bea carl", "Dora eve root"}},
	} {
		if got := list(test.actor, test.limit); !slices.Equal(got, test.want) {
			t.Errorf("limit %d: got %q, want %q", test.limit, got, test.want)
		}
	}

	if _, err := f.ListUsers(t.Context(), service.AsUser(plain.ID), service.PageRequest{}); !errors.Is(err, service.ErrNotAllowed) {
		t.Errorf("as a plain user: got %v", err)
	}
	for field, request := range map[string]service.PageRequest{
		"limit": {Limit: 201}, "after": {After: "\x00"},
	} {
		_, err := f.ListUsers(t.Context(), commandLine, request)
		if input := new(service.InputError); !errors.As(err, &input) || input.Field != field {
			t.Errorf("%s: got %v", field, err)
		}
	}
}

func TestTheLastSuperadminStays(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	root := f.add("root", authz.Superadmin)
	other := f.add("other", authz.Superadmin)
	if _, err := f.DisableUser(t.Context(), commandLine, other.ID); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []service.Actor{commandLine, service.AsUser(root.ID)} {
		for _, name := range []string{"disable", "delete", "change role"} {
			if err := userOperations[name](t.Context(), f.Service, actor, root.ID); !errors.Is(err, service.ErrLastSuperadmin) {
				t.Errorf("%s: got %v", name, err)
			}
		}
	}
	if got := f.get(root.ID); got != root {
		t.Errorf("got %+v, want %+v", got, root)
	}
	// A disabled one does not count, so it may go.
	if _, err := f.DeleteUser(t.Context(), commandLine, other.ID); err != nil {
		t.Error(err)
	}
}

// atOnce runs the operations so that all of them are waiting to change
// a user before the first may do so, and returns their errors. They get
// their turns in the order given.
func (f *fixture) atOnce(operations ...func() error) []error {
	f.t.Helper()
	return f.atOnceOn("users", operations...)
}

// atOnceOn is atOnce for operations that change another table.
func (f *fixture) atOnceOn(table string, operations ...func() error) []error {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), time.Minute)
	defer cancel()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Holds up every change, whether it asks for a lock or not.
	if _, err := tx.Exec(ctx, "LOCK TABLE "+table+" IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		f.t.Fatal(err)
	}
	results := make([]chan error, len(operations))
	for i, run := range operations {
		results[i] = make(chan error, 1)
		go func() { results[i] <- run() }()
		for waiting := 0; waiting <= i; time.Sleep(time.Millisecond) {
			err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
			if err != nil {
				f.t.Fatalf("operation %d does not wait: %v", i, err)
			}
		}
	}
	if err := tx.Rollback(ctx); err != nil {
		f.t.Fatal(err)
	}
	var errs []error
	for _, result := range results {
		errs = append(errs, <-result)
	}
	return errs
}

// checkSecondFailed checks the errors of two operations of which only
// one may succeed, and that this left one enabled superadmin.
func (f *fixture) checkSecondFailed(errs []error, want error) {
	f.t.Helper()
	if errs[0] != nil || !errors.Is(errs[1], want) {
		f.t.Errorf("got %v, want a success and %q", errs, want)
	}
	var left int
	f.scan(&left, "SELECT count(*) FROM users WHERE role = 'superadmin' AND NOT disabled")
	if left != 1 {
		f.t.Errorf("%d enabled superadmins are left", left)
	}
}

func TestSuperadminsRemovedAtOnce(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"disable", "delete", "change role"} {
		for _, second := range []string{"disable", "delete", "change role"} {
			t.Run(first+" and "+second, func(t *testing.T) {
				t.Parallel()
				f := newFixture(t)
				a, b := f.add("a", authz.Superadmin), f.add("b", authz.Superadmin)
				do := func(name string, actor service.Actor, id uuid.UUID) func() error {
					return func() error { return userOperations[name](t.Context(), f.Service, actor, id) }
				}

				// Two requests of a third party.
				f.checkSecondFailed(f.atOnce(
					do(first, commandLine, a.ID), do(second, commandLine, b.ID),
				), service.ErrLastSuperadmin)

				// Each other: the second is no superadmin any more when
				// its turn comes. As an admin it doesn't even see the
				// first.
				want := service.ErrNotAllowed
				if first == "change role" {
					want = service.ErrNotFound
				}
				f.exec("DELETE FROM users")
				a, b = f.add("a", authz.Superadmin), f.add("b", authz.Superadmin)
				f.checkSecondFailed(f.atOnce(
					do(first, service.AsUser(a.ID), b.ID), do(second, service.AsUser(b.ID), a.ID),
				), want)
			})
		}
	}
}

func TestBootstrapTwiceAtOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	bootstrap := func(name string) func() error {
		return func() error {
			_, err := f.Bootstrap(t.Context(), commandLine, name, goodSecret)
			return err
		}
	}
	f.checkSecondFailed(f.atOnce(bootstrap("a"), bootstrap("b")), service.ErrSuperadminExists)
}
