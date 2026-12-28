package service_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// connected is a fixture with two Misskey servers and a key file.
type connected struct {
	*fixture
	server, other *misskeytest.Fake
	guard         *netguard.Guard
	keyFile       string
}

func newConnected(t *testing.T) *connected {
	t.Helper()
	server, other := misskeytest.NewFake(t), misskeytest.NewFake(t)
	c := &connected{newFixture(t), server, other, misskeytest.Guard(t, server, other),
		filepath.Join(t.TempDir(), "mikao.key")}
	if _, err := secret.CreateFile(c.keyFile); err != nil {
		t.Fatal(err)
	}
	c.restart(c.guard, c.keyFile)
	return c
}

// connect connects an account to a user, by a new key.
func (c *connected) connect(owner service.User, server *misskeytest.Fake, username string) (service.Connection, string) {
	c.t.Helper()
	key := server.AddKey(username)
	connection, err := c.Connect(c.t.Context(), service.AsUser(owner.ID), owner.ID, server.URL, config.NewSecret(key))
	if err != nil {
		c.t.Fatal(err)
	}
	server.Calls()
	return connection, key
}

func (c *connected) state(id uuid.UUID) string {
	c.t.Helper()
	got, err := c.GetConnection(c.t.Context(), commandLine, id)
	if err != nil {
		return err.Error()
	}
	if got.DisabledBy != "" {
		return string(got.State) + " by " + string(got.DisabledBy)
	}
	return string(got.State)
}

func (c *connected) wantState(id uuid.UUID, want string) {
	c.t.Helper()
	if got := c.state(id); got != want {
		c.t.Errorf("the connection is %q, want %q", got, want)
	}
}

func wantError(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: got %v, want %v", what, err, want)
	}
}

// wantInputError checks that a value was refused.
func wantInputError(t *testing.T, what string, err error, field, says string) {
	t.Helper()
	var input *service.InputError
	if !errors.As(err, &input) || input.Field != field || !strings.Contains(input.Problem, says) {
		t.Errorf("%s: got %v, want %s ... %s", what, err, field, says)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestConnect(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	key := f.server.Add(misskeytest.FakeKey{
		ID: "a1", Username: "Ali", Name: "A\x00li", AvatarURL: "javascript:alert(1)",
		Permissions: []string{"read:account", "write:notes"},
	})
	got, err := f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, strings.ToUpper(f.server.Host)+" ", config.NewSecret(" "+key+"\n"))
	if err == nil || got.ID != (uuid.UUID{}) {
		t.Fatalf("without a scheme, HTTPS is meant: got %+v, %v", got, err)
	}
	got, err = f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, f.server.URL+"/", config.NewSecret(" "+key+"\n"))
	must(t, err)
	if got.OwnerID != alice.ID || got.OwnerName != "alice" || got.Origin != f.server.URL ||
		got.Address() != "Ali@"+f.server.Host || got.RemoteID != "a1" || got.DisplayName != "Ali" ||
		got.AvatarURL != "" || got.State != service.StateActive || got.DisabledBy != "" {
		t.Errorf("got %+v", got)
	}
	if want := []misskey.Permission{"read:account", "write:notes"}; !slices.Equal(got.Permissions.Granted, want) ||
		len(got.Permissions.Missing) != len(misskey.Permissions)-2 || len(got.Permissions.Unknown) != 0 {
		t.Errorf("got the permissions %+v", got.Permissions)
	}
	if again, err := f.GetConnection(t.Context(), service.AsUser(alice.ID), got.ID); err != nil ||
		fmt.Sprint(again) != fmt.Sprint(got) {
		t.Errorf("stored %+v, %v", again, err)
	}
	var action, name, owner string
	f.scan(&action, "SELECT action FROM audit_log ORDER BY id DESC LIMIT 1")
	f.scan(&name, "SELECT subject_name FROM audit_log ORDER BY id DESC LIMIT 1")
	f.scan(&owner, "SELECT details->>'owner' FROM audit_log ORDER BY id DESC LIMIT 1")
	if action != "connection.create" || name != got.Address() || owner != "alice" {
		t.Errorf("recorded %s of %s of %s", action, name, owner)
	}
}

func TestConnectRefusesInput(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	good := f.server.AddKey("ali")
	for name, test := range map[string]struct{ server, key, field, says string }{
		"native token":        {f.server.URL, "0123456789abcdef", "key", "login tokens"},
		"native with a space": {f.server.URL, " 0123456789abcdef\n", "key", "login tokens"},
		"empty":               {f.server.URL, " ", "key", "empty"},
		"password":            {f.server.URL, "correct horse battery", "key", "letters"},
		"header":              {f.server.URL, good + "\r\nX: y", "key", "letters"},
		"too long":            {f.server.URL, strings.Repeat("a", 513), "key", "letters"},
		"no server":           {"", good, "server", "host name"},
		"path":                {f.server.URL + "/@ali", good, "server", "host name"},
		"plain HTTP":          {"http://misskey.example.com", good, "server", "HTTPS"},
		"internal":            {"https://postgres", good, "server", "public"},
		"address":             {"https://127.0.0.1", good, "server", "public"},
	} {
		_, err := f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, test.server, config.NewSecret(test.key))
		wantInputError(t, name, err, test.field, test.says)
	}
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked: %v", calls)
	}
	for name, test := range map[string]struct{ key, says string }{
		"unknown key":     {strings.Repeat("x", 32), "refused"},
		"no read:account": {f.server.Add(misskeytest.FakeKey{ID: "a", Username: "a", Permissions: []string{"write:notes"}}), "read:account"},
	} {
		_, err := f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, f.server.URL, config.NewSecret(test.key))
		wantInputError(t, name, err, "key", test.says)
	}
}

// What a server says about an account is not to be trusted.
func TestConnectRefusesStrangeAccounts(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connect := func(key string) error {
		_, err := f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, f.server.URL, config.NewSecret(key))
		return err
	}
	for _, account := range []misskeytest.FakeKey{
		{ID: "a", Username: "a@evil.example"}, {ID: "a", Username: "a/../b"}, {ID: "a", Username: strings.Repeat("a", 129)},
		{ID: "a\x00", Username: "a"}, {ID: "a b", Username: "a"},
	} {
		account.Permissions = misskeytest.Permissions
		wantError(t, fmt.Sprintf("%+v", account), connect(f.server.Add(account)), misskey.ErrNotMisskey)
	}
	// It cannot make mikao store or show the key.
	account := misskeytest.FakeKey{ID: "a", Username: "a", Permissions: misskeytest.Permissions}
	key := f.server.Add(account)
	account.Name = "I have " + key
	f.server.Set(key, account)
	err := connect(key)
	wantError(t, "a profile with the key", err, misskey.ErrNotMisskey)
	if strings.Contains(err.Error(), key) {
		t.Errorf("the error shows the key: %v", err)
	}
	// Longer names are cut.
	account.Name = strings.Repeat("\u3042", 1000)
	f.server.Set(key, account)
	must(t, connect(key))
}

// Misskey puts the URL of the original into that of its proxy, so avatar
// URLs can be long. Half of one is of no use.
func TestLongAvatarURL(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	long := "https://misskey.example/proxy/avatar.webp?url=" + strings.Repeat("a", 1000) + "&avatar=1"
	for name, test := range map[string]struct{ url, want string }{
		"long":     {long, long},
		"too long": {long + strings.Repeat("a", 2048), ""},
	} {
		username := strings.ReplaceAll(name, " ", "_")
		got, err := f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, f.server.URL, config.NewSecret(f.server.Add(
			misskeytest.FakeKey{ID: strings.ReplaceAll(name, " ", ""), Username: username, AvatarURL: test.url, Permissions: misskeytest.Permissions})))
		must(t, err)
		if got.AvatarURL != test.want {
			t.Errorf("%s: got %q", name, got.AvatarURL)
		}
	}
}

// The same server under another name would allow a second connection to
// an account that an administrator has disabled.
func TestConnectNeedsTheServersOwnAddress(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	key := f.server.AddKey("ali")
	url := f.server.URL
	for _, own := range []string{f.other.URL, "http://postgres", "nonsense", ""} {
		f.server.URL = own
		_, err := f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, url, config.NewSecret(key))
		if own == "" {
			wantError(t, "no address", err, misskey.ErrNotMisskey)
			continue
		}
		wantInputError(t, own, err, "server", "itself")
	}
	if calls := f.server.Calls(); slices.Contains(calls, "i") {
		t.Errorf("the key was sent: %v", calls)
	}
}

func TestAccountIsConnectedOncePerOwner(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	first, _ := f.connect(alice, f.server, "ali")
	f.connect(bob, f.server, "ali")
	f.connect(alice, f.other, "ali")
	f.connect(alice, f.server, "ali2")
	for name, key := range map[string]string{
		"same account": f.server.AddKey("ali"),
		"same name": f.server.Add(misskeytest.FakeKey{
			ID: "other", Username: "ALI", Permissions: misskeytest.Permissions,
		}),
		"renamed account": f.server.Add(misskeytest.FakeKey{
			ID: "idali", Username: "renamed", Permissions: misskeytest.Permissions,
		}),
	} {
		_, err := f.Connect(t.Context(), service.AsUser(alice.ID), alice.ID, f.server.URL, config.NewSecret(key))
		wantError(t, name, err, service.ErrAlreadyConnected)
		if !f.server.Works(key) {
			t.Errorf("%s: a pasted key was revoked", name)
		}
	}
	f.wantState(first.ID, "active")
}

// connectionOperations are the operations on an existing connection.
var connectionOperations = map[string]func(context.Context, *connected, service.Actor, service.Connection) error{
	"get": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.GetConnection(ctx, a, c.ID)
		return err
	},
	"find": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.FindConnection(ctx, a, c.Address(), &c.OwnerID)
		return err
	},
	"list": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		page, err := f.ListConnections(ctx, a, &c.OwnerID, service.PageRequest{})
		if err == nil && (len(page.Items) != 1 || page.Items[0].ID != c.ID) {
			return fmt.Errorf("got %+v", page)
		}
		return err
	},
	"connect": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.Connect(ctx, a, c.OwnerID, f.server.URL, config.NewSecret(f.server.AddKey("another")))
		return err
	},
	"use": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		return service.UseConnection(f.Service, ctx, a, c.ID, "account.test", func(ctx context.Context, account *service.ActiveAccount) error {
			_, err := account.Me(ctx)
			return err
		})
	},
	"check": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.CheckConnection(ctx, a, c.ID)
		return err
	},
	"replace key": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.ReplaceKey(ctx, a, c.ID, config.NewSecret(f.server.AddKey(c.Username)))
		return err
	},
	"approve again": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.BeginMiAuthAgain(ctx, a, c.ID, "https://mikao.example/")
		return err
	},
	"disable": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.DisableConnection(ctx, a, c.ID)
		return err
	},
	"enable": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.EnableConnection(ctx, a, c.ID)
		return err
	},
	"remove": func(ctx context.Context, f *connected, a service.Actor, c service.Connection) error {
		_, err := f.RemoveConnection(ctx, a, c.ID)
		return err
	},
}

// Who may do what with whose connection.
func TestConnectionPermissions(t *testing.T) {
	t.Parallel()
	const ok, denied, hidden = "<nil>", "not allowed", "not found"
	owner := map[string]string{}
	stranger := map[string]string{"connect": hidden}
	for name := range connectionOperations {
		owner[name], stranger[name] = ok, hidden
	}
	// What somebody can do with others' connections as an administrator.
	manager := map[string]string{
		"get": ok, "find": ok, "list": ok, "disable": ok, "enable": ok, "remove": ok,
		"connect": denied, "replace key": denied, "approve again": denied,
		// As in a URL of an account that is not one's own.
		"use": hidden, "check": hidden,
	}
	all := map[string]string{"approve again": denied} // It takes a browser.
	for name := range connectionOperations {
		if all[name] == "" {
			all[name] = ok
		}
	}
	for _, actorRole := range authz.Roles {
		t.Run(string(actorRole), func(t *testing.T) {
			t.Parallel()
			f := newConnected(t)
			actor := f.add("actor", actorRole)
			for _, role := range append([]authz.Role{""}, authz.Roles...) {
				user, want := actor, owner
				switch {
				case role == "": // Oneself.
				case actorRole == authz.Superadmin, actorRole == authz.Admin && role == authz.User:
					user, want = f.add("other-"+string(role), role), manager
				default:
					user, want = f.add("other-"+string(role), role), stranger
				}
				for name, run := range connectionOperations {
					connection, _ := f.connect(user, f.server, "ali")
					err := run(t.Context(), f, service.AsUser(actor.ID), connection)
					if got := fmt.Sprint(err); got != want[name] {
						t.Errorf("%s of %q: got %q, want %q", name, role, got, want[name])
					}
					err = run(t.Context(), f, commandLine, connection)
					if got := fmt.Sprint(err); got != all[name] && name != "remove" && name != "connect" {
						t.Errorf("%s of %q by the command line: got %q, want %q", name, role, got, all[name])
					}
					f.exec("DELETE FROM connections")
				}
			}
		})
	}
}

func TestDisabledUserCannotUseConnections(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	_, err := f.DisableUser(t.Context(), commandLine, alice.ID)
	must(t, err)
	for name, run := range connectionOperations {
		wantError(t, name, run(t.Context(), f, service.AsUser(alice.ID), connection), service.ErrNotAllowed)
	}
}

func TestFindConnection(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	alices, _ := f.connect(alice, f.server, "ali")
	bobs, _ := f.connect(bob, f.server, "ali")
	only, _ := f.connect(bob, f.other, "ali")
	for name, test := range map[string]struct {
		actor   service.Actor
		address string
		owner   *uuid.UUID
		want    uuid.UUID
		err     error
	}{
		"one's own":        {service.AsUser(alice.ID), alices.Address(), nil, alices.ID, nil},
		"in capitals":      {service.AsUser(alice.ID), strings.ToUpper(alices.Address()), nil, alices.ID, nil},
		"by the owner":     {commandLine, bobs.Address(), &bob.ID, bobs.ID, nil},
		"by several":       {commandLine, bobs.Address(), nil, uuid.UUID{}, service.ErrSeveralOwners},
		"by only one":      {commandLine, only.Address(), nil, only.ID, nil},
		"somebody else's":  {service.AsUser(alice.ID), only.Address(), nil, uuid.UUID{}, service.ErrNotFound},
		"with their owner": {service.AsUser(alice.ID), only.Address(), &bob.ID, uuid.UUID{}, service.ErrNotFound},
		"no address":       {commandLine, "ali", nil, uuid.UUID{}, service.ErrNotFound},
		"strange name":     {commandLine, "a\x00@" + f.server.Host, nil, uuid.UUID{}, service.ErrNotFound},
		"strange host":     {commandLine, "ali@\x00", nil, uuid.UUID{}, service.ErrNotFound},
	} {
		got, err := f.FindConnection(t.Context(), test.actor, test.address, test.owner)
		if !errors.Is(err, test.err) || got.ID != test.want {
			t.Errorf("%s: got %v, %v", name, got.ID, err)
		}
	}
}

func TestListConnections(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, admin, root := f.add("alice", authz.User), f.add("admin", authz.Admin), f.add("root", authz.Superadmin)
	for _, user := range []service.User{alice, admin, root} {
		f.connect(user, f.server, user.Name+"1")
		f.connect(user, f.other, user.Name+"2")
	}
	list := func(actor service.Actor, owner *uuid.UUID) string {
		t.Helper()
		var names []string
		request := service.PageRequest{Limit: 1}
		for {
			page, err := f.ListConnections(t.Context(), actor, owner, request)
			if err != nil {
				return err.Error()
			}
			for _, c := range page.Items {
				names = append(names, c.OwnerName+":"+c.Username)
			}
			if page.Next == "" {
				return strings.Join(names, " ")
			}
			request.After = page.Next
		}
	}
	const alices, admins, roots = "alice:alice1 alice:alice2", "admin:admin1 admin:admin2", "root:root1 root:root2"
	for name, test := range map[string]struct {
		actor service.Actor
		owner *uuid.UUID
		want  string
	}{
		"own":                 {service.AsUser(alice.ID), &alice.ID, alices},
		"all of a user":       {service.AsUser(alice.ID), nil, "not allowed"},
		"all of an admin":     {service.AsUser(admin.ID), nil, alices},
		"admin's own":         {service.AsUser(admin.ID), &admin.ID, admins},
		"all of a superadmin": {service.AsUser(root.ID), nil, alices + " " + admins + " " + roots},
		"command line":        {commandLine, nil, alices + " " + admins + " " + roots},
		"one user's":          {commandLine, &admin.ID, admins},
		"nobody's":            {commandLine, new(uuid.NewV7()), "not found"},
	} {
		if got := list(test.actor, test.owner); got != test.want {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
	}
	_, err := f.ListConnections(t.Context(), commandLine, nil, service.PageRequest{After: "x"})
	wantInputError(t, "after", err, "after", "page")
}

// Somebody who can write to the database cannot use the account of
// another user by copying its key to their own connection.
func TestKeyIsBoundToItsConnection(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, eve := f.add("alice", authz.User), f.add("eve", authz.User)
	victim, _ := f.connect(alice, f.server, "ali")
	mine, _ := f.connect(eve, f.server, "eve")
	f.exec("UPDATE connections SET encrypted_key = (SELECT encrypted_key FROM connections WHERE id = $1) WHERE id = $2",
		victim.ID, mine.ID)
	err := connectionOperations["use"](t.Context(), f, service.AsUser(eve.ID), mine)
	wantError(t, "with a copied key", err, secret.ErrDamaged)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked: %v", calls)
	}
	must(t, connectionOperations["use"](t.Context(), f, service.AsUser(alice.ID), victim))
}

func TestWithoutMisskey(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	f.Service = service.New(f.pool, password.New(cheap, 1))
	for _, name := range []string{"connect", "use", "check", "replace key", "approve again"} {
		if err := connectionOperations[name](t.Context(), f, service.AsUser(alice.ID), connection); err == nil {
			t.Errorf("%s: got no error", name)
		}
	}
}
