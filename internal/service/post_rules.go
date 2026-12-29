package service

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"
	"uuid"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
)

// Limits is what a note may have on a server, as far as that is known. What is
// not known is zero, and the server decides.
type Limits struct {
	// TextLimit is how many characters the text may have, CWLimit how many
	// the content warning, and FileLimit how many bytes a file.
	TextLimit int
	CWLimit   int
	FileLimit int64
	// ImageLimit is how many bytes a picture may have, if that is less.
	ImageLimit int64
	// URLLength is what an address counts, however long it is. If it is not 0,
	// the server counts as Mastodon does: what looks like one character is
	// one, the names of users count without their hosts, and the content
	// warning belongs to the text. The names that mikao writes in front count
	// too.
	URLLength int
	// MaxFiles is how many files a note may have, and DescriptionLimit how
	// many characters the description of each.
	MaxFiles         int
	DescriptionLimit int
	// MaxChoices is how many choices a poll may have, and ChoiceLimit how
	// many characters each.
	MaxChoices  int
	ChoiceLimit int
	// PollsEnd means that a poll must have an end. MinOpenFor and MaxOpenFor
	// are how many seconds it is open at least and at most.
	PollsEnd               bool
	MinOpenFor, MaxOpenFor int
}

// Length counts the characters of a text with its content warning as the
// server does.
func (l Limits) Length(text, cw string) int {
	if l.URLLength > 0 {
		return mastodon.Length(text, cw, l.URLLength)
	}
	return utf8.RuneCountInString(text)
}

// Check reports what a post has too much of. The error is an InputError. It
// does not know the names that Post.RecipientIDs stand for.
func (l Limits) Check(p Post) error {
	if l.CWLimit > 0 && utf8.RuneCountInString(p.CW) > l.CWLimit {
		return &InputError{"cw", fmt.Sprintf("is longer than %d characters", l.CWLimit)}
	}
	if l.MaxFiles > 0 && len(p.FileIDs) > l.MaxFiles {
		return &InputError{"files", fmt.Sprintf("are more than %d", l.MaxFiles)}
	}
	if p.Poll != nil {
		if err := l.checkPoll(*p.Poll); err != nil {
			return err
		}
	}
	return l.checkText(p.Text, p.CW)
}

func (l Limits) checkText(text, cw string) error {
	if n := l.Length(text, cw); l.TextLimit > 0 && n > l.TextLimit {
		return &InputError{"text", fmt.Sprintf("has %d characters, and the server allows %d", n, l.TextLimit)}
	}
	return nil
}

func (l Limits) checkPoll(p PostPoll) error {
	if l.MaxChoices > 0 && (len(p.Choices) < MinPollChoices || len(p.Choices) > l.MaxChoices) {
		return &InputError{"poll", fmt.Sprintf("must have %d to %d choices", MinPollChoices, l.MaxChoices)}
	}
	for _, choice := range p.Choices {
		if l.ChoiceLimit > 0 && l.Length(choice, "") > l.ChoiceLimit {
			return &InputError{"poll", fmt.Sprintf("has a choice longer than %d characters", l.ChoiceLimit)}
		}
	}
	switch {
	case l.PollsEnd && p.OpenFor == 0:
		return &InputError{"poll", "must have an end on this server"}
	case p.OpenFor == 0:
	case p.OpenFor < l.MinOpenFor:
		return &InputError{"poll", "must be open for at least " + duration(l.MinOpenFor)}
	case l.MaxOpenFor > 0 && p.OpenFor > l.MaxOpenFor:
		return &InputError{"poll", "cannot be open for longer than " + duration(l.MaxOpenFor)}
	}
	return nil
}

func duration(seconds int) string {
	const day = 24 * 60 * 60
	if seconds >= 2*day {
		return fmt.Sprintf("%d days", seconds/day)
	}
	return (time.Duration(seconds) * time.Second).String()
}

func (l Limits) checkDescription(text string) error {
	if !utf8.ValidString(text) || l.DescriptionLimit > 0 && utf8.RuneCountInString(text) > l.DescriptionLimit {
		return &InputError{"description", fmt.Sprintf("is longer than %d characters", l.DescriptionLimit)}
	}
	return nil
}

// limits are those that all servers of a kind have. mikao knows them without
// asking.
func (s Software) limits() Limits {
	if s == SoftwareMastodon {
		return Limits{PollsEnd: true}
	}
	return Limits{
		CWLimit: MaxCW, FileLimit: maxUpload, MaxFiles: MaxFiles, DescriptionLimit: MaxDescription,
		MaxChoices: MaxPollChoices, ChoiceLimit: MaxPollChoice,
	}
}

// PostDefaults are what the account has set on its server for new notes. mikao
// begins with them and shows them, and never leaves it to the server to use
// them unseen.
type PostDefaults struct {
	Visibility misskey.Visibility
	Sensitive  bool
	// Language is that of the texts, as a code. It is empty where notes have
	// none.
	Language string
}

// PostRules is what is to be known of an account and its server to write a
// note.
type PostRules struct {
	Limits
	LocalNotes LocalNotes
	Defaults   PostDefaults
}

// ReadPostRules returns those of an account. CheckPost looks at a certain post.
func (s *Service) ReadPostRules(ctx context.Context, actor Actor, id uuid.UUID) (PostRules, error) {
	var rules PostRules
	err := s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) (err error) {
		if err := a.mayWrite(); err != nil {
			return err
		}
		rules, err = a.rules(ctx)
		return err
	})
	return rules, err
}

// ReadPostDefaults returns only the settings of an account for new notes. For
// Misskey, it asks no server.
func (s *Service) ReadPostDefaults(ctx context.Context, actor Actor, id uuid.UUID) (PostDefaults, error) {
	var defaults PostDefaults
	err := s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) (err error) {
		if err := a.mayWrite(); err != nil {
			return err
		}
		defaults, err = a.PostDefaults(ctx)
		return err
	})
	return defaults, err
}

func (a *activeAccount) rules(ctx context.Context) (PostRules, error) {
	var rules PostRules
	limits, local := make(chan Limits, 1), make(chan LocalNotes, 1)
	go func() { limits <- a.Limits(ctx) }()
	go func() { local <- a.localNotes(ctx) }()
	defaults, err := a.PostDefaults(ctx)
	rules.Limits, rules.LocalNotes, rules.Defaults = <-limits, <-local, defaults
	return rules, err
}

// CheckPost reports why Post would refuse a post now, without posting it. It
// asks the server for all that Post asks for.
func (s *Service) CheckPost(ctx context.Context, actor Actor, id uuid.UUID, p Post) error {
	return explainRefusal(s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) error {
		if err := a.mayWrite(); err != nil {
			return err
		}
		_, err := a.newNote(ctx, p)
		return err
	}))
}

// CheckPost reports what is wrong with a post for the account as far as one can
// tell without asking the server. The error is an InputError.
func (c Connection) CheckPost(p Post) error {
	if err := c.Software.limits().Check(p); err != nil {
		return err
	}
	if err := p.Check(); err != nil {
		return err
	}
	can := c.Abilities()
	switch {
	case !can.NamesRecipients && len(p.RecipientIDs) > 0 && p.Visibility != misskey.VisibilitySpecified:
		return &InputError{"recipients", "can only be chosen for a direct note"}
	case p.Sensitive && !can.SensitiveNotes:
		return &InputError{"sensitive", "is said of each file on this server"}
	}
	return nil
}

// checkFileTimes returns a FilesExpireError if the server may have deleted a
// file by a time.
func (a *activeAccount) checkFileTimes(at time.Time, fileIDs []string) error {
	var first *time.Time
	for _, id := range fileIDs {
		if until := a.KeptUntil(id); until != nil && (first == nil || until.Before(*first)) {
			first = until
		}
	}
	// It can be sent so much later.
	if first != nil && at.Add(sentWithin).After(*first) {
		return &FilesExpireError{first.Add(-sentWithin)}
	}
	return nil
}
