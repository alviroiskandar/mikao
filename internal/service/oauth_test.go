package service_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/dbtest"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// withMastodon is a mikao with two Mastodon servers and a Misskey server.
type withMastodon struct {
	*connected
	mastodon, second *mastodontest.Fake
}

func newWithMastodon(t *testing.T) *withMastodon {
	t.Helper()
	f := &withMastodon{newConnected(t), mastodontest.NewFake(t), mastodontest.NewFake(t)}
	guard, err := netguard.New(strings.Join([]string{f.server.Host, f.other.Host, f.mastodon.Host, f.second.Host}, ","))
	must(t, err)
	f.guard = guard
	f.Service = f.process()
	return f
}

// process is another process with the same database and key file.
func (f *withMastodon) process(options ...service.Option) *service.Service {
	return service.New(f.pool, password.New(cheap, 1), append([]service.Option{
		service.WithMisskey(f.guard, secret.NewKeyring(f.keyFile)), service.WithMastodon(),
	}, options...)...)
}

// back is what the browser brings back from a server.
func back(values url.Values) service.OAuthReturn {
	return service.OAuthReturn{
		App: values.Get("app"), State: config.NewSecret(values.Get("state")), Code: config.NewSecret(values.Get("code")),
	}
}

// begin begins an approval at a server and approves it as a user of it.
func (f *withMastodon) begin(actor service.Actor, server *mastodontest.Fake, username string) service.OAuthReturn {
	f.t.Helper()
	page, err := f.BeginMiAuth(f.t.Context(), actor, server.URL, callback)
	must(f.t, err)
	return back(server.Approve(f.t, username, page))
}

func (f *withMastodon) connectMastodon(owner service.User, server *mastodontest.Fake, username string) (service.Connection, string) {
	f.t.Helper()
	before := server.Tokens()
	got, err := f.CompleteOAuth(f.t.Context(), service.AsUser(owner.ID), f.begin(service.AsUser(owner.ID), server, username))
	must(f.t, err)
	for _, token := range server.Tokens() {
		if !slices.Contains(before, token) {
			return got.Connection, token
		}
	}
	return got.Connection, ""
}

func (f *withMastodon) wantTokens(what string, server *mastodontest.Fake, want ...string) {
	f.t.Helper()
	got := server.Tokens()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Errorf("%s: valid are %v, want %v", what, got, want)
	}
}

func (f *withMastodon) count(table string) (n int) {
	f.t.Helper()
	must(f.t, f.pool.QueryRow(f.t.Context(), "SELECT count(*) FROM "+table).Scan(&n))
	return n
}

func TestOAuth(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "42", Username: "Ali", DisplayName: "A."})
	page, err := f.BeginMiAuth(t.Context(), owner, f.mastodon.URL, callback)
	must(t, err)
	u, err := url.Parse(page)
	must(t, err)
	if redirect := u.Query().Get("redirect_uri"); !strings.HasPrefix(redirect, callback+"?app=") {
		t.Errorf("comes back to %s", redirect)
	}
	got, err := f.CompleteOAuth(t.Context(), owner, back(f.mastodon.Approve(t, "ali", page)))
	must(t, err)
	c := got.Connection
	if got.Err != nil || c.OwnerID != alice.ID || c.Address() != "Ali@"+f.mastodon.Host || c.RemoteID != "42" || c.DisplayName != "A." ||
		c.Software != service.SoftwareMastodon || c.State != service.StateActive ||
		!slices.Equal(c.Permissions.Granted, []misskey.Permission{"read:account"}) || len(c.Permissions.Missing) > 0 {
		t.Errorf("got %+v", got)
	}
	if f.lastDetail("by") != "oauth" || f.lastDetail("software") != "mastodon" {
		t.Error("the audit log lacks how")
	}
	if n := f.count("oauth_reservations"); n != 0 {
		t.Errorf("%d reservations are left", n)
	}

	// The application is there already, and serves for another account.
	f.mastodon.SetAccount("eve", mastodontest.FakeAccount{ID: "43", Username: "eve"})
	f.mastodon.Calls()
	f.connectMastodon(alice, f.mastodon, "eve")
	if calls := f.mastodon.Calls(); slices.Contains(calls, "/api/v1/apps") || f.count("oauth_apps") != 1 {
		t.Errorf("the server was asked %v", calls)
	}

	checked, err := f.CheckConnection(t.Context(), owner, c.ID)
	if err != nil || checked.State != service.StateActive || len(checked.Permissions.Granted) != 1 {
		t.Errorf("checked: got %+v, %v", checked, err)
	}
	// A later mikao may ask for more than this one did.
	f.exec("UPDATE connections SET permissions_granted = '{}' WHERE id = $1", c.ID)
	checked, err = f.CheckConnection(t.Context(), owner, c.ID)
	if err != nil || !slices.Equal(checked.Permissions.Missing, []misskey.Permission{"read:account"}) {
		t.Errorf("with another set of permissions: got %+v, %v", checked, err)
	}
	if end, err := f.ConnectionKeyEnd(t.Context(), owner, c.ID); err != nil || end != service.KeyRevocable {
		t.Errorf("got %v, %v", end, err)
	}
	// Nothing reads with it yet.
	_, err = f.ReadTimeline(t.Context(), owner, c.ID, service.TimelineHome, service.NotesRequest{})
	wantError(t, "a timeline", err, misskey.ErrNotMisskey)
}

// Without the option that only tests have, a Mastodon server is refused like
// anything that is not Misskey, and is asked nothing more.
func TestMastodonIsRefused(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	normal := service.New(f.pool, password.New(cheap, 1), service.WithMisskey(f.guard, secret.NewKeyring(f.keyFile)))
	_, err := normal.BeginMiAuth(t.Context(), owner, f.mastodon.URL, callback)
	wantError(t, "BeginMiAuth", err, misskey.ErrNotMisskey)
	_, err = normal.CheckNewServer(t.Context(), owner, alice.ID, f.mastodon.URL)
	wantError(t, "CheckNewServer", err, misskey.ErrNotMisskey)
	_, err = normal.Connect(t.Context(), owner, alice.ID, f.mastodon.URL, config.NewSecret("abcdefghijklmnopqrstuvwxyz"))
	wantError(t, "Connect", err, misskey.ErrNotMisskey)
	if calls := f.mastodon.Calls(); !slices.Equal(calls, []string{"/api/meta", "/api/meta", "/api/meta"}) {
		t.Errorf("the server was asked %v", calls)
	}
	_, err = normal.BeginByCode(t.Context(), commandLine, alice.ID, f.mastodon.URL)
	wantError(t, "BeginByCode", err, service.ErrNotAllowed)
}

func TestMastodonServersThatAreNotGood(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	for name, c := range map[string]struct {
		software string
		api      int
		issuer   string
		want     string
	}{
		"other software": {"gotosocial", 12, "", "runs gotosocial"},
		"too old":        {"mastodon", 10, "", "too old"},
		"other address":  {"mastodon", 12, f.second.URL, "calls itself " + f.second.URL},
		"private":        {"mastodon", 12, "https://10.0.0.1", "not allowed"},
	} {
		f.mastodon.SetServer(c.software, c.api, c.issuer)
		_, err := f.BeginMiAuth(t.Context(), owner, f.mastodon.URL, callback)
		wantInputError(t, name, err, "server", c.want)
		f.mastodon.SetServer("mastodon", 12, f.mastodon.URL)
	}
	for _, software := range []string{"misskey", "<b>"} {
		f.mastodon.SetServer(software, 12, "")
		_, err := f.BeginMiAuth(t.Context(), owner, f.mastodon.URL, callback)
		wantError(t, software, err, misskey.ErrNotMisskey)
	}
	f.mastodon.SetServer("mastodon", 12, "")
	f.mastodon.Fail("/api/v2/instance", 500)
	_, err := f.BeginMiAuth(t.Context(), owner, f.mastodon.URL, callback)
	wantError(t, "failing", err, misskey.ErrUnavailable)
	f.mastodon.Fail("/api/v2/instance", 0)
	f.mastodon.Fail("/api/v1/apps", 429)
	_, err = f.BeginMiAuth(t.Context(), owner, f.mastodon.URL, callback)
	wantError(t, "too many registrations", err, misskey.ErrRateLimited)
	if n := f.count("oauth_apps") + f.count("oauth_reservations"); n != 0 {
		t.Errorf("%d are left", n)
	}

	// Tokens that somebody else got are not taken.
	_, err = f.Connect(t.Context(), owner, alice.ID, f.mastodon.URL, config.NewSecret("abcdefghijklmnopqrstuvwxyz"))
	wantInputError(t, "a token", err, "server", "cannot be given an access token")
	f.mastodon.Fail("/api/v1/apps", 0)
	connection, _ := f.connectMastodon(alice, f.mastodon, "ali")
	_, err = f.ReplaceKey(t.Context(), owner, connection.ID, config.NewSecret("abcdefghijklmnopqrstuvwxyz"))
	wantInputError(t, "replacing", err, "server", "cannot be given an access token")

	// The settings hold for the address of the pages.
	_, err = f.ChangeSetting(t.Context(), commandLine, "allowed-servers", "accounts.example.com", nil)
	must(t, err)
	_, err = f.BeginMiAuth(t.Context(), owner, f.mastodon.URL, callback)
	wantError(t, "a server that is not listed", err, service.ErrServerNotAllowed)
}

// An approval is of use once, for a while, and only to the user who began it.
func TestOAuthReturns(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice, eve := f.add("alice", authz.User), f.add("eve", authz.Superadmin)
	owner := service.AsUser(alice.ID)
	complete := func(actor service.Actor, r service.OAuthReturn) error {
		_, err := f.CompleteOAuth(t.Context(), actor, r)
		return err
	}
	good := f.begin(owner, f.mastodon, "ali")

	// Somebody else has seen the URL, or has sent it to another user.
	wantError(t, "another user", complete(service.AsUser(eve.ID), good), service.ErrNotFound)
	wantError(t, "the command line", complete(commandLine, good), service.ErrNotAllowed)
	wantError(t, "another state", complete(owner, service.OAuthReturn{App: good.App, State: config.NewSecret("x"), Code: good.Code}), service.ErrNotFound)
	f.wantTokens("so far", f.mastodon)
	must(t, complete(owner, good))
	wantError(t, "again", complete(owner, good), service.ErrNotFound)

	// The code of somebody else, put into an approval of one's own. Each
	// user has an application of their own.
	f.mastodon.SetAccount("evil", mastodontest.FakeAccount{ID: "66", Username: "evil"})
	stolen, own := f.begin(service.AsUser(eve.ID), f.mastodon, "evil"), f.begin(owner, f.mastodon, "ali")
	own.Code = stolen.Code
	wantError(t, "the code of another user", complete(owner, own), service.ErrNotApproved)
	must(t, complete(service.AsUser(eve.ID), stolen))
	// And one's own of another approval, which has another verifier.
	f.mastodon.SetAccount("ann", mastodontest.FakeAccount{ID: "2", Username: "ann"})
	first, other := f.begin(owner, f.mastodon, "ann"), f.begin(owner, f.mastodon, "ann")
	other.Code = first.Code
	wantError(t, "the code of another approval", complete(owner, other), service.ErrNotApproved)

	late := f.begin(owner, f.mastodon, "ann")
	f.exec("UPDATE oauth_approvals SET expires_at = now()")
	wantError(t, "too late", complete(owner, late), service.ErrNotFound)

	// Only the latest ten count.
	oldest := f.begin(owner, f.mastodon, "ann")
	for range 10 {
		f.begin(owner, f.mastodon, "ann")
	}
	wantError(t, "the oldest", complete(owner, oldest), service.ErrNotFound)

	// Of two at once, one wins.
	twice := f.begin(owner, f.mastodon, "ann")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { errs[i] = complete(owner, twice) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("got %v", errs)
	}
}

// A server may send the browser on to another one, so that a code of that
// comes back to the approval of this. It must not get the code.
func TestOAuthServersAreNotMixedUp(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	atEvil, atHonest := f.begin(owner, f.mastodon, "ali"), f.begin(owner, f.second, "ali")
	f.mastodon.Calls()
	mixed := service.OAuthReturn{App: atHonest.App, State: atEvil.State, Code: atHonest.Code}
	_, err := f.CompleteOAuth(t.Context(), owner, mixed)
	wantError(t, "the code of another server", err, service.ErrNotFound)
	if calls := f.mastodon.Calls(); len(calls) > 0 {
		t.Errorf("the other server was asked %v", calls)
	}
	// It is used up.
	_, err = f.CompleteOAuth(t.Context(), owner, atEvil)
	wantError(t, "afterwards", err, service.ErrNotFound)
	_, err = f.CompleteOAuth(t.Context(), owner, atHonest)
	must(t, err)
}

// What is stored for one thing cannot be passed off as another by whoever
// can write to the database.
func TestOAuthSecretsAreBoundToTheirPlace(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, _ := f.connectMastodon(alice, f.mastodon, "ali")
	f.connectMastodon(alice, f.second, "ali")
	var stored string
	must(t, f.pool.QueryRow(t.Context(), `SELECT string_agg(encode(encrypted_secret, 'escape') || client_id, '') FROM oauth_apps`).Scan(&stored))
	if strings.Contains(stored, "secret-") {
		t.Error("a secret is stored as it is")
	}
	for name, swap := range map[string]string{
		"another application's secret": `UPDATE oauth_apps AS a SET encrypted_secret = b.encrypted_secret FROM oauth_apps AS b WHERE a.id <> b.id`,
		"an access token":              `UPDATE oauth_apps SET encrypted_secret = (SELECT encrypted_key FROM connections LIMIT 1)`,
	} {
		f.exec("BEGIN; CREATE TABLE kept AS SELECT * FROM oauth_apps; COMMIT")
		f.exec(swap)
		_, err := f.RotateEncryptionKeys(t.Context(), commandLine)
		must(t, err) // Nothing has another key.
		_, err = f.BeginMiAuthAgain(t.Context(), owner, connection.ID, callback)
		wantError(t, name, err, secret.ErrDamaged)
		f.exec("UPDATE oauth_apps AS a SET encrypted_secret = k.encrypted_secret FROM kept AS k WHERE a.id = k.id")
		f.exec("DROP TABLE kept")
	}
	pending, other := f.begin(owner, f.mastodon, "ali"), f.begin(owner, f.mastodon, "ali")
	f.exec("UPDATE oauth_approvals AS a SET encrypted_verifier = b.encrypted_verifier FROM oauth_approvals AS b WHERE a.state_hash <> b.state_hash")
	for _, r := range []service.OAuthReturn{pending, other} {
		_, err := f.CompleteOAuth(t.Context(), owner, r)
		wantError(t, "another verifier", err, secret.ErrDamaged)
	}
}

// If mikao does not keep a token, it must not stay valid, unless it is the
// one that a connection has.
func TestOAuthRevokesWhatNobodyUses(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, token := f.connectMastodon(alice, f.mastodon, "ali")

	// The server gives the same token again.
	_, err := f.CompleteOAuth(t.Context(), owner, f.begin(owner, f.mastodon, "ali"))
	wantError(t, "connected already", err, service.ErrAlreadyConnected)
	f.wantTokens("connected already", f.mastodon, token)
	again := func(username string) (service.Revocation, error) {
		page, err := f.BeginMiAuthAgain(t.Context(), owner, connection.ID, callback)
		must(t, err)
		return f.CompleteOAuth(t.Context(), owner, back(f.mastodon.Approve(t, username, page)))
	}
	got, err := again("ali")
	must(t, err)
	if got.Err != nil {
		t.Errorf("got %+v", got)
	}
	f.wantTokens("replaced by itself", f.mastodon, token)

	f.mastodon.SetAccount("bob", mastodontest.FakeAccount{ID: "2", Username: "bob"})
	_, err = again("bob")
	wantError(t, "another account", err, service.ErrOtherAccount)
	f.wantTokens("another account", f.mastodon, token)

	for name, a := range map[string]mastodontest.FakeAccount{
		"suspended": {ID: "3", Forbidden: true}, "strange": {ID: "3", Username: "../x"},
	} {
		f.mastodon.SetAccount("bad", a)
		_, err = f.CompleteOAuth(t.Context(), owner, f.begin(owner, f.mastodon, "bad"))
		if err == nil {
			t.Errorf("%s: got no error", name)
		}
		f.wantTokens(name, f.mastodon, token)
	}

	// It is said if that fails.
	pending := f.begin(owner, f.mastodon, "bad")
	f.mastodon.Fail("/oauth/revoke", 500)
	_, err = f.CompleteOAuth(t.Context(), owner, pending)
	var unrevoked *service.UnrevokedKeyError
	if !errors.As(err, &unrevoked) || unrevoked.Software != service.SoftwareMastodon {
		t.Errorf("got %v", err)
	}
	removed, err := f.RemoveConnection(t.Context(), owner, connection.ID)
	if err != nil || removed.Err == nil || f.lastDetail("revoked") != "no" {
		t.Errorf("got %+v, %v", removed, err)
	}
}

func TestRemoveMastodonConnection(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	owner := service.AsUser(alice.ID)
	first, token := f.connectMastodon(alice, f.mastodon, "ali")
	_, bobs := f.connectMastodon(bob, f.mastodon, "ali")
	if token == bobs || bobs == "" {
		t.Fatal("two users of mikao share a token")
	}
	// The server renames the account and says it is another one. mikao has
	// two connections with one token then.
	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "7", Username: "ali2"})
	second, _ := f.connectMastodon(alice, f.mastodon, "ali")
	f.wantTokens("two connections", f.mastodon, token, bobs)

	got, err := f.RemoveConnection(t.Context(), owner, first.ID)
	if err != nil || got.Err != nil {
		t.Errorf("got %+v, %v", got, err)
	}
	f.wantTokens("the other one uses it", f.mastodon, token, bobs)
	if checked, err := f.CheckConnection(t.Context(), owner, second.ID); err != nil || checked.State != service.StateActive {
		t.Errorf("the other one: got %+v, %v", checked, err)
	}
	got, err = f.RemoveConnection(t.Context(), owner, second.ID)
	if err != nil || got.Err != nil || f.lastDetail("revoked") != "yes" {
		t.Errorf("got %+v, %v", got, err)
	}
	f.wantTokens("nobody uses it", f.mastodon, bobs)

	// If mikao cannot know whether another one has the token, it is not
	// revoked, and that is said.
	third, token := f.connectMastodon(alice, f.mastodon, "ali")
	f.mastodon.SetAccount("ann", mastodontest.FakeAccount{ID: "8", Username: "ann"})
	f.connectMastodon(alice, f.mastodon, "ann")
	f.exec("UPDATE connections SET encrypted_key = 'x' WHERE username = 'ann'")
	got, err = f.RemoveConnection(t.Context(), owner, third.ID)
	if err != nil || got.Err == nil || !slices.Contains(f.mastodon.Tokens(), token) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestDeleteUserWithMastodon(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	f.connectMastodon(alice, f.mastodon, "ali")
	f.connectMastodon(alice, f.second, "ali")
	f.connect(alice, f.server, "ali")
	_, bobs := f.connectMastodon(bob, f.mastodon, "ali")
	f.begin(service.AsUser(alice.ID), f.mastodon, "ali")
	f.second.Fail("/oauth/revoke", 500)
	results, err := f.DeleteUser(t.Context(), commandLine, alice.ID)
	must(t, err)
	if len(results) != 3 {
		t.Fatalf("got %+v", results)
	}
	for _, r := range results {
		if (r.Err != nil) != (r.Connection.Host == f.second.Host) {
			t.Errorf("%s: %v", r.Connection.Address(), r.Err)
		}
	}
	f.wantTokens("after the user", f.mastodon, bobs)
	if n := f.count("oauth_apps"); n != 1 || f.count("oauth_approvals") != 0 {
		t.Errorf("%d applications are left", n)
	}
}

// Whatever happens at the same time, a connection that is there afterwards
// has a token that works, and no other token is left.
func TestTokensAtTheSameTime(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	ctx := context.Background()

	// While a token is revoked, the same account is approved again: before
	// the revocation has arrived, the server gives the same token out.
	connection, _ := f.connectMastodon(alice, f.mastodon, "ali")
	pending := f.begin(owner, f.mastodon, "ali")
	var wg sync.WaitGroup
	var completed error
	other := f.process()
	f.mastodon.Before("/oauth/revoke", func() {
		wg.Go(func() { _, completed = other.CompleteOAuth(ctx, owner, pending) })
		time.Sleep(300 * time.Millisecond)
	})
	_, err := f.RemoveConnection(ctx, owner, connection.ID)
	must(t, err)
	wg.Wait()
	must(t, completed)

	check := func(what string) {
		t.Helper()
		page, err := f.ListConnections(ctx, owner, &alice.ID, service.PageRequest{})
		must(t, err)
		for _, c := range page.Items {
			if checked, err := f.CheckConnection(ctx, owner, c.ID); err != nil || checked.State != service.StateActive {
				t.Errorf("%s: got %+v, %v", what, checked, err)
			}
		}
		if tokens := f.mastodon.Tokens(); len(tokens) != len(page.Items) {
			t.Errorf("%s: %d connections and %d tokens", what, len(page.Items), len(tokens))
		}
	}
	check("removed and approved")

	// In any order.
	for range 5 {
		page, err := f.ListConnections(ctx, owner, &alice.ID, service.PageRequest{})
		must(t, err)
		returns := []service.OAuthReturn{f.begin(owner, f.mastodon, "ali"), f.begin(owner, f.mastodon, "ali")}
		for _, r := range returns {
			wg.Go(func() { _, _ = f.CompleteOAuth(ctx, owner, r) })
		}
		for _, c := range page.Items {
			wg.Go(func() { _, _ = other.RemoveConnection(ctx, owner, c.ID) })
		}
		wg.Wait()
		check("many at once")
	}

	// The user is deleted while they approve.
	pending = f.begin(owner, f.mastodon, "ali")
	f.mastodon.Before("/api/v1/accounts/verify_credentials", func() {
		_, err := other.DeleteUser(ctx, commandLine, alice.ID)
		if err != nil {
			t.Error(err)
		}
	})
	_, err = f.CompleteOAuth(ctx, owner, pending)
	if err == nil {
		t.Error("connected an account to nobody")
	}
	f.wantTokens("a deleted user", f.mastodon)
}

// A process that has ended while it had the reservation holds nobody up for
// good, and whoever waits too long is told so.
func TestOAuthReservationsEnd(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, token := f.connectMastodon(alice, f.mastodon, "ali")
	reserve := func(left string) {
		f.exec(`INSERT INTO oauth_reservations VALUES ($1, $2, $3, now() + $4::interval)`, alice.ID, f.mastodon.URL, uuid.New(), left)
	}
	reserve("400 milliseconds")
	limited, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err := f.RemoveConnection(limited, owner, connection.ID)
	wantError(t, "reserved", err, context.DeadlineExceeded)
	f.wantTokens("reserved", f.mastodon, token)
	_, err = f.RemoveConnection(t.Context(), owner, connection.ID)
	must(t, err)
	if n := f.count("oauth_reservations"); n != 0 {
		t.Errorf("%d are left", n)
	}
}

// A server that has begun anew knows neither application nor token.
func TestForgottenApplication(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, _ := f.connectMastodon(alice, f.mastodon, "ali")
	f.mastodon.ForgetApps()
	if checked, err := f.CheckConnection(t.Context(), owner, connection.ID); err != nil || checked.State != service.StateInvalid {
		t.Errorf("got %+v, %v", checked, err)
	}
	page, err := f.BeginMiAuthAgain(t.Context(), owner, connection.ID, callback)
	must(t, err)
	got, err := f.CompleteOAuth(t.Context(), owner, back(f.mastodon.Approve(t, "ali", page)))
	if err != nil || got.Connection.State != service.StateActive || f.count("oauth_apps") != 1 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestByCode(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	approve := func(a service.CodeApproval, err error) config.Secret {
		t.Helper()
		must(t, err)
		return config.NewSecret(" " + f.mastodon.Approve(t, "ali", a.URL).Get("code") + "\n")
	}
	_, err := f.BeginByCode(t.Context(), service.AsUser(alice.ID), alice.ID, f.mastodon.URL)
	wantError(t, "in the web interface", err, service.ErrNotAllowed)
	a, err := f.BeginByCode(t.Context(), commandLine, alice.ID, f.mastodon.URL)
	code := approve(a, err)
	_, err = f.CompleteByCode(t.Context(), commandLine, a, config.NewSecret(" "))
	wantInputError(t, "no code", err, "code", "")
	_, err = f.CompleteByCode(t.Context(), commandLine, a, config.NewSecret("wrong"))
	wantError(t, "a wrong code", err, service.ErrNotApproved)
	got, err := f.CompleteByCode(t.Context(), commandLine, a, code)
	must(t, err)
	if got.Connection.OwnerID != alice.ID || f.lastDetail("by") != "oauth" {
		t.Errorf("got %+v", got)
	}
	_, err = f.CompleteByCode(t.Context(), commandLine, a, code)
	wantError(t, "again", err, service.ErrNotApproved)
	first := f.mastodon.Tokens()[0]

	// In a browser, it is another application with another token.
	page, err := f.BeginMiAuthAgain(t.Context(), service.AsUser(alice.ID), got.Connection.ID, callback)
	must(t, err)
	_, err = f.CompleteOAuth(t.Context(), service.AsUser(alice.ID), back(f.mastodon.Approve(t, "ali", page)))
	must(t, err)
	if tokens := f.mastodon.Tokens(); len(tokens) != 1 || tokens[0] == first {
		t.Errorf("valid are %v, and %s was the first", tokens, first)
	}
	a, err = f.BeginByCodeAgain(t.Context(), commandLine, got.Connection.ID)
	code = approve(a, err)
	replaced, err := f.CompleteByCode(t.Context(), commandLine, a, code)
	if err != nil || replaced.Err != nil || len(f.mastodon.Tokens()) != 1 {
		t.Errorf("got %+v, %v", replaced, err)
	}
	misskeys, _ := f.connect(alice, f.server, "ali")
	_, err = f.BeginByCodeAgain(t.Context(), commandLine, misskeys.ID)
	wantInputError(t, "Misskey", err, "account", "")
}

func TestEncryptionKeysOfOAuth(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, _ := f.connectMastodon(alice, f.mastodon, "ali")
	pending := f.begin(owner, f.second, "ali")
	keys, err := f.ListEncryptionKeys(t.Context(), commandLine)
	must(t, err)
	old := keys[0].ID
	if keys[0].Apps != 2 {
		t.Errorf("got %+v", keys)
	}
	current, err := secret.AddKey(f.keyFile)
	must(t, err)
	keys, err = f.RotateEncryptionKeys(t.Context(), commandLine)
	must(t, err)
	want := []service.EncryptionKey{{ID: current, Current: true, InFile: true, Connections: 1, Usable: 1, Apps: 2}, {ID: old, InFile: true}}
	if !slices.Equal(keys, want) || f.lastDetail("applications") != "2" {
		t.Errorf("got %+v, want %+v", keys, want)
	}
	must(t, removeKey(f.keyFile, old))
	f.Service = f.process()
	must(t, f.CheckEncryptionKeys(t.Context()))
	// What had begun before goes on.
	_, err = f.CompleteOAuth(t.Context(), owner, pending)
	must(t, err)
	_, err = f.CheckConnection(t.Context(), owner, connection.ID)
	must(t, err)

	// A secret that is damaged is noticed, as drill.sh relies on it.
	_, err = secret.AddKey(f.keyFile)
	must(t, err)
	f.exec("CREATE TABLE kept AS SELECT * FROM oauth_apps")
	f.exec("UPDATE oauth_apps SET encrypted_secret = 'x'")
	_, err = f.RotateEncryptionKeys(t.Context(), commandLine)
	wantError(t, "a damaged secret", err, secret.ErrDamaged)
	f.exec("UPDATE oauth_apps AS a SET encrypted_secret = k.encrypted_secret FROM kept AS k WHERE a.id = k.id")

	// All keys are lost.
	pending = f.begin(owner, f.mastodon, "ali")
	must(t, os.Remove(f.keyFile))
	_, err = secret.CreateFile(f.keyFile)
	must(t, err)
	f.Service = f.process()
	var missing *service.MissingKeyError
	if err := f.CheckEncryptionKeys(t.Context()); !errors.As(err, &missing) || !strings.Contains(err.Error(), "2 applications at Mastodon") {
		t.Errorf("got %v", err)
	}
	keys, err = f.ListEncryptionKeys(t.Context(), commandLine)
	must(t, err)
	var lost service.Abandoned
	for _, key := range keys {
		if key.InFile {
			continue
		}
		got, err := f.AbandonEncryptionKey(t.Context(), commandLine, key.ID)
		must(t, err)
		lost.Connections, lost.Apps = lost.Connections+got.Connections, lost.Apps+got.Apps
	}
	if want := (service.Abandoned{Connections: 2, Apps: 2}); lost != want {
		t.Errorf("got %+v, want %+v", lost, want)
	}
	must(t, f.CheckEncryptionKeys(t.Context()))
	_, err = f.CompleteOAuth(t.Context(), owner, pending)
	wantError(t, "an approval from before", err, service.ErrNotFound)
	if end, err := f.ConnectionKeyEnd(t.Context(), owner, connection.ID); err != nil || end != service.KeyStays {
		t.Errorf("got %v, %v", end, err)
	}
	page, err := f.BeginMiAuthAgain(t.Context(), owner, connection.ID, callback)
	must(t, err)
	got, err := f.CompleteOAuth(t.Context(), owner, back(f.mastodon.Approve(t, "ali", page)))
	must(t, err)
	if got.Err == nil {
		t.Error("nobody is told that the old token is still valid")
	}
	f.wantState(connection.ID, "active")
}

// Connections from before go on as they were.
func TestUpgradeToMastodon(t *testing.T) {
	t.Parallel()
	pool, err := db.Open(t.Context(), dbtest.Empty(t, ""))
	must(t, err)
	t.Cleanup(pool.Close)
	migrateTo(t, pool, 8)
	f := newWithMastodon(t)
	key := f.server.AddKey("ali")
	alice, id := uuid.NewV7(), uuid.NewV7()
	value, err := secret.NewKeyring(f.keyFile).Encrypt([]byte(key), id[:])
	must(t, err)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(t.Context(), query, args...)
		must(t, err)
	}
	exec("INSERT INTO users (id, name, role, password_hash) VALUES ($1, 'alice', 'user', 'x')", alice)
	exec(`INSERT INTO connections (id, owner_id, origin, remote_id, username, display_name, avatar_url, encrypted_key, encryption_key_id,
			permissions_granted, permissions_missing, permissions_unknown)
		VALUES ($1, $2, $3, 'idali', 'ali', '', '', $4, $5, '{read:account}', '{}', '{}')`, id, alice, f.server.URL, value.Data, value.KeyID)

	// The database is in use meanwhile.
	busy, stop := context.WithCancel(t.Context())
	var using sync.WaitGroup
	using.Go(func() { use(busy, t, pool, id) })
	applied, err := db.Migrate(t.Context(), pool)
	stop()
	using.Wait()
	if err != nil || len(applied) == 0 {
		t.Fatalf("applied %v, %v", applied, err)
	}
	f.pool = pool
	f.Service = f.process()
	owner := service.AsUser(alice)
	c, err := f.GetConnection(t.Context(), owner, id)
	must(t, err)
	if c.Software != service.SoftwareMisskey || c.State != service.StateActive {
		t.Errorf("got %+v", c)
	}
	_, err = f.ReadTimeline(t.Context(), owner, id, service.TimelineHome, service.NotesRequest{})
	must(t, err)
	must(t, f.CheckEncryptionKeys(t.Context()))
	got, err := f.RemoveConnection(t.Context(), owner, id)
	if err != nil || got.Err != nil || f.server.Works(key) {
		t.Errorf("got %+v, %v", got, err)
	}
}

// use does what mikao does all the time.
func use(ctx context.Context, t *testing.T, pool *pgxpool.Pool, id uuid.UUID) {
	for ctx.Err() == nil {
		tx, err := pool.Begin(ctx)
		if err != nil {
			continue
		}
		var name string
		if err := tx.QueryRow(ctx, "SELECT username FROM connections WHERE id = $1 FOR UPDATE", id).Scan(&name); err != nil && ctx.Err() == nil {
			t.Error(err)
		}
		if err := tx.Commit(ctx); err != nil && ctx.Err() == nil {
			t.Error(err)
		}
	}
}
