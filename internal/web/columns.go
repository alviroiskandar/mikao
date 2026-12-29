package web

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// columns has what advanced mode needs, besides the pages of accounts that
// its columns show.
type columns struct{ service *service.Service }

const columnsPath = "/columns"

func (c *columns) register(r chi.Router, pages *pages, api *api) {
	pages.handle(r, columnsPath, c.page)
	api.handle(r, http.MethodGet, "/api/v1/me/columns", c.read)
	api.handle(r, http.MethodPut, "/api/v1/me/columns", c.change)
}

func (c *columns) page(r *http.Request, login service.Login) (page, error) {
	layout, err := c.service.ReadColumns(r.Context(), login.Actor())
	return page{data: pagedata.Columns{Layout: layout}}, err
}

func (c *columns) read(w http.ResponseWriter, r *http.Request, login service.Login) error {
	layout, err := c.service.ReadColumns(r.Context(), login.Actor())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, layout)
}

func (c *columns) change(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var layout service.ColumnLayout
	if err := decode(w, r, &layout); err != nil {
		return err
	}
	layout, err := c.service.ChangeColumns(r.Context(), login.Actor(), layout)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, layout)
}
