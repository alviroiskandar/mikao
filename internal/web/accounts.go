package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"mikao/internal/misskey"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// The prefixes of all that concerns one account, which follows them as
// <user>@<host>.
const (
	accountPages = "/a/"
	accountsAPI  = "/api/v1/accounts/"
)

// connectionHeader has the id of the connection that a page shows. The account
// in the URL is another one if somebody else has logged in since, in another
// tab, who has connected the same account.
const connectionHeader = "Mikao-Connection"

// accounts turns the account in a URL into a connection of whoever is
// logged in. Whatever has an account in its URL is registered with page
// or operation, so that nothing can forget whose it is. Somebody else's
// account is not found, for administrators too.
type accounts struct {
	service *service.Service
	pages   *pages
	api     *api
}

// accountLoader is a loader for a page of an account that can be used.
type accountLoader func(*http.Request, service.Login, service.Connection) (page, error)

// page serves a page of an account at /a/<user>@<host><pattern>. If the
// connection cannot be used, that is what the page says instead, whether
// this was known before or load found out. Another spelling of the
// account leads to the usual one.
func (a *accounts) page(r chi.Router, pattern string, load accountLoader) {
	a.serve(r, pattern, false, load)
}

// pageInAnyState is page for what is of use even if the connection cannot be
// used. load must not need the server.
func (a *accounts) pageInAnyState(r chi.Router, pattern string, load accountLoader) {
	a.serve(r, pattern, true, load)
}

func (a *accounts) serve(r chi.Router, pattern string, inAnyState bool, load accountLoader) {
	a.pages.handle(r, accountPages+"{account}"+pattern, func(r *http.Request, login service.Login) (page, error) {
		written, rest := accountIn(strings.TrimPrefix(r.URL.EscapedPath(), pagesAPI), accountPages)
		c, err := a.find(r, login, written)
		if err != nil {
			return page{}, err
		}
		if written != c.Address() {
			to := accountPages + c.Address() + rest
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			return page{}, &redirectError{to}
		}
		var found page
		if c.State == service.StateActive || inAnyState {
			// Like operations, so that no page waits long for a server.
			ctx, cancel := context.WithTimeout(r.Context(), apiTimeout)
			found, err = load(r.WithContext(ctx), login, c)
			cancel()
			if saysUnusable(err) {
				now, readErr := a.service.GetConnection(r.Context(), login.Actor(), c.ID)
				if readErr != nil {
					return page{}, readErr
				}
				c = now
			}
		}
		if c.State != service.StateActive && !inAnyState {
			found, err = page{data: unusable(c)}, nil
		}
		found.connection = &c
		return found, aboutAccount(c, err)
	})
}

// operation registers an operation of the JSON API on an account, at
// /api/v1/accounts/<user>@<host><pattern>. The connection may be in any
// state, as an operation may be what repairs it; the service refuses the
// others. Every spelling of the account is accepted.
//
// Whatever changes something must say in connectionHeader which connection it
// is meant for. What only reads may.
func (a *accounts) operation(r chi.Router, method, pattern string, h connectionHandler) {
	a.operationWithin(r, apiTimeout, method, pattern, h)
}

// upload registers an operation that gets a file as its body, which can
// take longer than other operations. h has to limit how long it waits for
// the browser.
func (a *accounts) upload(r chi.Router, pattern string, h connectionHandler) {
	a.operationWithin(r, uploadTimeout, http.MethodPost, pattern, h)
}

func (a *accounts) operationWithin(r chi.Router, timeout time.Duration, method, pattern string, h connectionHandler) {
	a.api.handleWithin(r, timeout, method, accountsAPI+"{account}"+pattern, func(w http.ResponseWriter, r *http.Request, login service.Login) error {
		written, _ := accountIn(r.URL.EscapedPath(), accountsAPI)
		c, err := a.find(r, login, written)
		if err != nil {
			return err
		}
		shown := r.Header.Get(connectionHeader)
		if shown != c.ID.String() && (shown != "" || method != http.MethodGet) {
			return errOtherConnection
		}
		return aboutAccount(c, h(w, r, login, c))
	})
}

func (a *accounts) find(r *http.Request, login service.Login, written string) (service.Connection, error) {
	address, err := url.PathUnescape(written)
	if err != nil {
		return service.Connection{}, errNotFound
	}
	// Without an owner, the actor's own.
	return a.service.FindConnection(r.Context(), login.Actor(), address, nil)
}

// accountIn returns the account in a path as it is written there, and
// what follows it.
func accountIn(path, prefix string) (written, rest string) {
	path = strings.TrimPrefix(path, prefix)
	if slash := strings.IndexByte(path, '/'); slash >= 0 {
		return path[:slash], path[slash:]
	}
	return path, ""
}

// saysUnusable reports whether an error means that a connection is
// disabled or has no valid key.
func saysUnusable(err error) bool {
	for _, reason := range []error{
		service.ErrDisabled, service.ErrDisabledByAdministrator, service.ErrKeyInvalid, misskey.ErrKeyRefused,
	} {
		if errors.Is(err, reason) {
			return true
		}
	}
	return false
}

func unusable(c service.Connection) pagedata.AccountUnusable {
	data := pagedata.AccountUnusable{Account: newAccount(c)}
	if c.DisabledBy != "" {
		data.DisabledBy = &c.DisabledBy
	}
	return data
}

func newAccount(c service.Connection) pagedata.Account {
	return pagedata.Account{
		ID:          c.ID.String(),
		Address:     c.Address(),
		UserID:      c.RemoteID,
		DisplayName: c.DisplayName,
		AvatarURL:   c.AvatarURL,
		State:       c.State,
		Can:         c.Abilities(),
		Lacks:       c.Lacks(),
	}
}

// accountsOf returns the accounts of a user for the header, or the oldest
// of very many.
func accountsOf(r *http.Request, svc *service.Service, login service.Login) ([]pagedata.Account, error) {
	list, err := svc.ListConnections(r.Context(), login.Actor(), &login.User.ID, service.PageRequest{Limit: service.MaxLimit})
	if err != nil {
		return nil, err
	}
	problems, err := svc.CountScheduledProblems(r.Context(), login.Actor())
	if err != nil {
		return nil, err
	}
	accounts := make([]pagedata.Account, 0, len(list.Items))
	for _, c := range list.Items {
		account := newAccount(c)
		account.ScheduledProblems = problems[c.ID]
		accounts = append(accounts, account)
	}
	return accounts, nil
}
