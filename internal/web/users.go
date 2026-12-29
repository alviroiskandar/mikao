package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"uuid"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// users has the pages and operations on the users of Misskey: profiles,
// their notes, followers, and requests to follow the account.
//
// Pages name a user as people do. Operations take the id, which the page
// has: it stays with the user whom the reader sees, and saves a call.
type users struct {
	service *service.Service
}

// pageUsers is how many users a page of a list has.
const pageUsers = 30

func (u *users) register(r chi.Router, accounts *accounts) {
	accounts.page(r, "/users/{acct}", u.profile(false))
	accounts.page(r, "/users/{acct}/with-replies", u.profile(true))
	accounts.operation(r, http.MethodGet, "/users/{id}/notes", u.notes(false))
	accounts.operation(r, http.MethodGet, "/users/{id}/notes/with-replies", u.notes(true))
	for _, list := range service.FollowLists {
		accounts.page(r, "/users/{acct}/"+string(list), u.followsPage(list))
		accounts.operation(r, http.MethodGet, "/users/{id}/"+string(list), u.follows(list))
	}
	accounts.operation(r, http.MethodPost, "/users/{id}/follow", changeFollow(u.service.Follow))
	accounts.operation(r, http.MethodDelete, "/users/{id}/follow", changeFollow(u.service.Unfollow))
	accounts.operation(r, http.MethodDelete, "/users/{id}/follow-request", changeFollow(u.service.CancelFollowRequest))

	accounts.page(r, "/follow-requests", u.requestsPage)
	accounts.operation(r, http.MethodGet, "/follow-requests", u.requests)
	accounts.operation(r, http.MethodGet, "/photos", u.photos)
	accounts.operation(r, http.MethodPost, "/follow-requests/{id}/accept", answerRequest(u.service.AcceptFollowRequest))
	accounts.operation(r, http.MethodPost, "/follow-requests/{id}/reject", answerRequest(u.service.RejectFollowRequest))
}

// find returns the profile of the user in the URL of a page. A user has one
// URL: other spellings lead there. Most of them are recognized before the
// server is asked, but only the server knows how its users write their
// names.
func (u *users) find(r *http.Request, login service.Login, c service.Connection) (service.Profile, error) {
	_, rest := accountIn(strings.TrimPrefix(r.URL.EscapedPath(), pagesAPI), accountPages)
	written, rest, _ := strings.Cut(strings.TrimPrefix(rest, "/users/"), "/")
	// A link may have escapes that are not needed.
	asked, err := url.PathUnescape(written)
	if err != nil {
		return service.Profile{}, errNotFound
	}
	redirect := func(name service.UserName) error {
		to := accountPages + c.Address() + "/users/" + name.String()
		if rest != "" {
			to += "/" + rest
		}
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		return &redirectError{to}
	}
	name, err := service.ParseUserName(asked, c.Host)
	if err != nil {
		return service.Profile{}, err
	}
	if name.String() != asked {
		return service.Profile{}, redirect(name)
	}
	p, err := u.service.ReadProfile(r.Context(), login.Actor(), c.ID, name)
	if err != nil {
		return service.Profile{}, err
	}
	if p.Name != name {
		return service.Profile{}, redirect(p.Name)
	}
	return p, nil
}

func (u *users) profile(withReplies bool) accountLoader {
	return func(r *http.Request, login service.Login, c service.Connection) (page, error) {
		p, err := u.find(r, login, c)
		if err != nil {
			return page{}, err
		}
		request := notesRequest(r)
		found, err := u.service.ReadUserNotes(r.Context(), login.Actor(), c.ID, service.UserRef{ID: p.User.ID}, withReplies, request)
		if err != nil {
			return page{}, err
		}
		return page{data: pagedata.UserProfile{
			Profile: apitypes.NewProfile(p), Notes: apitypes.NewNotePage(found), WithReplies: withReplies,
			First: request.Until == "" && request.Since == "",
		}}, nil
	}
}

func (u *users) notes(withReplies bool) connectionHandler {
	return func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		found, err := u.service.ReadUserNotes(r.Context(), login.Actor(), c.ID, userInURL(r), withReplies, notesRequest(r))
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, apitypes.NewNotePage(found))
	}
}

func userInURL(r *http.Request) service.UserRef { return service.UserRef{ID: chi.URLParam(r, "id")} }

func usersRequest(r *http.Request) service.PageRequest {
	return service.PageRequest{After: r.URL.Query().Get("after"), Limit: pageUsers}
}

func (u *users) followsPage(list service.FollowList) accountLoader {
	return func(r *http.Request, login service.Login, c service.Connection) (page, error) {
		p, err := u.find(r, login, c)
		if err != nil {
			return page{}, err
		}
		request := usersRequest(r)
		data := pagedata.UserList{Profile: apitypes.NewProfile(p), List: list, First: request.After == ""}
		found, err := u.service.ReadFollows(r.Context(), login.Actor(), c.ID, service.UserRef{ID: p.User.ID}, list, request)
		if errors.Is(err, service.ErrListHidden) {
			data.Hidden = true
		} else if err != nil {
			return page{}, err
		}
		data.Users = apitypes.NewPage(found, apitypes.NewListedUser)
		return page{data: data}, nil
	}
}

func (u *users) follows(list service.FollowList) connectionHandler {
	return func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		found, err := u.service.ReadFollows(r.Context(), login.Actor(), c.ID, userInURL(r), list, usersRequest(r))
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, apitypes.NewPage(found, apitypes.NewListedUser))
	}
}

func changeFollow(change func(context.Context, service.Actor, uuid.UUID, service.UserRef) (*service.Profile, error)) connectionHandler {
	return func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		after, err := change(r.Context(), login.Actor(), c.ID, userInURL(r))
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, apitypes.NewFollowChange(after))
	}
}

func (u *users) requestsPage(r *http.Request, login service.Login, c service.Connection) (page, error) {
	request := usersRequest(r)
	found, err := u.service.ReadFollowRequests(r.Context(), login.Actor(), c.ID, request)
	if err != nil {
		return page{}, err
	}
	return page{data: pagedata.FollowRequests{
		Requests: apitypes.NewPage(found, apitypes.NewFollowRequest), First: request.After == "",
	}}, nil
}

func (u *users) requests(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := u.service.ReadFollowRequests(r.Context(), login.Actor(), c.ID, usersRequest(r))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewPage(found, apitypes.NewFollowRequest))
}

func answerRequest(answer func(context.Context, service.Actor, uuid.UUID, service.UserRef) error) connectionHandler {
	return func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		if err := answer(r.Context(), login.Actor(), c.ID, userInURL(r)); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// photos has the ids in the query, parted by commas.
func (u *users) photos(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := u.service.UserPhotos(r.Context(), login.Actor(), c.ID, strings.Split(r.URL.Query().Get("ids"), ","))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.UserPhotos{Items: found})
}
