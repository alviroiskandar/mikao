package web

import (
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// scheduled has the pages and operations for scheduled posts.
type scheduled struct {
	service *service.Service
}

func (s *scheduled) register(r chi.Router, accounts *accounts) {
	accounts.pageInAnyState(r, "/scheduled", func(r *http.Request, login service.Login, c service.Connection) (page, error) {
		list, err := s.service.ListScheduled(r.Context(), login.Actor(), c.ID)
		return page{data: pagedata.Scheduled{Posts: apitypes.NewScheduledPosts(c, list)}}, err
	})
	accounts.page(r, "/scheduled/{id}", s.edit)

	accounts.operation(r, http.MethodPost, "/scheduled", s.create)
	accounts.operation(r, http.MethodPut, "/scheduled/{id}", s.change)
	accounts.operation(r, http.MethodDelete, "/scheduled/{id}", s.cancel)
	accounts.operation(r, http.MethodPost, "/scheduled/{id}/retry", s.retry)
	accounts.operation(r, http.MethodPost, "/scheduled/{id}/resolve", s.resolve)
}

func scheduledID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return uuid.UUID{}, errNotFound
	}
	return id, nil
}

func (s *scheduled) edit(r *http.Request, login service.Login, c service.Connection) (page, error) {
	id, err := scheduledID(r)
	if err != nil {
		return page{}, err
	}
	p, composer, gone, err := s.service.ReadScheduledComposer(r.Context(), login.Actor(), c.ID, id)
	if err != nil {
		return page{}, err
	}
	all := r.URL.Query().Has("all") && len(p.Together) > 1
	data := pagedata.EditScheduled{Post: apitypes.NewScheduledPost(c, p), Gone: gone, All: all}
	if p.Editable() {
		found := apitypes.NewComposer(composer)
		data.Composer = &found
	}
	return page{data: data}, nil
}

// plan is a post with its time.
type plan struct {
	At         time.Time                    `json:"at"`
	Post       service.Post                 `json:"post"`
	Files      []service.ScheduledFile      `json:"files"`
	Recipients []service.ScheduledRecipient `json:"recipients"`
}

func (p plan) content() service.ScheduledContent {
	return service.ScheduledContent{Post: p.Post, Files: p.Files, Recipients: p.Recipients}
}

func (s *scheduled) create(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	var input struct {
		submission
		plan
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	made, err := s.service.Schedule(r.Context(), login.Actor(), c.ID, input.Key, input.At, input.content())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, apitypes.NewScheduledPost(c, made))
}

// seen is the version of a post that the page shows. Without it, somebody
// could decide on what they have not seen.
type seen struct {
	Version int64 `json:"version"`
}

func (s seen) check() error {
	if s.Version <= 0 {
		return &service.InputError{Field: "version", Problem: "is missing"}
	}
	return nil
}

func (s *scheduled) change(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	id, err := scheduledID(r)
	if err != nil {
		return err
	}
	var input struct {
		seen
		plan
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if err := input.check(); err != nil {
		return err
	}
	return answerScheduled(w, c)(s.service.EditScheduled(r.Context(), login.Actor(), c.ID, id, input.Version, input.At, input.content()))
}

// cancel takes the version in the URL, as a DELETE has no body.
func (s *scheduled) cancel(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	id, err := scheduledID(r)
	if err != nil {
		return err
	}
	version, _ := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err := (seen{version}).check(); err != nil {
		return err
	}
	return answerScheduled(w, c)(s.service.CancelScheduled(r.Context(), login.Actor(), c.ID, id, version))
}

func (s *scheduled) retry(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	id, err := scheduledID(r)
	if err != nil {
		return err
	}
	var input seen
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if err := input.check(); err != nil {
		return err
	}
	return answerScheduled(w, c)(s.service.RetryScheduled(r.Context(), login.Actor(), c.ID, id, input.Version))
}

func (s *scheduled) resolve(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	id, err := scheduledID(r)
	if err != nil {
		return err
	}
	var input struct {
		seen
		Posted *bool `json:"posted"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if err := input.check(); err != nil {
		return err
	}
	if input.Posted == nil {
		return &service.InputError{Field: "posted", Problem: "is missing"}
	}
	return answerScheduled(w, c)(s.service.ResolveScheduled(r.Context(), login.Actor(), c.ID, id, input.Version, *input.Posted))
}

func answerScheduled(w http.ResponseWriter, c service.Connection) func(service.ScheduledPost, error) error {
	return func(p service.ScheduledPost, err error) error {
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, apitypes.NewScheduledPost(c, p))
	}
}
