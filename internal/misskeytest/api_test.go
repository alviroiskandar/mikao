//go:build misskey

package misskeytest

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestMisskeySmoke(t *testing.T) {
	versions := map[string]bool{}
	for _, in := range Instances(t) {
		versions[in.Version] = true
	}
	if n := len(Instances(t)); len(versions) != n {
		t.Errorf("got versions %v of %d instances, want different ones", versions, n)
	}

	Each(t, func(t *testing.T, in *Instance) {
		var meta struct {
			Version string `json:"version"`
			URI     string `json:"uri"`
		}
		if err := in.Call(t.Context(), "", "meta", nil, &meta); err != nil {
			t.Fatal(err)
		}
		if meta.Version != in.Version || meta.URI != in.URL {
			t.Errorf("got %+v, want version %s at %s", meta, in.Version, in.URL)
		}
		if len(in.Users) != 2 {
			t.Fatalf("got %d users, want 2", len(in.Users))
		}
		for _, user := range in.Users {
			var me struct {
				ID       string `json:"id"`
				Username string `json:"username"`
			}
			if err := in.Call(t.Context(), user.Token, "i", nil, &me); err != nil {
				t.Fatal(err)
			}
			if me.ID != user.ID || me.Username != user.Username {
				t.Errorf("got %+v, want %s with id %s", me, user.Username, user.ID)
			}
		}
	})
}

func TestMisskeySeedAgainChangesNothing(t *testing.T) {
	Each(t, func(t *testing.T, in *Instance) {
		count := func() (n int) {
			for _, user := range in.Users {
				var me struct {
					NotesCount int `json:"notesCount"`
				}
				if err := in.Call(t.Context(), user.Token, "i", nil, &me); err != nil {
					t.Fatal(err)
				}
				n += me.NotesCount
			}
			return n
		}
		before := count()
		if before == 0 {
			t.Error("there are no sample notes")
		}
		err := in.Seed(t.Context(), func() error {
			t.Error("the credentials changed")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if after := count(); after != before {
			t.Errorf("got %d notes, had %d", after, before)
		}
	})
}

// The permissions of a key can be found out because Misskey checks them
// before it checks parameters.
func TestMisskeyPermissionComesBeforeParameters(t *testing.T) {
	probes := []struct{ permission, endpoint string }{
		{"write:drive", "drive/files/delete"},
		{"write:following", "following/create"},
		{"write:notes", "notes/delete"},
		{"write:notifications", "notifications/create"},
		{"write:reactions", "notes/reactions/create"},
		{"write:votes", "notes/polls/vote"},
	}
	Each(t, func(t *testing.T, in *Instance) {
		// Two accounts, since limits count per account and endpoint.
		with := in.NewAccount(t).Token
		without := in.NewToken(t, in.NewAccount(t), "read:account")
		for _, p := range probes {
			err := in.Call(t.Context(), with, p.endpoint, nil, nil)
			if got := ErrorCode(err); got != "INVALID_PARAM" {
				t.Errorf("%s with %s: got %v, want INVALID_PARAM", p.endpoint, p.permission, err)
			}
			err = in.Call(t.Context(), without, p.endpoint, nil, nil)
			if got := ErrorCode(err); got != "PERMISSION_DENIED" {
				t.Errorf("%s without %s: got %v, want PERMISSION_DENIED", p.endpoint, p.permission, err)
			}
		}
	})
}

// Limits are checked before permissions, so testing a key counts too.
func TestMisskeyRateLimitSaysWhenToRetry(t *testing.T) {
	Each(t, func(t *testing.T, in *Instance) {
		token := in.NewToken(t, in.NewLimitedAccount(t))
		// Misskey allows one call a second to notes/delete, and servers
		// that limit everything two to users/followers.
		endpoint, unlimited := "notes/delete", "PERMISSION_DENIED"
		if in.Unlimited != "" {
			endpoint, unlimited = "users/followers", "INVALID_PARAM"
		}
		var err error
		for range 5 {
			err = in.Call(t.Context(), token, endpoint, nil, nil)
			if ErrorCode(err) != unlimited {
				break
			}
		}
		var limited *APIError
		if !errors.As(err, &limited) || limited.Status != http.StatusTooManyRequests || limited.Code != "RATE_LIMIT_EXCEEDED" {
			t.Fatalf("got %v, want status 429 and RATE_LIMIT_EXCEEDED", err)
		}
		after := limited.Header.Get("Retry-After")
		if seconds, err := strconv.Atoi(after); err != nil || seconds < 0 || seconds > 1 {
			t.Errorf("got Retry-After %q, want 0 or 1", after)
		}
	})
}

func TestMisskeyTokenRevokesItself(t *testing.T) {
	Each(t, func(t *testing.T, in *Instance) {
		account := in.NewAccount(t)
		token := in.NewToken(t, account)
		revoke := func(target string) error {
			return in.Call(t.Context(), token, "i/revoke-token", map[string]string{"token": target}, nil)
		}
		if !in.KeysRevokeThemselves(t) {
			if err := revoke(token); ErrorCode(err) != "ACCESS_DENIED" {
				t.Errorf("revoking itself: got %v, want ACCESS_DENIED", err)
			}
			if err := in.Call(t.Context(), token, "i", nil, nil); ErrorCode(err) != "PERMISSION_DENIED" {
				t.Errorf("using the token that was not revoked: got %v, want PERMISSION_DENIED", err)
			}
			return
		}
		if err := revoke(account.Token); ErrorCode(err) != "PERMISSION_DENIED" {
			t.Errorf("revoking another token: got %v, want PERMISSION_DENIED", err)
		}
		if err := revoke(token); err != nil {
			t.Fatal(err)
		}
		if err := in.Call(t.Context(), token, "i", nil, nil); ErrorCode(err) != "AUTHENTICATION_FAILED" {
			t.Errorf("using the revoked token: got %v, want AUTHENTICATION_FAILED", err)
		}
		if err := in.Call(t.Context(), account.Token, "i", nil, nil); err != nil {
			t.Errorf("using the other token: %v", err)
		}
	})
}

// Misskey allows one, other servers a few.
func TestMisskeyAllowsFewScheduledNotes(t *testing.T) {
	Each(t, func(t *testing.T, in *Instance) {
		if !in.Has(t, "notes/drafts/create") {
			t.Skip("the server has no scheduled notes of this kind")
		}
		// The permission needed for this differs between releases.
		account := in.NewAccount(t)
		schedule := func() error {
			return in.Call(t.Context(), account.NativeToken, "notes/drafts/create", map[string]any{
				"text":                "later",
				"scheduledAt":         time.Now().Add(24 * time.Hour).UnixMilli(),
				"isActuallyScheduled": true,
			}, nil)
		}
		if err := schedule(); err != nil {
			t.Fatal(err)
		}
		var err error
		for n := 1; err == nil && n <= 20; n++ {
			err = schedule()
		}
		if code := ErrorCode(err); code != "TOO_MANY_SCHEDULED_NOTES" && code != "TOO_MANY_DRAFTS" {
			t.Errorf("got %v, want TOO_MANY_SCHEDULED_NOTES or TOO_MANY_DRAFTS", err)
		}
	})
}

func TestMisskeyNativeTokensHave16Characters(t *testing.T) {
	Each(t, func(t *testing.T, in *Instance) {
		account := in.NewAccount(t)
		for _, a := range append(slices.Clone(in.Users), in.Admin, account) {
			if len(a.NativeToken) != 16 {
				t.Errorf("%s: the native token has %d characters, want 16", a.Username, len(a.NativeToken))
			}
		}
		if len(account.Token) != 32 {
			t.Errorf("the access token has %d characters, want 32", len(account.Token))
		}
	})
}

func TestMisskeyStreamingReadsAuthorizationHeader(t *testing.T) {
	Each(t, func(t *testing.T, in *Instance) {
		account := in.NewAccount(t)
		// An anonymous connection is accepted as well. That the header is
		// read shows in Misskey refusing a wrong token in it.
		for _, c := range []struct {
			name, token string
			want        int
		}{
			{"valid", account.Token, http.StatusSwitchingProtocols},
			{"wrong", "wrong", http.StatusUnauthorized},
			{"without read:account", in.NewToken(t, account, "write:notes"), http.StatusUnauthorized},
		} {
			if got := openStream(t, in, c.token); got != c.want {
				t.Errorf("%s token: got status %d, want %d", c.name, got, c.want)
			}
		}
	})
}

// openStream asks for a WebSocket and returns the status of the answer.
func openStream(t *testing.T, in *Instance, token string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, in.URL+"/streaming", nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"Authorization":         "Bearer " + token,
		"Connection":            "Upgrade",
		"Upgrade":               "websocket",
		"Sec-WebSocket-Version": "13",
		"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
	} {
		req.Header.Set(name, value)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}
