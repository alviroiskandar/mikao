package mastodon

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// oldestAPI is Mastodon's number for the API of 4.7.0, the oldest supported
// release.
const oldestAPI = 11

// UnsupportedError means that a server runs other software, or a release of
// Mastodon that is too old.
type UnsupportedError struct {
	// Software and Version are what the server calls them.
	Software, Version string
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("the server runs %q %q", e.Software, e.Version)
}

// OtherAddressError means that a server calls itself by another address
// than the one it was asked at.
type OtherAddressError struct{ Address string }

func (e *OtherAddressError) Error() string {
	return fmt.Sprintf("the server calls itself %q", e.Address)
}

// CheckServer makes sure that a supported release of Mastodon answers, and
// that the address is its own name for itself: many servers can be reached
// in other ways too. It needs no token. Besides *Error, the error can be an
// *UnsupportedError or an *OtherAddressError.
//
// Programs with a similar API are not good enough. GoToSocial, for one,
// ignores what keeps a direct post from going to somebody by mistake. So
// both the name of the software and the number of the API must be
// Mastodon's.
func (c *Client) CheckServer(ctx context.Context) (Instance, error) {
	instance, err := c.checkServer(ctx)
	var e *Error
	if errors.As(err, &e) && errors.Is(e.Kind, ErrNotFound) {
		// Mastodon has all that is asked for.
		e.Kind = ErrNotMastodon
	}
	return instance, err
}

func (c *Client) checkServer(ctx context.Context) (Instance, error) {
	software, err := c.software(ctx)
	if err != nil {
		return Instance{}, err
	}
	if software.Software != "mastodon" {
		return Instance{}, &software
	}
	instance, err := c.Instance(ctx)
	if err != nil {
		return Instance{}, err
	}
	if instance.APIVersions.Mastodon < oldestAPI {
		return Instance{}, &software
	}
	address, err := c.address(ctx)
	if err != nil {
		return Instance{}, err
	}
	if own, err := c.guard.Parse(address); err != nil || own != c.origin {
		return Instance{}, &OtherAddressError{clean(address, nil)}
	}
	return instance, nil
}

// Instance describes the server. It needs no token.
func (c *Client) Instance(ctx context.Context) (Instance, error) {
	return readOne[Instance](ctx, c, request{path: "/api/v2/instance", anonymous: true})
}

// software asks for what every server of the fediverse tells. Mastodon has
// it at this address; one that has it elsewhere is not Mastodon.
func (c *Client) software(ctx context.Context) (UnsupportedError, error) {
	var found UnsupportedError
	err := c.do(ctx, request{path: "/nodeinfo/2.0", anonymous: true, decode: func(a answer) error {
		var info struct {
			Software struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"software"`
		}
		if err := json.Unmarshal(a.body, &info); err != nil {
			return decodeError(err)
		}
		if info.Software.Name == "" {
			return errors.New("the answer lacks essential fields")
		}
		found = UnsupportedError{clean(info.Software.Name, nil), clean(info.Software.Version, nil)}
		return nil
	}})
	return found, err
}

// address returns the address of the server's web pages. Instance has only
// the domain of its accounts.
func (c *Client) address(ctx context.Context) (string, error) {
	var issuer string
	err := c.do(ctx, request{path: "/.well-known/oauth-authorization-server", anonymous: true, decode: func(a answer) error {
		var metadata struct {
			Issuer string `json:"issuer"`
		}
		if err := json.Unmarshal(a.body, &metadata); err != nil {
			return decodeError(err)
		}
		if metadata.Issuer == "" {
			return errors.New("the answer lacks essential fields")
		}
		issuer = metadata.Issuer
		return nil
	}})
	return issuer, err
}

// ReadScopes are what the calls of this package need.
var ReadScopes = []string{"read:accounts", "read:follows", "read:search", "read:statuses"}

// NewApp is an application to register.
type NewApp struct {
	Name string
	// RedirectURI is where the server sends the browser after the approval.
	RedirectURI string
	// Scopes are all that it will ever ask for.
	Scopes []string
}

// App is a registered application. It takes its secret to revoke the tokens
// it got.
type App struct {
	ClientID string
	Secret   Secret
}

// RegisterApp registers an application. The server keeps it for good, and
// gives everybody who approves it one token, however often they do. It
// allows five registrations in ten minutes for each address.
func (c *Client) RegisterApp(ctx context.Context, n NewApp) (App, error) {
	var app App
	err := c.do(ctx, request{
		method: http.MethodPost, path: "/api/v1/apps", anonymous: true, change: true,
		form: url.Values{
			"client_name": {n.Name}, "redirect_uris": {n.RedirectURI}, "scopes": {strings.Join(n.Scopes, " ")},
		},
		decode: func(a answer) error {
			var found struct {
				ClientID     string `json:"client_id"`
				ClientSecret string `json:"client_secret"`
			}
			if err := json.Unmarshal(a.body, &found); err != nil {
				return decodeError(err)
			}
			if found.ClientID == "" || found.ClientSecret == "" {
				return errors.New("the answer lacks essential fields")
			}
			app = App{found.ClientID, NewSecret(found.ClientSecret)}
			return nil
		},
	})
	return app, err
}

// Approval is what an application asks a user to approve.
type Approval struct {
	App App
	// RedirectURI must be the one that was registered.
	RedirectURI string
	Scopes      []string
	// State comes back with the code. It must be a new RandomSecret, and so
	// must Verifier, which proves to the server that whoever brings the code
	// is who asked for it. Who sees the way back knows the state and the
	// code, but not the verifier.
	State, Verifier Secret
}

// ApprovalURL returns the page of the server on which a user approves. It
// has the state in it.
func (c *Client) ApprovalURL(a Approval) string {
	challenge := sha256.Sum256([]byte(a.Verifier.Reveal()))
	return c.origin.String() + "/oauth/authorize?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {a.App.ClientID},
		"redirect_uri":          {a.RedirectURI},
		"scope":                 {strings.Join(a.Scopes, " ")},
		"state":                 {a.State.Reveal()},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
		// Otherwise Mastodon asks nothing if the user has approved the same
		// before, and nobody sees which account it is that gets connected.
		"force_login": {"true"},
	}.Encode()
}

// Grant is what a user has approved.
type Grant struct {
	Token  Secret
	Scopes []string
}

// Redeem gets the token for a code, which works once and for ten minutes.
// If the code is not good any more, the error has the code "invalid_grant".
func (c *Client) Redeem(ctx context.Context, a Approval, code Secret) (Grant, error) {
	var grant Grant
	err := c.do(ctx, request{
		method: http.MethodPost, path: "/oauth/token", anonymous: true, change: true,
		form: url.Values{
			"grant_type": {"authorization_code"}, "code": {code.Reveal()}, "redirect_uri": {a.RedirectURI},
			"client_id": {a.App.ClientID}, "client_secret": {a.App.Secret.Reveal()}, "code_verifier": {a.Verifier.Reveal()},
		},
		secrets: []Secret{code, a.App.Secret, a.Verifier, a.State},
		decode: func(answer answer) error {
			var found struct {
				Token string `json:"access_token"`
				Scope string `json:"scope"`
			}
			// Nobody else knows of a token, so nothing may make it get lost.
			if err := json.Unmarshal(answer.body, &found); err != nil && found.Token == "" {
				return decodeError(err)
			}
			if found.Token == "" {
				return errors.New("the answer lacks essential fields")
			}
			grant = Grant{NewSecret(found.Token), strings.Fields(found.Scope)}
			return nil
		},
	})
	return grant, err
}

// KnowsApp reports whether the server still has an application. Its
// administrators can delete one, or begin anew with an empty database.
func (c *Client) KnowsApp(ctx context.Context, app App) (bool, error) {
	// A server refuses an unknown application before it looks at the token.
	// This token is nobody's, so nothing changes.
	err := c.do(ctx, request{
		method: http.MethodPost, path: "/oauth/revoke", anonymous: true,
		form: url.Values{
			"token": {"none"}, "client_id": {app.ClientID}, "client_secret": {app.Secret.Reveal()},
		},
		secrets: []Secret{app.Secret},
	})
	var e *Error
	if errors.As(err, &e) && errors.Is(e.Kind, ErrRefused) && e.Code != "" {
		return false, nil
	}
	return err == nil, err
}

// RevokeToken makes the client's token invalid, which only the application
// can that got it. It is no error if the token was invalid already.
func (c *Client) RevokeToken(ctx context.Context, app App) error {
	return c.do(ctx, request{
		method: http.MethodPost, path: "/oauth/revoke", anonymous: true, change: true, urgent: true,
		form: url.Values{
			"token": {c.token.Reveal()}, "client_id": {app.ClientID}, "client_secret": {app.Secret.Reveal()},
		},
		secrets: []Secret{app.Secret},
	})
}

// Me returns the account the token belongs to.
func (c *Client) Me(ctx context.Context) (Me, error) {
	return readOne[Me](ctx, c, request{path: "/api/v1/accounts/verify_credentials"})
}
