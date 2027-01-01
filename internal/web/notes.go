package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// notes has the pages and operations for reading notes with an account.
//
// A page of notes has the same data as the operation of the JSON API that
// loads more of them, and takes the same query.
type notes struct {
	service *service.Service
}

func (n *notes) register(r chi.Router, accounts *accounts) {
	for _, name := range service.Timelines {
		accounts.page(r, "/"+string(name), func(r *http.Request, login service.Login, c service.Connection) (page, error) {
			request := notesRequest(r)
			found, err := n.service.ReadTimeline(r.Context(), login.Actor(), c.ID, name, request)
			if err != nil {
				return page{}, err
			}
			first := request.Until == "" && request.Since == ""
			return page{data: pagedata.Timeline{Name: name, Notes: apitypes.NewNotePage(found), First: first}}, nil
		})
		accounts.operation(r, http.MethodGet, "/timelines/"+string(name), func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
			found, err := n.service.ReadTimeline(r.Context(), login.Actor(), c.ID, name, notesRequest(r))
			if err != nil {
				return err
			}
			return writeJSON(w, http.StatusOK, apitypes.NewNotePage(found))
		})
	}
	accounts.page(r, "/notes/{id}", n.thread)
	accounts.operation(r, http.MethodGet, "/notes/{id}/replies", n.replies)
	accounts.operation(r, http.MethodGet, "/hashtags", n.hashtags)
	accounts.page(r, "/tags/{hashtag}", n.hashtagPage)
	accounts.operation(r, http.MethodGet, "/hashtags/{hashtag}/notes", n.hashtagNotes)
	accounts.page(r, "/notes/{id}/reactions", n.reactionsPage)
	accounts.operation(r, http.MethodGet, "/notes/{id}/reactions", n.reactions)
}

func (n *notes) reactionsPage(r *http.Request, login service.Login, c service.Connection) (page, error) {
	reaction, request := r.URL.Query().Get("reaction"), usersRequest(r)
	found, err := n.service.ReadNoteReactions(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"), reaction, request)
	if err != nil {
		return page{}, err
	}
	return page{data: pagedata.NoteReactions{
		Note: apitypes.NewNote(found.Note), Reaction: reaction, Users: apitypes.NewPage(found.Users, apitypes.NewUserReaction), First: request.After == "",
	}}, nil
}

func (n *notes) reactions(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := n.service.ReadReactions(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"), r.URL.Query().Get("reaction"), usersRequest(r))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewPage(found, apitypes.NewUserReaction))
}

func (n *notes) hashtags(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := n.service.PopularHashtags(r.Context(), login.Actor(), c.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewHashtags(found))
}

func (n *notes) hashtagPage(r *http.Request, login service.Login, c service.Connection) (page, error) {
	name, err := hashtagInURL(r)
	if err != nil {
		return page{}, err
	}
	request := notesRequest(r)
	found, err := n.service.ReadHashtag(r.Context(), login.Actor(), c.ID, name, request)
	if err != nil {
		return page{}, err
	}
	return page{data: pagedata.HashtagNotes{
		Hashtag: name, Notes: apitypes.NewNotePage(found), First: request.Until == "" && request.Since == "",
	}}, nil
}

func (n *notes) hashtagNotes(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	name, err := hashtagInURL(r)
	if err != nil {
		return err
	}
	found, err := n.service.ReadHashtag(r.Context(), login.Actor(), c.ID, name, notesRequest(r))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewNotePage(found))
}

// hashtagInURL returns the name without "#". It can have any letters, and chi
// decodes them only if the path has no escapes that are not needed.
func hashtagInURL(r *http.Request) (string, error) {
	name := chi.URLParam(r, "hashtag")
	if r.URL.RawPath != "" {
		var err error
		if name, err = url.PathUnescape(name); err != nil {
			return "", errNotFound
		}
	}
	return strings.TrimPrefix(name, "#"), nil
}

// pageNotes is how many notes a page of a list has.
const pageNotes = 30

// notesRequest reads which part of a list of notes a URL asks for.
func notesRequest(r *http.Request) service.NotesRequest {
	query := r.URL.Query()
	return service.NotesRequest{Until: query.Get("until"), Since: query.Get("since"), Limit: pageNotes}
}

func (n *notes) thread(r *http.Request, login service.Login, c service.Connection) (page, error) {
	after := r.URL.Query().Get("after")
	found, err := n.service.ReadThread(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"), after)
	if err != nil {
		return page{}, err
	}
	return page{data: pagedata.NoteThread{Thread: apitypes.NewThread(found), First: after == ""}}, nil
}

func (n *notes) replies(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := n.service.ReadReplies(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"), r.URL.Query().Get("after"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewReplies(found))
}
