package web

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"mikao/internal/config"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// account has the login and everything on one's own mikao user.
type account struct {
	*auth
	throttle *throttle
}

func (a *account) register(r chi.Router, pages *pages, api *api) {
	pages.handlePublic(r, loginPath, a.loginPage)
	pages.handle(r, "/settings/account", a.settingsPage)

	api.handlePublic(r, http.MethodPost, "/api/v1/login", a.logIn)
	api.handlePublic(r, http.MethodPost, "/api/v1/logout", a.logOut)
	api.handle(r, http.MethodPut, "/api/v1/me/password", a.changePassword)
	// Without an id: all but the one in use.
	api.handle(r, http.MethodDelete, "/api/v1/me/sessions", a.endOtherSessions)
	api.handle(r, http.MethodDelete, "/api/v1/me/sessions/{id}", a.endSession)
}

func (a *account) loginPage(r *http.Request, login *service.Login) (page, error) {
	next := localPath(r.URL.Query().Get("next"))
	if login != nil {
		return page{}, &redirectError{next}
	}
	return page{data: pagedata.Login{Next: next}}, nil
}

func (a *account) settingsPage(r *http.Request, login service.Login) (page, error) {
	sessions, err := a.service.ListSessions(r.Context(), login.Actor())
	if err != nil {
		return page{}, err
	}
	data := pagedata.AccountSettings{Name: login.User.Name, Sessions: []pagedata.Session{}}
	for _, session := range sessions {
		data.Sessions = append(data.Sessions, pagedata.Session{
			ID:         session.ID.String(),
			Current:    session.ID == login.SessionID,
			Address:    session.Client.Address.String(),
			UserAgent:  session.Client.UserAgent,
			CreatedAt:  session.CreatedAt.UTC(),
			LastUsedAt: session.LastUsedAt.UTC(),
		})
	}
	return page{data: data}, nil
}

func (a *account) logIn(w http.ResponseWriter, r *http.Request, previous *service.Login) error {
	var input struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	ctx, client, browser := r.Context(), a.client(r), cookie(r, browserCookie)
	known, err := a.service.IsKnownBrowser(ctx, input.Name, browser)
	if err != nil {
		return err
	}
	var started service.NewSession
	limits := loginLimits(input.Name, client.Address, browser, known)
	err = a.throttle.try(ctx, limits, func() error {
		user, err := a.service.VerifyLogin(ctx, input.Name, config.NewSecret(input.Password))
		if err != nil {
			return err
		}
		started, err = a.service.StartSession(ctx, user, config.Secret{}, client, browser)
		return err
	})
	if errors.Is(err, service.ErrWrongPassword) {
		return errWrongLogin
	}
	if err != nil {
		return err
	}
	setCookie(w, sessionCookie, started.Token, service.SessionMaxAge)
	setCookie(w, browserCookie, started.Browser, service.KnownBrowserMaxAge)
	if previous != nil {
		// The browser has just lost its cookie. If this fails, the
		// session expires by itself.
		_ = a.end(r, *previous)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// logOut succeeds without a session too: it may have ended already.
func (a *account) logOut(w http.ResponseWriter, r *http.Request, login *service.Login) error {
	if login != nil {
		if err := a.end(r, *login); err != nil {
			return err
		}
	}
	removeCookie(w, sessionCookie)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// end ends the session of a login, unless something else just has.
func (a *account) end(r *http.Request, login service.Login) error {
	err := a.service.EndSession(r.Context(), login.Actor(), login.SessionID)
	if errors.Is(err, service.ErrNotFound) || errors.Is(err, service.ErrNotAllowed) {
		return nil
	}
	return err
}

func (a *account) changePassword(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	client := a.client(r)
	var started service.NewSession
	err := a.throttle.try(r.Context(), passwordLimits(login.User.ID, client.Address), func() (err error) {
		started, err = a.service.ChangeOwnPassword(r.Context(), login.Actor(),
			service.Proof{Password: config.NewSecret(input.Current)}, config.NewSecret(input.Password), client)
		return err
	})
	if err != nil {
		return err
	}
	setCookie(w, sessionCookie, started.Token, service.SessionMaxAge)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *account) endSession(w http.ResponseWriter, r *http.Request, login service.Login) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := a.service.EndSession(r.Context(), login.Actor(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *account) endOtherSessions(w http.ResponseWriter, r *http.Request, login service.Login) error {
	if err := a.service.EndOtherSessions(r.Context(), login.Actor(), login.SessionID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
