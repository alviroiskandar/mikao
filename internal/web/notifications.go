package web

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// notifications has the page and the operations for notifications. Nothing
// but the operation for it marks any as read.
type notifications struct {
	service *service.Service
}

func (n *notifications) register(r chi.Router, api *api, accounts *accounts) {
	accounts.page(r, "/notifications", func(r *http.Request, login service.Login, c service.Connection) (page, error) {
		request := notificationsRequest(r)
		found, err := n.service.ReadNotifications(r.Context(), login.Actor(), c.ID, request)
		if err != nil {
			return page{}, err
		}
		return page{data: pagedata.Notifications{
			Notifications: apitypes.NewNotificationPage(found), First: request.Until == "" && request.Since == "",
		}}, nil
	})
	accounts.operation(r, http.MethodGet, "/notifications", func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		found, err := n.service.ReadNotifications(r.Context(), login.Actor(), c.ID, notificationsRequest(r))
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, apitypes.NewNotificationPage(found))
	})
	accounts.operation(r, http.MethodPost, "/notifications/read", n.markRead)
	api.handle(r, http.MethodGet, "/api/v1/me/unread-notifications", n.countUnread)
}

// pageNotifications is how many notifications a page has, before similar
// ones are grouped.
const pageNotifications = 30

func notificationsRequest(r *http.Request) service.NotificationsRequest {
	query := r.URL.Query()
	return service.NotificationsRequest{Until: query.Get("until"), Since: query.Get("since"), Limit: pageNotifications}
}

func (n *notifications) markRead(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	// Seen is the newest one that the reader has seen, or empty if they
	// have seen that there are none.
	var input struct {
		Seen *string `json:"seen"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if input.Seen == nil {
		return &service.InputError{Field: "seen", Problem: "is missing"}
	}
	mark, err := n.service.MarkNotificationsRead(r.Context(), login.Actor(), c.ID, input.Seen)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewReadMark(mark))
}

func (n *notifications) countUnread(w http.ResponseWriter, r *http.Request, login service.Login) error {
	counts, err := n.service.CountUnread(r.Context(), login.Actor())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewUnreadCounts(counts))
}
