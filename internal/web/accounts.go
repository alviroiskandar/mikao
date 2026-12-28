package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"mikao/internal/misskey"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// accountPages is the prefix of the pages of one account, which follows
// as <user>@<host>.
const accountPages = "/a/"

// accounts turns the account in a URL into a connection of whoever is
// logged in. Every page with an account in its URL is registered with
// page, so that none can forget whose it is. Somebody else's account is
// not found, for administrators too.
type accounts struct {
	service *service.Service
	pages   *pages
}

// accountLoader is a loader for a page of an account that can be used.
type accountLoader func(*http.Request, service.Login, service.Connection) (page, error)

// page serves a page of an account at /a/<user>@<host><pattern>. If the
// connection cannot be used, that is what the page says instead, whether
// this was known before or load found out. Another spelling of the
// account leads to the usual one.
func (a *accounts) page(r chi.Router, pattern string, load accountLoader) {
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
		if c.State == service.StateActive {
			found, err = load(r, login, c)
			if saysUnusable(err) {
				now, readErr := a.service.GetConnection(r.Context(), login.Actor(), c.ID)
				if readErr != nil {
					return page{}, readErr
				}
				c = now
			}
		}
		if c.State != service.StateActive {
			found, err = page{data: unusable(c)}, nil
		}
		found.connection = &c
		return found, err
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
		DisplayName: c.DisplayName,
		AvatarURL:   c.AvatarURL,
		State:       c.State,
	}
}

func (a *accounts) register(r chi.Router) {
	a.page(r, "/home", func(_ *http.Request, _ service.Login, c service.Connection) (page, error) {
		return page{data: pagedata.AccountHome{Account: newAccount(c)}}, nil
	})
}

// accountsOf returns the accounts of a user for the header, or the oldest
// of very many.
func accountsOf(r *http.Request, svc *service.Service, login service.Login) ([]pagedata.Account, error) {
	list, err := svc.ListConnections(r.Context(), login.Actor(), &login.User.ID, service.PageRequest{Limit: service.MaxLimit})
	if err != nil {
		return nil, err
	}
	accounts := make([]pagedata.Account, 0, len(list.Items))
	for _, c := range list.Items {
		accounts = append(accounts, newAccount(c))
	}
	return accounts, nil
}
