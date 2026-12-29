package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/service"
)

// crossposts has the operations on several accounts at once. They belong to
// the user and have no account in their URL, so that connectionHeader says
// nothing here: each names its connections by their ids, and the service
// refuses the whole if one is not the user's own. If somebody else has logged
// in since the page was loaded, that is so for all of them.
type crossposts struct {
	service *service.Service
	log     *slog.Logger
}

func (c *crossposts) register(r chi.Router, api *api) {
	const posts, sets = "/api/v1/me/crossposts", "/api/v1/me/account-sets"
	api.handle(r, http.MethodPost, posts, c.post)
	api.handle(r, http.MethodPost, posts+"/check", c.check)
	api.handle(r, http.MethodPost, posts+"/outcomes", c.lookUp)
	api.handle(r, http.MethodPost, posts+"/scheduled", c.schedule)
	api.handle(r, http.MethodPut, posts+"/scheduled", c.change)
	api.handle(r, http.MethodPost, posts+"/scheduled/cancel", c.cancel)

	api.handle(r, http.MethodGet, posts+"/copies", c.copies)
	api.handle(r, http.MethodPost, posts+"/deletions", c.deleteCopies)

	api.handle(r, http.MethodGet, sets, c.sets)
	api.handle(r, http.MethodPost, sets, c.saveSet)
	api.handle(r, http.MethodPut, sets+"/{id}", c.changeSet)
	api.handle(r, http.MethodDelete, sets+"/{id}", c.deleteSet)
}

type crossTarget struct {
	Connection uuid.UUID `json:"connection"`
	Key        string    `json:"key"`
	// Text is null for the text that all have.
	Text  *string                 `json:"text"`
	Files []service.ScheduledFile `json:"files"`
}

type crossPost struct {
	Post    service.Post  `json:"post"`
	Targets []crossTarget `json:"targets"`
}

func (p crossPost) asked() service.CrossPost {
	post := service.CrossPost{Post: p.Post}
	for _, t := range p.Targets {
		post.Targets = append(post.Targets, service.CrossTarget{ConnectionID: t.Connection, Key: t.Key, Text: t.Text, Files: t.Files})
	}
	return post
}

// answer writes what became of each account. That is a success even if some
// were refused: the body says so.
func (c *crossposts) answer(w http.ResponseWriter, r *http.Request, results []service.CrossResult, err error) error {
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewCrossPostResults(results, c.explain(r)))
}

// explain returns a function that describes the error of one account.
func (c *crossposts) explain(r *http.Request) func(service.Connection, error) apitypes.CrossPostProblem {
	return func(of service.Connection, err error) apitypes.CrossPostProblem {
		_, detail, known := describe(aboutAccount(of, err))
		if !known && !errors.Is(err, context.Canceled) {
			c.log.Error("a request for several accounts failed for one", "path", r.URL.Path, "error", err)
		}
		logRemote(r, c.log, err)
		return apitypes.CrossPostProblem{Code: detail.Code, Message: detail.Message}
	}
}

// copies finds the note that is deleted where the reader sees a copy of it, and
// those that were posted together with it.
// The connection in the query says whose page shows that.
func (c *crossposts) copies(w http.ResponseWriter, r *http.Request, login service.Login) error {
	id, err := uuid.Parse(r.URL.Query().Get("connection"))
	if err != nil {
		return &service.InputError{Field: "connection", Problem: "is not the id of a connection"}
	}
	copies, err := c.service.FindCopies(r.Context(), login.Actor(), id, r.URL.Query().Get("note"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewNoteCopies(copies, c.explain(r)))
}

func (c *crossposts) deleteCopies(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Notes []struct {
			Connection uuid.UUID `json:"connection"`
			ID         string    `json:"id"`
		} `json:"notes"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	var notes []service.OwnNote
	for _, n := range input.Notes {
		notes = append(notes, service.OwnNote{ConnectionID: n.Connection, ID: n.ID})
	}
	results, err := c.service.DeleteNotes(r.Context(), login.Actor(), notes)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewDeletions(results, c.explain(r)))
}

func (c *crossposts) post(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		crossPost
		// Draft is the same for all requests about one draft; see
		// service.CrossPost.
		Draft string `json:"draft"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	asked := input.asked()
	asked.Draft = input.Draft
	results, err := c.service.CrossPost(r.Context(), login.Actor(), asked)
	return c.answer(w, r, results, err)
}

func (c *crossposts) check(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		crossPost
		// At is when to post it, or null for now.
		At *time.Time `json:"at"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	results, err := c.service.CheckCrossPost(r.Context(), login.Actor(), input.asked(), input.At)
	return c.answer(w, r, results, err)
}

func (c *crossposts) lookUp(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Targets []crossTarget `json:"targets"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	var keys []service.CrossKey
	for _, t := range input.Targets {
		keys = append(keys, service.CrossKey{ConnectionID: t.Connection, Key: t.Key})
	}
	results, err := c.service.LookUpCrossPost(r.Context(), login.Actor(), keys)
	return c.answer(w, r, results, err)
}

func (c *crossposts) schedule(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		crossPost
		At time.Time `json:"at"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	results, err := c.service.CrossSchedule(r.Context(), login.Actor(), input.At, input.asked())
	return c.answer(w, r, results, err)
}

type crossScheduled struct {
	Connection uuid.UUID `json:"connection"`
	ID         uuid.UUID `json:"id"`
	seen
	Text *string `json:"text"`
}

func namedPosts(posts []crossScheduled) ([]service.CrossScheduledPost, error) {
	var named []service.CrossScheduledPost
	for _, p := range posts {
		if err := p.check(); err != nil {
			return nil, err
		}
		named = append(named, service.CrossScheduledPost{ConnectionID: p.Connection, ID: p.ID, Version: p.Version, Text: p.Text})
	}
	return named, nil
}

func (c *crossposts) change(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		At    time.Time        `json:"at"`
		Post  service.Post     `json:"post"`
		Posts []crossScheduled `json:"posts"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	posts, err := namedPosts(input.Posts)
	if err != nil {
		return err
	}
	results, err := c.service.EditCrossScheduled(r.Context(), login.Actor(), input.At, input.Post, posts)
	return c.answer(w, r, results, err)
}

func (c *crossposts) cancel(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Posts []crossScheduled `json:"posts"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	posts, err := namedPosts(input.Posts)
	if err != nil {
		return err
	}
	results, err := c.service.CancelCrossScheduled(r.Context(), login.Actor(), posts)
	return c.answer(w, r, results, err)
}

func (c *crossposts) sets(w http.ResponseWriter, r *http.Request, login service.Login) error {
	sets, err := c.service.ListAccountSets(r.Context(), login.Actor(), login.User.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewAccountSets(sets))
}

type accountSetInput struct {
	Name        string      `json:"name"`
	Connections []uuid.UUID `json:"connections"`
}

func (c *crossposts) saveSet(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input accountSetInput
	if err := decode(w, r, &input); err != nil {
		return err
	}
	set, err := c.service.CreateAccountSet(r.Context(), login.Actor(), input.Name, input.Connections)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, apitypes.NewAccountSet(set))
}

func accountSetID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return uuid.UUID{}, errNotFound
	}
	return id, nil
}

func (c *crossposts) changeSet(w http.ResponseWriter, r *http.Request, login service.Login) error {
	id, err := accountSetID(r)
	if err != nil {
		return err
	}
	var input accountSetInput
	if err := decode(w, r, &input); err != nil {
		return err
	}
	set, err := c.service.ChangeAccountSet(r.Context(), login.Actor(), id, input.Name, input.Connections)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewAccountSet(set))
}

func (c *crossposts) deleteSet(w http.ResponseWriter, r *http.Request, login service.Login) error {
	id, err := accountSetID(r)
	if err != nil {
		return err
	}
	if err := c.service.DeleteAccountSet(r.Context(), login.Actor(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
