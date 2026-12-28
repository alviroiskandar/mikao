package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/config"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// miAuthReturnPath is where a server sends the browser after its user has
// approved mikao. The URL of a Misskey server then has the parameter
// "session", which is a secret until the key has been collected, and that of
// a Mastodon server "code" and "state". It is one path for both, since those
// who run mikao keep its query out of the logs of their proxies.
const miAuthReturnPath = "/settings/connections/miauth"

// connections has the pages and operations on one's own connections.
type connections struct {
	service *service.Service
	// origin is that of mikao, or empty if it is not configured.
	origin string
	log    *slog.Logger
}

func (c *connections) register(r chi.Router, pages *pages, api *api, accounts *accounts) {
	pages.handle(r, "/settings/connections", c.page)
	pages.handlePublic(r.With(noReferrer), miAuthReturnPath, c.returnPage)

	api.handle(r, http.MethodPost, "/api/v1/me/connections/server", c.checkServer)
	api.handle(r, http.MethodPost, "/api/v1/me/connections", c.connect)
	api.handle(r, http.MethodPost, "/api/v1/me/miauth", c.beginMiAuth)
	api.handle(r, http.MethodPost, "/api/v1/me/miauth/complete", c.completeMiAuth)
	api.handle(r, http.MethodPost, "/api/v1/me/oauth/complete", c.completeOAuth)

	accounts.operation(r, http.MethodGet, "", c.show)
	accounts.operation(r, http.MethodPost, "/check", change(c.service.CheckConnection))
	accounts.operation(r, http.MethodPost, "/enable", change(c.service.EnableConnection))
	accounts.operation(r, http.MethodPost, "/disable", change(c.service.DisableConnection))
	accounts.operation(r, http.MethodPut, "/key", c.replaceKey)
	accounts.operation(r, http.MethodPost, "/miauth", c.beginMiAuthAgain)
	accounts.operation(r, http.MethodDelete, "", c.remove)
}

// noReferrer keeps the URL of a page out of the requests for its files,
// which a proxy may log.
func noReferrer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (c *connections) page(r *http.Request, login service.Login) (page, error) {
	list, err := c.service.ListConnections(r.Context(), login.Actor(), &login.User.ID,
		service.PageRequest{After: r.URL.Query().Get("after")})
	if err != nil {
		return page{}, err
	}
	open, err := c.service.NewConnectionsOpen(r.Context(), login.Actor())
	if err != nil {
		return page{}, err
	}
	limit, reached, err := c.service.ConnectionLimit(r.Context(), login.Actor())
	if err != nil {
		return page{}, err
	}
	shown := apitypes.NewPage(list, apitypes.NewConnection)
	data := pagedata.ConnectionSettings{Connections: shown.Items, Next: shown.Next, Open: open}
	if reached {
		data.LimitReached = &limit
	}
	return page{data: data}, nil
}

// returnPage does nothing with the session in the URL, since a GET must
// not change anything. The page takes it out of the URL and sends it once
// the reader says so. It is for everybody: the redirect to the login
// would write the session into another URL.
func (c *connections) returnPage(_ *http.Request, login *service.Login) (page, error) {
	data := pagedata.MiAuthReturn{}
	if login != nil {
		data.User = login.User.Name
	}
	return page{data: data}, nil
}

// newServer is what somebody should know of a server before they connect an
// account there.
type newServer struct {
	KeyEnd service.KeyEnd `json:"keyEnd"`
}

func (c *connections) checkServer(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Server string `json:"server"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	found, err := c.service.CheckNewServer(r.Context(), login.Actor(), login.User.ID, input.Server)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, newServer{found.KeyEnd})
}

func (c *connections) connect(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Server string `json:"server"`
		Key    string `json:"key"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	made, err := c.service.Connect(r.Context(), login.Actor(), login.User.ID, input.Server, config.NewSecret(input.Key))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, apitypes.NewConnection(made))
}

// miAuthPage is the page of a Misskey server that the browser has to go
// to next.
type miAuthPage struct {
	URL string `json:"url"`
}

func (c *connections) beginMiAuth(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Server string `json:"server"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	callback, err := c.callback(r)
	if err != nil {
		return err
	}
	url, err := c.service.BeginMiAuth(r.Context(), login.Actor(), input.Server, callback)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, miAuthPage{url})
}

func (c *connections) beginMiAuthAgain(w http.ResponseWriter, r *http.Request, login service.Login, connection service.Connection) error {
	callback, err := c.callback(r)
	if err != nil {
		return err
	}
	url, err := c.service.BeginMiAuthAgain(r.Context(), login.Actor(), connection.ID, callback)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, miAuthPage{url})
}

// callback returns the URL of returnPage. Without a configured origin it
// takes the one that the browser itself says the page of this request
// has, which no other site can choose. The host of the request and the
// headers of proxies are not used: they may be another host's or lack the
// scheme.
func (c *connections) callback(r *http.Request) (string, error) {
	origin := c.origin
	if origin == "" {
		var err error
		origin, err = config.PublicOrigin(r.Header.Get("Origin"))
		if err != nil || origin == "" {
			return "", errOriginUnknown
		}
	}
	return origin + miAuthReturnPath, nil
}

func (c *connections) completeMiAuth(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Session string `json:"session"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	result, err := c.service.CompleteMiAuth(r.Context(), login.Actor(), config.NewSecret(input.Session))
	return c.approved(w, r, result, err)
}

func (c *connections) completeOAuth(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		App   string `json:"app"`
		State string `json:"state"`
		Code  string `json:"code"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	result, err := c.service.CompleteOAuth(r.Context(), login.Actor(), service.OAuthReturn{
		App: input.App, State: config.NewSecret(input.State), Code: config.NewSecret(input.Code),
	})
	return c.approved(w, r, result, err)
}

// approved answers with what completing an approval led to.
func (c *connections) approved(w http.ResponseWriter, r *http.Request, result service.Revocation, err error) error {
	if errors.Is(err, service.ErrNotFound) {
		return errMiAuthEnded
	}
	if err != nil {
		return err
	}
	logUnrevoked(r, c.log, result)
	// For a new connection there was no old key, so none is left.
	return writeJSON(w, http.StatusOK, apitypes.NewReplacedKey(result))
}

func (c *connections) replaceKey(w http.ResponseWriter, r *http.Request, login service.Login, connection service.Connection) error {
	var input struct {
		Key string `json:"key"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	result, err := c.service.ReplaceKey(r.Context(), login.Actor(), connection.ID, config.NewSecret(input.Key))
	if err != nil {
		return err
	}
	logUnrevoked(r, c.log, result)
	return writeJSON(w, http.StatusOK, apitypes.NewReplacedKey(result))
}

// show tells the browser whether an account is still one's own and in use.
// It asks no server.
func (c *connections) show(w http.ResponseWriter, _ *http.Request, _ service.Login, connection service.Connection) error {
	return writeJSON(w, http.StatusOK, apitypes.NewConnection(connection))
}

func (c *connections) remove(w http.ResponseWriter, r *http.Request, login service.Login, connection service.Connection) error {
	result, err := c.service.RemoveConnection(r.Context(), login.Actor(), connection.ID)
	if err != nil {
		return err
	}
	logUnrevoked(r, c.log, result)
	return writeJSON(w, http.StatusOK, apitypes.NewRemovedConnection(result))
}

// logUnrevoked logs why a key may still be valid. The answer says only
// that it may.
func logUnrevoked(r *http.Request, log *slog.Logger, result service.Revocation) {
	if result.Err != nil {
		log.Info("an access token could not be revoked", "method", r.Method, "path", r.URL.Path, "error", result.Err)
	}
}

// connectionHandler answers a request about a connection that was found.
type connectionHandler func(http.ResponseWriter, *http.Request, service.Login, service.Connection) error

// change returns the handler of an operation that needs nothing but the
// connection.
func change(operation func(context.Context, service.Actor, uuid.UUID) (service.Connection, error)) connectionHandler {
	return func(w http.ResponseWriter, r *http.Request, login service.Login, connection service.Connection) error {
		changed, err := operation(r.Context(), login.Actor(), connection.ID)
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, apitypes.NewConnection(changed))
	}
}
