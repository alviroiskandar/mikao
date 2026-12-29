package web

import (
	"context"
	"crypto/rand"
	"net/http"
	"strconv"
	"uuid"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// adminSections are the parts of the administration, in the order of its
// navigation, and to whom each is offered.
var adminSections = []struct {
	path, label string
	offered     func(service.Administration) bool
}{
	{"/admin/users", "Users", func(a service.Administration) bool { return len(a.Roles) > 0 }},
	{adminConnectionsPath, "Connections", func(a service.Administration) bool { return a.ManageConnections }},
	{"/admin/audit", "Audit log", func(a service.Administration) bool { return a.ReadAudit }},
	{"/admin/settings", "Settings", func(a service.Administration) bool { return a.ChangeSettings }},
}

func adminSectionsFor(user service.User) []pagedata.AdminSection {
	may := service.AdministrationBy(user)
	sections := []pagedata.AdminSection{}
	for _, section := range adminSections {
		if section.offered(may) {
			sections = append(sections, pagedata.AdminSection{Path: section.path, Label: section.label})
		}
	}
	return sections
}

// adminPage is the loader of a page of the administration, which exists
// only for those who administer something. That matters where the service
// has an answer for everybody, such as about oneself.
func adminPage(load loader) loader {
	return func(r *http.Request, login service.Login) (page, error) {
		if len(adminSectionsFor(login.User)) == 0 {
			return page{}, errNotFound
		}
		return load(r, login)
	}
}

// admin has what administrators do to users, and the audit log. The
// service decides who may do what.
type admin struct{ *auth }

func (a *admin) register(r chi.Router, pages *pages, api *api) {
	pages.handle(r, "/admin", adminPage(func(_ *http.Request, login service.Login) (page, error) {
		return page{}, &redirectError{adminSectionsFor(login.User)[0].Path}
	}))
	pages.handle(r, "/admin/users", adminPage(a.usersPage))
	pages.handle(r, "/admin/users/new", adminPage(a.newUserPage))
	pages.handle(r, "/admin/users/{id}", adminPage(a.userPage))
	pages.handle(r, "/admin/audit", adminPage(a.auditPage))

	const users = "/api/v1/admin/users"
	api.handle(r, http.MethodGet, users, a.listUsers)
	api.handle(r, http.MethodPost, users, a.createUser)
	api.handle(r, http.MethodGet, users+"/{id}", a.changeUser(a.service.GetUser))
	api.handle(r, http.MethodDelete, users+"/{id}", a.deleteUser)
	api.handle(r, http.MethodPut, users+"/{id}/name", a.renameUser)
	api.handle(r, http.MethodPut, users+"/{id}/role", a.changeRole)
	api.handle(r, http.MethodPost, users+"/{id}/disable", a.changeUser(a.service.DisableUser))
	api.handle(r, http.MethodPost, users+"/{id}/enable", a.changeUser(a.service.EnableUser))
	api.handle(r, http.MethodPost, users+"/{id}/reset-password", a.resetPassword)
	api.handle(r, http.MethodPost, users+"/{id}/disable-totp", a.changeUser(a.service.DisableTOTP))
	api.handle(r, http.MethodGet, "/api/v1/admin/audit", a.listAudit)
}

func (a *admin) usersPage(r *http.Request, login service.Login) (page, error) {
	after := r.URL.Query().Get("after")
	users, err := a.service.ListUsers(r.Context(), login.Actor(), service.PageRequest{After: after})
	if err != nil {
		return page{}, err
	}
	return page{data: pagedata.AdminUsers{
		Users: apitypes.NewPage(users, apitypes.NewUser), First: after == "",
	}}, nil
}

func (a *admin) newUserPage(_ *http.Request, login service.Login) (page, error) {
	roles := service.AdministrationBy(login.User).Roles
	if len(roles) == 0 {
		return page{}, errNotFound
	}
	return page{data: pagedata.AdminNewUser{Roles: roles}}, nil
}

func (a *admin) userPage(r *http.Request, login service.Login) (page, error) {
	id, err := pathID(r)
	if err != nil {
		return page{}, err
	}
	user, err := a.service.GetUser(r.Context(), login.Actor(), id)
	if err != nil {
		return page{}, err
	}
	may := service.ActionsOn(login.User, user)
	roles := []authz.Role{}
	if may.ChangeRole {
		for _, role := range authz.Roles {
			if role != user.Role {
				roles = append(roles, role)
			}
		}
	}
	return page{data: pagedata.AdminUser{
		User:          apitypes.NewUser(user),
		Self:          user.ID == login.User.ID,
		Manage:        may.Manage,
		ResetPassword: may.ResetPassword,
		DisableTOTP:   may.DisableTOTP,
		Roles:         roles,
	}}, nil
}

func (a *admin) auditPage(r *http.Request, login service.Login) (page, error) {
	after := r.URL.Query().Get("after")
	entries, err := a.service.ListAudit(r.Context(), login.Actor(), service.PageRequest{After: after})
	if err != nil {
		return page{}, err
	}
	return page{data: pagedata.AdminAudit{
		Entries: apitypes.NewPage(entries, apitypes.NewAuditEntry), First: after == "",
	}}, nil
}

func (a *admin) listUsers(w http.ResponseWriter, r *http.Request, login service.Login) error {
	request, err := pageRequest(r)
	if err != nil {
		return err
	}
	users, err := a.service.ListUsers(r.Context(), login.Actor(), request)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewPage(users, apitypes.NewUser))
}

func (a *admin) listAudit(w http.ResponseWriter, r *http.Request, login service.Login) error {
	request, err := pageRequest(r)
	if err != nil {
		return err
	}
	entries, err := a.service.ListAudit(r.Context(), login.Actor(), request)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewPage(entries, apitypes.NewAuditEntry))
}

// createUser makes up the password, as resetPassword does. The answer is
// the only place where it ever appears.
func (a *admin) createUser(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Name string     `json:"name"`
		Role authz.Role `json:"role"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	password := rand.Text()
	user, err := a.service.CreateUser(r.Context(), login.Actor(), input.Name, input.Role, config.NewSecret(password))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, apitypes.NewUserWithPassword(user, password))
}

func (a *admin) resetPassword(w http.ResponseWriter, r *http.Request, login service.Login) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	password := rand.Text()
	user, err := a.service.ResetPassword(r.Context(), login.Actor(), id, config.NewSecret(password))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewUserWithPassword(user, password))
}

func (a *admin) renameUser(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Name string `json:"name"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	return a.changeUser(func(ctx context.Context, actor service.Actor, id uuid.UUID) (service.User, error) {
		return a.service.RenameUser(ctx, actor, id, input.Name)
	})(w, r, login)
}

func (a *admin) changeRole(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Role authz.Role `json:"role"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	return a.changeUser(func(ctx context.Context, actor service.Actor, id uuid.UUID) (service.User, error) {
		return a.service.ChangeRole(ctx, actor, id, input.Role)
	})(w, r, login)
}

type unrevokedAccounts struct {
	Unrevoked []string `json:"unrevokedAccounts"`
}

// deleteUser answers 204, or with the accounts whose access token could
// not be revoked, so that their user can do it.
func (a *admin) deleteUser(w http.ResponseWriter, r *http.Request, login service.Login) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	results, err := a.service.DeleteUser(r.Context(), login.Actor(), id)
	if err != nil {
		return err
	}
	if accounts := unrevoked(results); len(accounts) > 0 {
		return writeJSON(w, http.StatusOK, unrevokedAccounts{accounts})
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// unrevoked returns the accounts whose access token may still be valid.
func unrevoked(results []service.Revocation) (accounts []string) {
	for _, result := range results {
		if result.Err != nil {
			accounts = append(accounts, result.Connection.Address())
		}
	}
	return accounts
}

// changeUser runs an operation on the user the path names and answers
// with that user.
func (a *admin) changeUser(operation func(context.Context, service.Actor, uuid.UUID) (service.User, error)) func(http.ResponseWriter, *http.Request, service.Login) error {
	return func(w http.ResponseWriter, r *http.Request, login service.Login) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		user, err := operation(r.Context(), login.Actor(), id)
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, apitypes.NewUser(user))
	}
}

// pathID returns the id in the path of a request.
func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return uuid.UUID{}, errNotFound
	}
	return id, nil
}

// pageRequest reads which part of a list a request asks for.
func pageRequest(r *http.Request) (service.PageRequest, error) {
	query := r.URL.Query()
	request := service.PageRequest{After: query.Get("after")}
	if limit := query.Get("limit"); limit != "" {
		var err error
		if request.Limit, err = strconv.Atoi(limit); err != nil {
			return service.PageRequest{}, &service.InputError{Field: "limit", Problem: "must be a number"}
		}
	}
	return request, nil
}
