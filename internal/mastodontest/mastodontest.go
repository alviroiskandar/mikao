// Package mastodontest gives tests access to the local Mastodon instances
// that deploy/mastodon runs. It signs in on their pages and approves
// applications there, as a person does in a browser; it is not mikao's
// Mastodon client.
//
// SSL_CERT_FILE must name the certificate of the instances' authority.
package mastodontest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StateEnv names the environment variable holding the directory with the
// password of all accounts and the file of credentials.
const StateEnv = "MIKAO_MASTODON_STATE"

const (
	passwordFile    = "password"
	credentialsFile = "credentials.json"
)

// Scopes are what mikao will ask for, all steps included, and what the samples
// and tests need.
const Scopes = "read:accounts read:statuses read:notifications read:follows read:search " +
	"write:statuses write:media write:favourites write:follows read:filters write:filters write:accounts write:blocks write:notifications"

// Credentials has the instances. Password is that of all their accounts.
type Credentials struct {
	Password  string      `json:"-"`
	Instances []*Instance `json:"instances"`
}

// Instance is one Mastodon server and its seeded accounts.
type Instance struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Version string `json:"version"`
	// AccountDomain is what follows the names of its accounts, which can be
	// another one than in URL.
	AccountDomain string `json:"accountDomain"`
	App           App    `json:"app"`
	// Scopes are those of App and of the tokens.
	Scopes string    `json:"scopes"`
	Users  []Account `json:"users"`

	password string
}

// App is an application that is registered at an instance.
type App struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// Account is an account with a token of the App for Scopes.
type Account struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Token    string `json:"token"`
}

// NewInstance returns an instance that is not seeded yet.
func (c Credentials) NewInstance(name, url string) *Instance {
	return &Instance{Name: name, URL: url, password: c.Password}
}

// Load reads the credentials from a directory. A missing file of
// credentials gives no instances.
func Load(directory string) (Credentials, error) {
	var c Credentials
	password, err := os.ReadFile(filepath.Join(directory, passwordFile)) //nolint:gosec // the path is the developer's own setting
	if err != nil {
		return c, err
	}
	c.Password = string(bytes.TrimSpace(password))
	path := filepath.Join(directory, credentialsFile)
	data, err := os.ReadFile(path) //nolint:gosec // as above
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	for _, in := range c.Instances {
		in.password = c.Password
	}
	return c, nil
}

// Save replaces the file of credentials; only its owner can read it.
func (c Credentials) Save(directory string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// CreateTemp makes the file with mode 0600.
	tmp, err := os.CreateTemp(directory, ".credentials-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(append(data, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(directory, credentialsFile))
}

// APIError is an error answer of Mastodon.
type APIError struct {
	Path   string
	Status int
	Text   string
}

func (e *APIError) Error() string { return fmt.Sprintf("%s: status %d: %s", e.Path, e.Status, e.Text) }

// Hosts returns the host of the instance and the one where it has its streams,
// as netguard.New takes them.
func (in *Instance) Hosts(ctx context.Context) (string, error) {
	var about struct {
		Configuration struct {
			URLs struct {
				Streaming string `json:"streaming"`
			} `json:"urls"`
		} `json:"configuration"`
	}
	if err := in.Call(ctx, "", http.MethodGet, "/api/v2/instance", nil, &about); err != nil {
		return "", err
	}
	streaming := strings.TrimPrefix(about.Configuration.URLs.Streaming, "wss://")
	return strings.TrimPrefix(in.URL, "https://") + "," + streaming, nil
}

const callTimeout = 30 * time.Second

// Call sends params as JSON, unless they are nil, and decodes the answer
// into out unless out is nil. An empty token makes an anonymous call. An
// error answer is returned as an *APIError.
func (in *Instance) Call(ctx context.Context, token, method, path string, params, out any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var body io.Reader
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	return in.send(ctx, token, method, path, "application/json", body, out)
}

// Upload uploads a picture with a description, and returns its id.
func (in *Instance) Upload(ctx context.Context, token, description string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	picture := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for i := range picture.Pix {
		picture.Pix[i] = uint8(i/2560 | 0x40) //nolint:gosec // some colours
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "sample.png")
	err = errors.Join(err, png.Encode(file, picture), form.WriteField("description", description), form.Close())
	if err != nil {
		return "", err
	}
	var made struct {
		ID string `json:"id"`
	}
	err = in.send(ctx, token, http.MethodPost, "/api/v2/media", form.FormDataContentType(), &body, &made)
	return made.ID, err
}

func (in *Instance) send(ctx context.Context, token, method, path, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, in.URL+path, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if res.StatusCode >= 300 {
		return &APIError{path, res.StatusCode, string(data[:min(len(data), 300)])}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
