package web

import (
	"context"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

const adminConnectionsPath = "/admin/connections"

// adminConnections has what administrators see of the connections of
// others, and do to them. Nothing here uses a connection.
type adminConnections struct {
	service *service.Service
	log     *slog.Logger
}

func (a *adminConnections) register(r chi.Router, pages *pages, api *api) {
	pages.handle(r, adminConnectionsPath, adminPage(a.page))
	for _, operation := range []struct {
		method, pattern string
		handle          connectionHandler
	}{
		{http.MethodPost, "/disable", withoutAnswer(a.service.DisableConnection)},
		{http.MethodPost, "/enable", withoutAnswer(a.service.EnableConnection)},
		{http.MethodDelete, "", a.remove},
	} {
		api.handle(r, operation.method, "/api/v1"+adminConnectionsPath+"/{id}"+operation.pattern, a.managed(operation.handle))
	}
}

// managed finds the connection for an operation by its id, which names it
// among those of all users. One's own are not found here: for them one is
// no administrator.
func (a *adminConnections) managed(h connectionHandler) func(http.ResponseWriter, *http.Request, service.Login) error {
	return func(w http.ResponseWriter, r *http.Request, login service.Login) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return errNotFound
		}
		c, err := a.service.GetConnection(r.Context(), login.Actor(), id)
		if err != nil {
			return err
		}
		if c.OwnerID == login.User.ID {
			return errNotFound
		}
		return h(w, r, login, c)
	}
}

// withoutAnswer returns the handler of an operation that needs nothing
// but the connection. Administrators are not told more about it than the
// page shows them.
func withoutAnswer(operation func(context.Context, service.Actor, uuid.UUID) (service.Connection, error)) connectionHandler {
	return func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		if _, err := operation(r.Context(), login.Actor(), c.ID); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// removedConnection tells administrators what is left to do, and where.
type removedConnection struct {
	Account    string `json:"account"`
	Server     string `json:"server"`
	KeyRevoked bool   `json:"keyRevoked"`
}

func (a *adminConnections) remove(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	result, err := a.service.RemoveConnection(r.Context(), login.Actor(), c.ID)
	if err != nil {
		return err
	}
	logUnrevoked(r, a.log, result)
	return writeJSON(w, http.StatusOK, removedConnection{result.Connection.Address(), result.Connection.Origin, result.Err == nil})
}

// page lists the connections that the reader may manage, or with the
// parameter "owner" those of one user.
func (a *adminConnections) page(r *http.Request, login service.Login) (page, error) {
	query := r.URL.Query()
	data := pagedata.AdminConnections{Connections: []pagedata.ManagedConnection{}}
	var owner *uuid.UUID
	if text := query.Get("owner"); text != "" {
		id, err := uuid.Parse(text)
		if err != nil {
			return page{}, errNotFound
		}
		if id == login.User.ID {
			// As their owner, one may do more, and needs no role.
			return page{}, &redirectError{"/settings/connections"}
		}
		user, err := a.service.GetUser(r.Context(), login.Actor(), id)
		if err != nil {
			return page{}, err
		}
		owner = &id
		data.Owner = &apitypes.Owner{ID: id.String(), Name: user.Name}
	}
	list, err := a.service.ListConnections(r.Context(), login.Actor(), owner, service.PageRequest{After: query.Get("after")})
	if err != nil {
		return page{}, err
	}
	for _, c := range list.Items {
		shown := pagedata.ManagedConnection{
			ID:        c.ID.String(),
			Own:       c.OwnerID == login.User.ID,
			Owner:     c.OwnerName,
			Account:   c.Address(),
			State:     c.State,
			CreatedAt: c.CreatedAt.UTC(),
			CheckedAt: c.CheckedAt.UTC(),
		}
		if c.DisabledBy != "" {
			shown.DisabledBy = &c.DisabledBy
		}
		data.Connections = append(data.Connections, shown)
	}
	if list.Next != "" {
		data.Next = &list.Next
	}
	return page{data: data}, nil
}
