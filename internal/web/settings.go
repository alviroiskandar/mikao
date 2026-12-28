package web

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// settings has the page for the system settings.
type settings struct{ service *service.Service }

func (s *settings) register(r chi.Router, pages *pages, api *api) {
	pages.handle(r, "/admin/settings", adminPage(s.page))
	api.handle(r, http.MethodPut, "/api/v1/admin/settings/{name}", s.change)
}

func (s *settings) page(r *http.Request, login service.Login) (page, error) {
	list, err := s.service.ListSettings(r.Context(), login.Actor())
	if err != nil {
		return page{}, err
	}
	data := pagedata.SystemSettings{Settings: []pagedata.Setting{}}
	for _, setting := range list {
		data.Settings = append(data.Settings, pagedata.Setting{
			Name:        setting.Name,
			Kind:        pagedata.SettingKind(setting.Kind),
			Title:       setting.Title,
			Description: setting.Description,
			Value:       setting.Value,
		})
	}
	return page{data: data}, nil
}

func (s *settings) change(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Value string `json:"value"`
		// Seen is the value the page showed.
		Seen *string `json:"seen"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if input.Seen == nil {
		return &service.InputError{Field: "seen", Problem: "is missing"}
	}
	_, err := s.service.ChangeSetting(r.Context(), login.Actor(), chi.URLParam(r, "name"), input.Value, input.Seen)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
