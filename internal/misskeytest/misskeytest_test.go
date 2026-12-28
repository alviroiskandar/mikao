package misskeytest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCredentialsAreReadableByTheirOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	empty, err := Load(path)
	if err != nil || len(empty.Instances) != 0 {
		t.Fatalf("missing file: got %v, %v", empty, err)
	}

	want := Credentials{Instances: []*Instance{{Name: "one", Admin: Account{Password: "secret"}}}}
	// The mode must not come from the file being replaced.
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := want.Save(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("got mode %v, want 0600", info.Mode())
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Error("a damaged file gave no error")
	}
}

func TestCallReportsErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/plain" {
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = fmt.Fprint(w, `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"later"}}`)
	}))
	defer srv.Close()
	in := &Instance{URL: srv.URL}

	err := in.Call(t.Context(), "", "json", nil, nil)
	var e *APIError
	if !errors.As(err, &e) || e.Status != 429 || e.Code != "RATE_LIMIT_EXCEEDED" || e.Header.Get("Retry-After") != "7" {
		t.Errorf("got %#v", err)
	}
	if err := in.Call(t.Context(), "", "plain", nil, nil); !errors.As(err, &e) || e.Status != 502 || e.Code != "" {
		t.Errorf("got %#v", err)
	}
}

// Seeding may stop at any point, such as between making an account and
// saving its token. The next run must complete it.
func TestSeedContinuesAfterInterruption(t *testing.T) {
	defer func(d time.Duration) { signInPause = d }(signInPause)
	signInPause = 0

	stopped := errors.New("stopped")
	for stopAt := 1; ; stopAt++ {
		srv := newFakeMisskey(t)
		saved := []byte(`{}`)
		saves := 0
		save := func(in *Instance) func() error {
			return func() error {
				if saves++; saves == stopAt {
					return stopped
				}
				var err error
				saved, err = json.Marshal(in)
				return err
			}
		}

		first := &Instance{URL: srv.URL}
		err := first.Seed(t.Context(), save(first))
		if err == nil {
			if stopAt < 5 {
				t.Errorf("seeding saved only %d times", saves)
			}
			return
		}
		if !errors.Is(err, stopped) {
			t.Fatal(err)
		}

		var second Instance
		if err := json.Unmarshal(saved, &second); err != nil {
			t.Fatal(err)
		}
		second.URL = srv.URL
		if err := second.Seed(t.Context(), save(&second)); err != nil {
			t.Fatalf("after stopping at save %d: %v", stopAt, err)
		}
		if len(second.Users) != 2 || second.Admin.NativeToken == "" || second.Users[1].Token == "" {
			t.Errorf("after stopping at save %d: got %+v", stopAt, second)
		}
	}
}

func TestSeedRefusesUnknownAdministrator(t *testing.T) {
	srv := newFakeMisskey(t)
	save := func() error { return nil }
	if err := (&Instance{URL: srv.URL}).Seed(t.Context(), save); err != nil {
		t.Fatal(err)
	}
	err := (&Instance{URL: srv.URL}).Seed(t.Context(), save)
	if err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Errorf("got %v", err)
	}
}

// newFakeMisskey answers the calls Seed makes about accounts and tokens;
// everything about notes succeeds.
func newFakeMisskey(t *testing.T) *httptest.Server {
	passwords := map[string]string{}
	tokens := map[string]bool{}
	fail := func(w http.ResponseWriter, code string) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":{"code":%q}}`, code)
	}
	native := func(name string) string {
		tokens["native-"+name] = true
		return "native-" + name
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&p)
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token != "" && !tokens[token] {
			fail(w, "AUTHENTICATION_FAILED")
			return
		}
		_, exists := passwords[p.Username]
		switch strings.TrimPrefix(r.URL.Path, "/api/") {
		case "meta":
			_, _ = fmt.Fprintf(w, `{"version":"1","requireSetup":%t}`, len(passwords) == 0)
		case "admin/accounts/create":
			if exists || (token == "") != (len(passwords) == 0) {
				fail(w, "ACCESS_DENIED")
				return
			}
			passwords[p.Username] = p.Password
			_, _ = fmt.Fprintf(w, `{"id":%q,"token":%q}`, p.Username, native(p.Username))
		case "users/show":
			if !exists {
				fail(w, "NO_SUCH_USER")
				return
			}
			_, _ = fmt.Fprint(w, `{}`)
		case "signin-flow":
			if !exists || passwords[p.Username] != p.Password {
				fail(w, "")
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":%q,"i":%q}`, p.Username, native(p.Username))
		case "miauth/gen-token":
			access := fmt.Sprintf("access-%d", len(tokens))
			tokens[access] = true
			_, _ = fmt.Fprintf(w, `{"token":%q}`, access)
		case "users/notes":
			_, _ = fmt.Fprint(w, `[]`)
		default:
			_, _ = fmt.Fprint(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}
