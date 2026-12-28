package misskeytest

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// InstancesEnv names the environment variable that has the names of the
// instances to test, separated by spaces. Without it, all are tested.
const InstancesEnv = "MIKAO_MISSKEY_INSTANCES"

// Instances returns the instances to test. It fails the test if they were
// never seeded.
func Instances(t testing.TB) []*Instance {
	t.Helper()
	path := os.Getenv(CredentialsEnv)
	if path == "" {
		t.Fatalf("%s is not set; run the tests with \"make test-misskey\"", CredentialsEnv)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Instances) == 0 {
		t.Fatalf("no Misskey instances in %s; run \"make misskey-up\"", path)
	}
	names := strings.Fields(os.Getenv(InstancesEnv))
	if len(names) == 0 {
		return c.Instances
	}
	var chosen []*Instance
	for _, name := range names {
		i := slices.IndexFunc(c.Instances, func(in *Instance) bool { return in.Name == name })
		if i < 0 {
			t.Fatalf("no instance %q in %s; run \"make forks-up\"", name, path)
		}
		chosen = append(chosen, c.Instances[i])
	}
	return chosen
}

// Each runs f as a parallel subtest against every instance.
func Each(t *testing.T, f func(t *testing.T, in *Instance)) {
	t.Helper()
	for _, in := range Instances(t) {
		t.Run(in.Name, func(t *testing.T) {
			t.Parallel()
			f(t, in)
		})
	}
}

// NewAccount makes an account for this test only, with an access token
// that has mikao's permissions. It is deleted when the test ends. If the
// server limits calls that Misskey does not limit, it does so for people and
// not for this account; see NewLimitedAccount.
func (in *Instance) NewAccount(t testing.TB) Account {
	t.Helper()
	return in.newAccount(t, true)
}

// NewLimitedAccount is NewAccount with all limits of the server.
func (in *Instance) NewLimitedAccount(t testing.TB) Account {
	t.Helper()
	return in.newAccount(t, false)
}

func (in *Instance) newAccount(t testing.TB, unlimited bool) Account {
	t.Helper()
	// Misskey allows 20 characters. A name is never free again, even
	// after its account is deleted.
	name := "t_" + strings.ToLower(rand.Text()[:18])
	a, err := in.createAccount(t.Context(), in.Admin.NativeToken, name, rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The test's own context has ended by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		params := map[string]string{"userId": a.ID}
		err := in.Call(ctx, in.Admin.NativeToken, "admin/delete-account", params, nil)
		var e *APIError
		if errors.As(err, &e) && e.Status == http.StatusNotFound { // Not every server has it.
			err = in.Call(ctx, in.Admin.NativeToken, "admin/accounts/delete", params, nil)
		}
		if err != nil {
			t.Errorf("deleting the test account: %v", err)
		}
	})
	if unlimited {
		if err := in.liftLimits(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	a.Permissions = Permissions
	a.Token = in.NewToken(t, a, Permissions...)
	return a
}

// NewToken makes an access token with the given permissions.
func (in *Instance) NewToken(t testing.TB, a Account, permissions ...string) string {
	t.Helper()
	if permissions == nil {
		permissions = []string{}
	}
	token, err := in.createToken(t.Context(), a.NativeToken, permissions)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// Has reports whether the server has an endpoint.
func (in *Instance) Has(t testing.TB, endpoint string) bool {
	t.Helper()
	var names []string
	if err := in.Call(t.Context(), "", "endpoints", nil, &names); err != nil {
		t.Fatal(err)
	}
	return slices.Contains(names, endpoint)
}

// TakesWithNotes reports whether the server knows a parameter of
// notes/create. It ignores those that it does not.
func (in *Instance) TakesWithNotes(t testing.TB, parameter string) bool {
	t.Helper()
	var answer struct {
		Params []struct{ Name string }
	}
	if err := in.Call(t.Context(), "", "endpoint", map[string]string{"endpoint": "notes/create"}, &answer); err != nil {
		t.Fatal(err)
	}
	if len(answer.Params) == 0 {
		t.Fatal("the server does not say what notes/create takes")
	}
	for _, p := range answer.Params {
		if p.Name == parameter {
			return true
		}
	}
	return false
}

// KeysRevokeThemselves reports whether an access token can revoke itself.
// Misskey can do that since 2026.9.0. Elsewhere it takes a login token.
func (in *Instance) KeysRevokeThemselves(t testing.TB) bool {
	t.Helper()
	// Without a parameter it revokes nothing.
	switch err := in.Call(t.Context(), in.Users[0].Token, "i/revoke-token", nil, nil); ErrorCode(err) {
	case "INVALID_PARAM":
		return true
	case "ACCESS_DENIED":
		return false
	default:
		t.Fatalf("whether a token can revoke itself: got %v", err)
		return false
	}
}

// Revoke makes an access token invalid, as its owner does in the settings.
func (in *Instance) Revoke(t testing.TB, a Account, token string) {
	t.Helper()
	if err := in.Call(t.Context(), a.NativeToken, "i/revoke-token", map[string]string{"token": token}, nil); err != nil {
		t.Fatal(err)
	}
}
