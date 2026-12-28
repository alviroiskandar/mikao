package misskeytest

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"
)

// Instances returns the running instances. It fails the test if they
// were never seeded.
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
	return c.Instances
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
// that has mikao's permissions. It is deleted when the test ends.
func (in *Instance) NewAccount(t testing.TB) Account {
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
		if err := in.Call(ctx, in.Admin.NativeToken, "admin/delete-account", params, nil); err != nil {
			t.Errorf("deleting the test account: %v", err)
		}
	})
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
