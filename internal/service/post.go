package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"
	"uuid"

	"mikao/internal/misskey"
)

// What Misskey allows in a note, besides the length of its text, which the
// server tells.
const (
	MaxCW          = 100
	MaxFiles       = 16
	MinPollChoices = 2
	MaxPollChoices = 10
	MaxPollChoice  = 50
	// MaxRecipients and maxPollDays are mikao's own limits.
	MaxRecipients = 50
	maxPollDays   = 5 * 365
)

// Post is what somebody wants to post: a note, a reply or a quote. It can
// be stored as JSON and posted later.
type Post struct {
	Text string `json:"text"`
	// CW is the content warning, or empty for none.
	CW         string             `json:"cw"`
	Visibility misskey.Visibility `json:"visibility"`
	// RecipientIDs are the users who get a direct note, apart from those
	// it mentions and from whom it replies to. With Abilities.NamesRecipients,
	// they are named in front of the text of any note, and a direct one goes
	// to nobody else.
	RecipientIDs []string `json:"recipientIds"`
	LocalOnly    bool     `json:"localOnly"`
	ReplyID      string   `json:"replyId"` // the note it replies to, or empty
	QuoteID      string   `json:"quoteId"` // the note it quotes, or empty
	// FileIDs are files of the account on its server; see UploadFile.
	FileIDs []string  `json:"fileIds"`
	Poll    *PostPoll `json:"poll"`

	// Requests are recognized by all that is in them, also after an upgrade.
	// So what is added must be left out if it is empty.

	// Sensitive is about all files, with Abilities.SensitiveNotes only.
	Sensitive bool `json:"sensitive,omitzero"`
	// Language is that of the text, for servers whose notes have one. If it is
	// empty, it is what the account has set there when the note is posted or
	// scheduled.
	Language string `json:"language,omitzero"`
}

// PostPoll is a poll to post.
type PostPoll struct {
	Choices  []string `json:"choices"`
	Multiple bool     `json:"multiple"`
	// OpenFor is how many seconds it is open once it was posted, or 0 for
	// a poll without an end.
	OpenFor int `json:"openFor"`
}

var languagePattern = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z]{2,8})*$`)

// Check reports what is wrong with a post on every server. The error is an
// InputError. Connection.CheckPost knows more, and Service.CheckPost all.
func (p Post) Check() error {
	switch {
	case !slices.Contains(p.Visibility.Values(), string(p.Visibility)):
		return &InputError{"visibility", "must be public, home, followers or specified"}
	case isBlank(p.Text) && len(p.FileIDs) == 0 && p.Poll == nil:
		return &InputError{"text", "is missing"}
	case !utf8.ValidString(p.Text):
		return &InputError{"text", "is not UTF-8"}
	case p.CW != "" && isBlank(p.CW):
		return &InputError{"cw", "is blank"}
	case len(p.RecipientIDs) > MaxRecipients:
		return &InputError{"recipients", fmt.Sprintf("are more than %d", MaxRecipients)}
	case !areIDs(p.RecipientIDs):
		return &InputError{"recipients", "are not ids of different users"}
	case !areIDs(p.FileIDs):
		return &InputError{"files", "are not ids of different files"}
	case p.Language != "" && !languagePattern.MatchString(p.Language):
		return &InputError{"language", "must be a code such as en"}
	}
	for field, id := range map[string]string{"reply": p.ReplyID, "quote": p.QuoteID} {
		if id != "" {
			if err := checkNoteID(field, id); err != nil {
				return err
			}
		}
	}
	if p.Poll != nil {
		return p.Poll.check()
	}
	return nil
}

func (p PostPoll) check() error {
	if len(p.Choices) < MinPollChoices {
		return &InputError{"poll", fmt.Sprintf("must have at least %d choices", MinPollChoices)}
	}
	for i, choice := range p.Choices {
		switch {
		case isBlank(choice):
			return &InputError{"poll", "has an empty choice"}
		case slices.Contains(p.Choices[:i], choice):
			return &InputError{"poll", "has the same choice twice"}
		}
	}
	if p.OpenFor < 0 || p.OpenFor > maxPollDays*24*60*60 {
		return &InputError{"poll", fmt.Sprintf("cannot be open for longer than %d days", maxPollDays)}
	}
	return nil
}

func areIDs(ids []string) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if !remoteIDPattern.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Post posts a note with an account. It never does so twice for one key,
// which the caller makes up for each note; see submit for the errors this
// has.
//
// It asks the server for the note that is replied to or quoted, and
// refuses to show it to more people than its author did.
func (s *Service) Post(ctx context.Context, actor Actor, id uuid.UUID, key string, p Post) (Posted, error) {
	if err := checkSubmissionKey(key); err != nil {
		return Posted{}, err
	}
	wish := misskey.NewNote{Visibility: p.Visibility, LocalOnly: p.LocalOnly, VisibleUserIDs: p.RecipientIDs}
	var posted Posted
	err := s.useConnection(ctx, actor, id, ActionConnectionPost, func(ctx context.Context, a *activeAccount) (err error) {
		if err := newConnection(a.connection, "").CheckPost(p); err != nil {
			return err
		}
		posted, err = a.submit(ctx, key, p, wish, func(ctx context.Context) (misskey.NewNote, error) { return a.newNote(ctx, p) })
		return err
	})
	return posted, explainRefusal(err)
}

// newNote says what to send for a post, or why it cannot be posted.
func (a *activeAccount) newNote(ctx context.Context, p Post) (misskey.NewNote, error) {
	if err := newConnection(a.connection, "").CheckPost(p); err != nil {
		return misskey.NewNote{}, err
	}
	if err := a.Limits(ctx).Check(p); err != nil {
		return misskey.NewNote{}, err
	}
	note := misskey.NewNote{
		Text: p.Text, CW: p.CW, Visibility: p.Visibility, VisibleUserIDs: p.RecipientIDs, LocalOnly: p.LocalOnly,
		ReplyID: p.ReplyID, RenoteID: p.QuoteID, FileIDs: p.FileIDs,
		Sensitive: p.Sensitive, Language: p.Language,
	}
	if isBlank(p.Text) {
		note.Text = ""
	}
	for _, target := range []struct {
		id    string
		quote bool
	}{{p.ReplyID, false}, {p.QuoteID, true}} {
		if target.id == "" {
			continue
		}
		to, err := a.Note(ctx, target.id)
		if err != nil {
			return misskey.NewNote{}, err
		}
		allowed, err := a.audienceFor(ctx, to, target.quote)
		if err != nil {
			return misskey.NewNote{}, err
		}
		if !slices.Contains(allowed.visibilities, p.Visibility) {
			return misskey.NewNote{}, &InputError{"visibility", allowed.why}
		}
		note.LocalOnly = note.LocalOnly || allowed.localOnly
		if !target.quote {
			continue
		}
		if err := quotable(to); err != nil {
			return misskey.NewNote{}, err
		}
		if a.can().NamesRecipients && p.Visibility == misskey.VisibilitySpecified && !a.isOwn(to) && !slices.Contains(p.RecipientIDs, to.User.ID) {
			return misskey.NewNote{}, &InputError{"recipients", "must include @" + acct(to.User) + ", who has written what the note quotes"}
		}
	}
	if p.Poll != nil {
		note.Poll = &misskey.NewPoll{Choices: p.Poll.Choices, Multiple: p.Poll.Multiple}
		if p.Poll.OpenFor > 0 {
			note.Poll.OpenFor = time.Duration(p.Poll.OpenFor) * time.Second
			note.Poll.ExpiresAt = time.Now().Add(note.Poll.OpenFor)
		}
	}
	return a.ready(ctx, note)
}

// ready checks and completes a note that is sent next.
func (a *activeAccount) ready(ctx context.Context, note misskey.NewNote) (misskey.NewNote, error) {
	if err := a.checkLocal(ctx, note); err != nil {
		return misskey.NewNote{}, err
	}
	note.SearchableBy = a.Searchability(ctx)
	return a.Prepare(ctx, note)
}

// Renote passes on a note, to those who may see the original if no
// visibility is given. Like Post, it never does so twice for one key.
func (s *Service) Renote(ctx context.Context, actor Actor, id uuid.UUID, key, noteID string, visibility misskey.Visibility) (Posted, error) {
	if err := checkSubmissionKey(key); err != nil {
		return Posted{}, err
	}
	if err := checkNoteID("note", noteID); err != nil {
		return Posted{}, err
	}
	if visibility != "" && (visibility == misskey.VisibilitySpecified || !slices.Contains(visibility.Values(), string(visibility))) {
		return Posted{}, &InputError{"visibility", "must be public, home or followers"}
	}
	content := map[string]string{"renote": noteID, "visibility": string(visibility)}
	var posted Posted
	err := s.useConnection(ctx, actor, id, ActionConnectionRenote, func(ctx context.Context, a *activeAccount) (err error) {
		posted, err = a.submit(ctx, key, content, misskey.NewNote{Visibility: visibility}, func(ctx context.Context) (misskey.NewNote, error) {
			original, err := a.Note(ctx, noteID)
			if err != nil {
				return misskey.NewNote{}, err
			}
			allowed, err := a.audienceFor(ctx, original, true)
			if err != nil {
				return misskey.NewNote{}, err
			}
			if visibility == "" {
				visibility = allowed.visibilities[0]
			}
			if !slices.Contains(allowed.visibilities, visibility) {
				return misskey.NewNote{}, &InputError{"visibility", allowed.why}
			}
			return a.ready(ctx, misskey.NewNote{RenoteID: noteID, Visibility: visibility, LocalOnly: allowed.localOnly})
		})
		return err
	})
	return posted, explainRefusal(err)
}

// acct returns the name of a user, with the host for one of another server.
func acct(u misskey.User) string { return UserName{u.Username, u.Host}.String() }
