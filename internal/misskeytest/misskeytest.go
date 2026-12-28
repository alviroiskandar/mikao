// Package misskeytest gives tests access to the local Misskey instances
// that deploy/misskey runs. It makes accounts and access tokens on them;
// it is not mikao's Misskey client.
package misskeytest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CredentialsEnv names the environment variable holding the path of the
// credentials file.
const CredentialsEnv = "MIKAO_MISSKEY_CREDENTIALS" //nolint:gosec // the name of a variable, not a secret

// Permissions are the permissions mikao asks for, as listed in section 4
// of the design.
var Permissions = []string{
	"read:account",
	"read:following",
	"read:notifications",
	"write:drive",
	"write:following",
	"write:notes",
	"write:notifications",
	"write:reactions",
	"write:votes",
}

// Credentials is the content of the credentials file.
type Credentials struct {
	Instances []*Instance `json:"instances"`
}

// Instance is one Misskey server and its seeded accounts.
type Instance struct {
	Name    string    `json:"name"`
	URL     string    `json:"url"`
	Version string    `json:"version"`
	Admin   Account   `json:"admin"`
	Users   []Account `json:"users"`
	// Unlimited is the id of a role without rate limits, on a server that
	// limits everything. It is empty on others.
	Unlimited string `json:"unlimited,omitempty"`
}

// Account is a Misskey account. NativeToken can do anything the account
// can; Token has the given permissions only.
type Account struct {
	ID          string   `json:"id"`
	Username    string   `json:"username"`
	Password    string   `json:"password"`
	NativeToken string   `json:"nativeToken"`
	Token       string   `json:"token,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// Load reads the credentials file. A missing file gives no instances.
func Load(path string) (Credentials, error) {
	var c Credentials
	data, err := os.ReadFile(path) //nolint:gosec // the path is the developer's own setting
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Save replaces the credentials file; only its owner can read it.
func (c Credentials) Save(path string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// CreateTemp makes the file with mode 0600.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".misskey-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(append(data, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// APIError is an error answer of Misskey.
type APIError struct {
	Endpoint string
	Status   int
	Header   http.Header
	Code     string
	Message  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: status %d, %s: %s", e.Endpoint, e.Status, e.Code, e.Message)
}

// ErrorCode returns Misskey's code for err, or "" if err is not an
// answer of Misskey.
func ErrorCode(err error) string {
	var e *APIError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

var client = &http.Client{Timeout: 30 * time.Second}

// Call posts params to an endpoint, such as "notes/create", and decodes
// the answer into out unless out is nil. An empty token makes an
// anonymous call. An error answer is returned as an *APIError.
func (in *Instance) Call(ctx context.Context, token, endpoint string, params, out any) error {
	if params == nil {
		params = struct{}{}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, in.URL+"/api/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("%s: %w", endpoint, err)
	}
	if res.StatusCode >= 300 {
		var answer struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		// An answer that is not JSON leaves the code empty.
		_ = json.Unmarshal(data, &answer)
		return &APIError{endpoint, res.StatusCode, res.Header, answer.Error.Code, answer.Error.Message}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: %w", endpoint, err)
	}
	return nil
}

// limitsEverything reports whether the server has a rate limit for calls
// that Misskey does not limit. Such a server says so in its answers.
func (in *Instance) limitsEverything(ctx context.Context) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, in.URL+"/api/meta", strings.NewReader("{}"))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return false, err
	}
	_ = res.Body.Close()
	return res.Header.Get("X-RateLimit-Remaining") != "", nil
}

// createUnlimited makes a role without rate limits and returns its id.
func (in *Instance) createUnlimited(ctx context.Context) (string, error) {
	var role struct {
		ID string `json:"id"`
	}
	err := in.Call(ctx, in.Admin.NativeToken, "admin/roles/create", map[string]any{
		"name": "unlimited", "description": "", "color": nil, "iconUrl": nil, "target": "manual", "condFormula": struct{}{},
		"isPublic": false, "isModerator": false, "isAdministrator": false, "asBadge": false,
		"canEditMembersByModerator": false, "displayOrder": 0,
		"policies": map[string]any{"rateLimitFactor": map[string]any{"useDefault": false, "priority": 2, "value": 0}},
	}, &role)
	return role.ID, err
}

// liftLimits must come before the first call of the account: the server
// remembers its limits for a minute.
func (in *Instance) liftLimits(ctx context.Context, a Account) error {
	if in.Unlimited == "" {
		return nil
	}
	params := map[string]string{"roleId": in.Unlimited, "userId": a.ID}
	return in.Call(ctx, in.Admin.NativeToken, "admin/roles/assign", params, nil)
}

// createAccount makes an account. The very first one on an instance is
// made with an empty adminToken and becomes the administrator.
func (in *Instance) createAccount(ctx context.Context, adminToken, username, password string) (Account, error) {
	var created struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	params := map[string]string{"username": username, "password": password}
	if err := in.Call(ctx, adminToken, "admin/accounts/create", params, &created); err != nil {
		return Account{}, err
	}
	return Account{ID: created.ID, Username: username, Password: password, NativeToken: created.Token}, nil
}

// createToken makes an access token for the owner of nativeToken.
func (in *Instance) createToken(ctx context.Context, nativeToken string, permissions []string) (string, error) {
	var created struct {
		Token string `json:"token"`
	}
	params := map[string]any{"session": nil, "name": "mikao", "permission": permissions}
	err := in.Call(ctx, nativeToken, "miauth/gen-token", params, &created)
	return created.Token, err
}
