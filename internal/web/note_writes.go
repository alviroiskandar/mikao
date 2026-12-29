package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// noteWrites has the composer, and the operations that write notes, react
// and vote with an account.
type noteWrites struct {
	service *service.Service
}

func (n *noteWrites) register(r chi.Router, accounts *accounts) {
	accounts.page(r, "/compose", func(r *http.Request, login service.Login, c service.Connection) (page, error) {
		found, err := n.composer(r, login, c)
		return page{data: pagedata.Compose{Composer: found}}, err
	})
	accounts.operation(r, http.MethodGet, "/composer", func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		found, err := n.composer(r, login, c)
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, found)
	})
	accounts.operation(r, http.MethodGet, "/recipients", n.recipient)
	accounts.operation(r, http.MethodGet, "/suggestions", n.suggestions)
	accounts.operation(r, http.MethodGet, "/emojis", n.emojis)
	accounts.operation(r, http.MethodGet, "/recent-emojis", n.recentEmojis)
	accounts.operation(r, http.MethodPost, "/recent-emojis", n.useEmoji)

	accounts.operation(r, http.MethodPost, "/notes", n.post)
	accounts.operation(r, http.MethodPost, "/notes/{id}/renotes", n.renote)
	accounts.operation(r, http.MethodDelete, "/notes/{id}/renotes", n.unrenote)
	accounts.operation(r, http.MethodDelete, "/notes/{id}", remove(n.service.DeleteNote))
	accounts.operation(r, http.MethodDelete, "/renotes/{id}", remove(n.service.TakeBackRenote))
	accounts.operation(r, http.MethodPut, "/notes/{id}/reaction", n.react)
	accounts.operation(r, http.MethodDelete, "/notes/{id}/reaction", n.unreact)
	accounts.operation(r, http.MethodPost, "/notes/{id}/votes", n.vote)

	accounts.upload(r, "/files", n.upload)
	accounts.operation(r, http.MethodPut, "/files/{id}", n.describeFile)
}

func (n *noteWrites) composer(r *http.Request, login service.Login, c service.Connection) (apitypes.Composer, error) {
	query := r.URL.Query()
	found, err := n.service.ReadComposer(r.Context(), login.Actor(), c.ID, query.Get("reply"), query.Get("quote"))
	if err != nil {
		return apitypes.Composer{}, err
	}
	return apitypes.NewComposer(found), nil
}

func (n *noteWrites) recipient(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := n.service.FindRecipient(r.Context(), login.Actor(), c.ID, r.URL.Query().Get("name"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewMisskeyUser(found))
}

func (n *noteWrites) suggestions(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := n.service.SuggestUsers(r.Context(), login.Actor(), c.ID, r.URL.Query().Get("name"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewSuggestions(found))
}

func (n *noteWrites) emojis(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := n.service.ListEmojis(r.Context(), login.Actor(), c.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewEmojiList(found))
}

func (n *noteWrites) recentEmojis(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	found, err := n.service.RecentEmojis(r.Context(), login.Actor(), c.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.RecentEmojis{Items: found})
}

func (n *noteWrites) useEmoji(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	var input struct {
		Emoji string `json:"emoji"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if err := n.service.UseEmoji(r.Context(), login.Actor(), c.ID, input.Emoji); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// submission is what comes with everything that makes a note.
type submission struct {
	// Key is made up by the page for this one note; see service.Post.
	Key string `json:"key"`
}

func (n *noteWrites) post(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	var input struct {
		submission
		Post service.Post `json:"post"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	posted, err := n.service.Post(r.Context(), login.Actor(), c.ID, input.Key, input.Post)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, apitypes.NewPosted(c, posted))
}

func (n *noteWrites) renote(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	var input struct {
		submission
		Visibility misskey.Visibility `json:"visibility"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	posted, err := n.service.Renote(r.Context(), login.Actor(), c.ID, input.Key, chi.URLParam(r, "id"), input.Visibility)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, apitypes.NewPosted(c, posted))
}

func remove(operation func(context.Context, service.Actor, uuid.UUID, string) error) connectionHandler {
	return func(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
		if err := operation(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (n *noteWrites) react(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	var input struct {
		Reaction string `json:"reaction"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	now, err := n.service.React(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"), input.Reaction)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewChangedNote(c, now))
}

func (n *noteWrites) unreact(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	now, err := n.service.Unreact(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewChangedNote(c, now))
}

func (n *noteWrites) unrenote(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	now, err := n.service.Unrenote(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewChangedNote(c, now))
}

func (n *noteWrites) vote(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	var input struct {
		Choice *int `json:"choice"`
		// Choices are several, where one votes for all at once.
		Choices []int `json:"choices"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	choices := input.Choices
	switch {
	case input.Choice != nil && choices != nil:
		return &service.InputError{Field: "choice", Problem: "cannot be combined with choices"}
	case input.Choice != nil:
		choices = []int{*input.Choice}
	}
	now, err := n.service.Vote(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"), choices...)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewChangedNote(c, now))
}

func (n *noteWrites) describeFile(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	var input struct {
		Description string `json:"description"`
		Sensitive   bool   `json:"sensitive"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	file, err := n.service.DescribeFile(r.Context(), login.Actor(), c.ID, chi.URLParam(r, "id"), input.Description, input.Sensitive)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, apitypes.NewNoteFile(file))
}

const (
	// uploadTimeout limits an upload, and uploadPause how long the browser
	// may send nothing meanwhile.
	uploadTimeout = 30 * time.Minute
	uploadPause   = 30 * time.Second
	// uploadRest and uploadRestTimeout are how much of a refused file is
	// read all the same, and for how long. Many browsers look at the answer
	// only after they have sent everything.
	uploadRest        = 16 << 20
	uploadRestTimeout = 10 * time.Second
	uploadType        = "application/octet-stream"
)

// upload passes the body on as a file. It is the file and nothing else, so
// that its size is known in advance and nothing has to be kept while it is
// read. Its name is in the header and not in the URL, which proxies log.
func (n *noteWrites) upload(w http.ResponseWriter, r *http.Request, login service.Login, c service.Connection) error {
	body := &uploadBody{body: r.Body, control: http.NewResponseController(w), pause: uploadPause}
	file, err := n.passOn(r, login, c, body)
	if err != nil {
		body.discard()
		return err
	}
	return writeJSON(w, http.StatusCreated, apitypes.NewNoteFile(file))
}

func (n *noteWrites) passOn(r *http.Request, login service.Login, c service.Connection, body io.Reader) (misskey.DriveFile, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != uploadType {
		return misskey.DriveFile{}, errUploadType
	}
	if r.ContentLength < 0 {
		return misskey.DriveFile{}, errNoLength
	}
	var parameters map[string]string
	if disposition := r.Header.Get("Content-Disposition"); disposition != "" {
		if _, parameters, err = mime.ParseMediaType(disposition); err != nil {
			return misskey.DriveFile{}, &service.InputError{Field: "name", Problem: "is not written as in RFC 6266"}
		}
	}
	return n.service.UploadFile(r.Context(), login.Actor(), c.ID, service.NewFile{
		Name: parameters["filename"], Size: r.ContentLength, Content: body,
	})
}

// uploadBody reads a body as long as the browser goes on sending it.
type uploadBody struct {
	body    io.Reader
	control *http.ResponseController
	pause   time.Duration
	broken  bool
}

func (b *uploadBody) Read(p []byte) (int, error) {
	// Only tests have a connection without deadlines.
	_ = b.control.SetReadDeadline(time.Now().Add(b.pause))
	n, err := b.body.Read(p)
	if err != nil {
		// Misskey may need longer to answer. The server watches the
		// connection meanwhile, and would take a deadline for its end.
		_ = b.control.SetReadDeadline(time.Time{})
	}
	if err != nil && !errors.Is(err, io.EOF) {
		b.broken = true
		err = fmt.Errorf("%w: %s", errUploadBroken, err.Error())
	}
	return n, err
}

// discard reads some more of what nobody wants. The deadline stays, for
// the server reads on before it sends the answer.
func (b *uploadBody) discard() {
	_ = b.control.SetReadDeadline(time.Now().Add(uploadRestTimeout))
	if !b.broken {
		_, _ = io.CopyN(io.Discard, b.body, uploadRest)
	}
}
