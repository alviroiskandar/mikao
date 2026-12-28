package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mikao/internal/config"
	"mikao/internal/service"
)

// The cookies. Browsers accept the prefix only from the host itself, with
// Secure and for all paths, so neither a neighbouring host nor somebody
// on the network can set them. Chromium and Firefox take http://localhost
// as secure, so development needs no exception.
const (
	sessionCookie = "__Host-mikao-session"
	// browserCookie marks a browser in which somebody has logged in. It
	// is kept at the logout.
	browserCookie = "__Host-mikao-browser"
)

// auth finds out who sent a request.
type auth struct {
	service   *service.Service
	addresses *addresses
}

// login returns whose session a request has, or nil if it has no valid
// one. An error means that this could not be found out.
//
// It leaves the cookie of an ended session alone. The answer may arrive
// after that of a login or a change of the password in another tab, and
// would remove the new cookie.
func (a *auth) login(r *http.Request) (*service.Login, error) {
	token := cookie(r, sessionCookie)
	if token.Reveal() == "" {
		return nil, nil
	}
	login, err := a.service.Authenticate(r.Context(), token, a.client(r))
	if errors.Is(err, service.ErrNoSession) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &login, nil
}

func (a *auth) client(r *http.Request) service.Client {
	return service.Client{Address: a.addresses.client(r), UserAgent: r.UserAgent()}
}

func cookie(r *http.Request, name string) config.Secret {
	found, err := r.Cookie(name)
	if err != nil {
		return config.Secret{}
	}
	return config.NewSecret(found.Value)
}

func setCookie(w http.ResponseWriter, name string, value config.Secret, maxAge time.Duration) {
	http.SetCookie(w, newCookie(name, value.Reveal(), int(maxAge.Seconds())))
}

func removeCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, newCookie(name, "", -1))
}

func newCookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		// A link from another site still finds the reader logged in.
		SameSite: http.SameSiteLaxMode,
	}
}

const loginPath = "/login"

// loginURL returns the login page that leads back to the requested one.
func loginURL(r *http.Request) string {
	return loginPath + "?next=" + url.QueryEscape(r.URL.RequestURI())
}

// localPath returns next if it is a path within mikao, and otherwise the
// front page. Browsers read more as the start of another host than the
// two slashes: they take a backslash for a slash and skip tabs and line
// breaks, which url.Parse refuses.
func localPath(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil ||
		!strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.Contains(next, `\`) {
		return "/"
	}
	return next
}
