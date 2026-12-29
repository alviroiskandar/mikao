package service_test

import (
	"slices"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/service"
)

// fromBefore makes the connections at a server, with one application, some
// that an older mikao has made, which asked for these scopes only.
func (f *withMastodon) fromBefore(server *mastodontest.Fake, scopes ...string) {
	f.t.Helper()
	for _, token := range server.Tokens() {
		server.Narrow(token, scopes...)
	}
	f.exec("UPDATE oauth_apps SET scopes = $1 WHERE origin = $2", strings.Join(scopes, " "), server.URL)
	f.exec("UPDATE connections SET permissions_granted = '{read:account}', permissions_missing = '{}' WHERE origin = $1", server.URL)
}

// approveAgain gives a connection a new token.
func (f *withMastodon) approveAgain(owner service.Actor, c service.Connection, server *mastodontest.Fake, username string) service.Revocation {
	f.t.Helper()
	page, err := f.BeginMiAuthAgain(f.t.Context(), owner, c.ID, callback)
	must(f.t, err)
	got, err := f.CompleteOAuth(f.t.Context(), owner, back(server.Approve(f.t, username, page)))
	must(f.t, err)
	return got
}

// An application for other scopes than mikao asks for now goes with the last
// token that it got, and not before. Its secret revokes that.
func TestApplicationsOfBefore(t *testing.T) {
	t.Parallel()
	f := newWithMastodon(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	owner := service.AsUser(alice.ID)
	first, old := f.connectMastodon(alice, f.mastodon, "ali")
	// Another connection with the same token, as the server has renamed the
	// account.
	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "7", Username: "ali2"})
	second, _ := f.connectMastodon(alice, f.mastodon, "ali")
	_, bobs := f.connectMastodon(bob, f.mastodon, "ali")
	f.fromBefore(f.mastodon, "read:accounts")
	f.wantTokens("before", f.mastodon, old, bobs)

	pending := f.begin(owner, f.mastodon, "ali") // for the new application
	f.exec("UPDATE oauth_approvals SET app_id = (SELECT app_id FROM connections WHERE id = $1)", first.ID)

	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "1", Username: "ali"})
	got := f.approveAgain(owner, first, f.mastodon, "ali")
	if got.Err != nil || got.Connection.ID != first.ID || got.Connection.CreatedAt != first.CreatedAt {
		t.Errorf("got %+v", got)
	}
	tokens := f.mastodon.Tokens()
	if len(tokens) != 3 || !slices.Contains(tokens, old) {
		t.Errorf("the other connection has lost its token: %v", tokens)
	}
	if n := f.count("oauth_apps"); n != 3 {
		t.Errorf("there are %d applications", n)
	}

	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "7", Username: "ali2"})
	if got := f.approveAgain(owner, second, f.mastodon, "ali"); got.Err != nil {
		t.Errorf("got %+v", got)
	}
	if tokens := f.mastodon.Tokens(); len(tokens) != 2 || slices.Contains(tokens, old) || !slices.Contains(tokens, bobs) {
		t.Errorf("the old token is still valid, or that of somebody else is not: %v", tokens)
	}
	// Somebody may still come back from an approval that they began before.
	if n := f.count("oauth_apps"); n != 3 {
		t.Errorf("there are %d applications", n)
	}
	f.exec("UPDATE oauth_approvals SET expires_at = now()")
	_, err := f.CompleteOAuth(t.Context(), owner, pending)
	wantError(t, "expired", err, service.ErrNotFound)
	_, err = f.RemoveConnection(t.Context(), owner, second.ID)
	must(t, err)
	if n := f.count("oauth_apps"); n != 2 { // the new one and that of bob
		t.Errorf("there are %d applications", n)
	}
	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "1", Username: "ali"})
	if checked, err := f.CheckConnection(t.Context(), owner, first.ID); err != nil || checked.State != service.StateActive {
		t.Errorf("got %+v, %v", checked, err)
	}
}
