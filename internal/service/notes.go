package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"mikao/internal/misskey"
)

// Notes leave this package as Misskey sent them, with what only the
// account's server knows filled in; see completion. The one conversion to
// what browsers and programs get is api.NewNote.

// How many notes a page has by default, and at most, which is Misskey's
// own limit.
const (
	DefaultNotes = 20
	MaxNotes     = 100
)

// NotesRequest asks for a part of a list of notes, the newest part by
// default.
type NotesRequest struct {
	// Until asks for the notes before the one with this id.
	Until string
	// Since asks for the notes that directly follow the one with this id,
	// so that asking repeatedly gets all.
	Since string
	// Limit is how many to return at most; 0 means DefaultNotes.
	Limit int
}

// paging checks a request.
func (r NotesRequest) paging() (misskey.Paging, error) {
	p := misskey.Paging{UntilID: r.Until, SinceID: r.Since, Limit: r.Limit}
	if r.Limit == 0 {
		p.Limit = DefaultNotes
	}
	switch {
	case p.Limit < 0 || p.Limit > MaxNotes:
		return p, &InputError{"limit", fmt.Sprintf("must be between 1 and %d", MaxNotes)}
	case r.Until != "" && r.Since != "":
		return p, &InputError{"since", "cannot be combined with older notes"}
	}
	for field, id := range map[string]string{"until": r.Until, "since": r.Since} {
		if id != "" {
			if err := checkNoteID(field, id); err != nil {
				return p, err
			}
		}
	}
	return p, nil
}

func checkNoteID(field, id string) error {
	if !remoteIDPattern.MatchString(id) {
		return &InputError{field, "is not the id of a note"}
	}
	return nil
}

// NotePage is a part of a list of notes.
type NotePage struct {
	// Notes has the newest first. There can be fewer than asked for, also
	// none, although there are more: Misskey leaves out some after it has
	// counted them.
	Notes []misskey.Note
	// Older is what Until must be for the notes before these, or empty if
	// there are none.
	Older string
	// Newer is what Since must be for those after these. It is empty if
	// no note is known that they could follow.
	Newer string
	// Preparing means that the server is still making the list, so that some
	// or all are missing.
	Preparing bool
}

// noteList asks a server for a part of a list of notes.
type noteList func(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)

// notes reads a part of any list of notes that Misskey pages by the ids
// of the notes.
func (a *activeAccount) notes(ctx context.Context, r NotesRequest, ask noteList) (NotePage, error) {
	paging, err := r.paging()
	if err != nil {
		return NotePage{}, err
	}
	answer, err := ask(ctx, paging)
	if err != nil {
		return NotePage{}, err
	}
	page := NotePage{Notes: distinct(answer.Items), Preparing: answer.Preparing}
	if r.Since != "" {
		// Misskey begins with the oldest here.
		slices.Reverse(page.Notes)
		page.Newer = r.Since
		if answer.Last != "" {
			page.Newer = answer.Last
		}
		if n := len(page.Notes); n > 0 {
			page.Older = page.Notes[n-1].ID
		}
	} else {
		page.Older = answer.Last
		if len(page.Notes) > 0 {
			page.Newer = page.Notes[0].ID
		}
	}
	return page, a.complete(ctx, page.Notes)
}

// distinct leaves out notes that a server sent twice.
func distinct(notes []misskey.Note) []misskey.Note {
	seen := map[string]bool{}
	return slices.DeleteFunc(notes, func(n misskey.Note) bool {
		again := seen[n.ID]
		seen[n.ID] = true
		return again
	})
}

// complete fills in what Misskey leaves out of notes because its own
// pages know it. Every note must go through it, or a completion, before
// it leaves this package.
func (a *activeAccount) complete(ctx context.Context, notes []misskey.Note) error {
	if err := a.checkAnswer(notes); err != nil {
		return err
	}
	var c completion
	for i := range notes {
		c.note(a, &notes[i])
	}
	c.finish(ctx, a)
	return nil
}

// checkAnswer refuses an answer that contains the key. The server knows
// the key and could write it anywhere.
func (a *activeAccount) checkAnswer(answer any) error {
	text, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	if a.Quotes(string(text)) {
		return fmt.Errorf("the server repeats the key in an answer: %w", misskey.ErrNotMisskey)
	}
	return nil
}

// completion adds the URLs of the emoji of the account's server, which
// Misskey sends only for remote notes and users. It looks all of them up
// at once, as that may have to wait for the server.
type completion struct {
	names []string
	fill  []func(known map[string]Emoji)
}

func (c *completion) finish(ctx context.Context, a *activeAccount) {
	if len(c.names) == 0 || a.SendsEmojis() {
		return
	}
	known := a.emojisNamed(ctx, c.names)
	for _, fill := range c.fill {
		fill(known)
	}
}

// user completes a user, whom the caller must not copy before finish.
func (c *completion) user(u *misskey.User) {
	if u.Host == "" {
		c.emojis(&u.Emojis, u.Name)
	}
}

// note completes a note and those inside it.
func (c *completion) note(a *activeAccount, n *misskey.Note) {
	c.user(&n.User)
	if n.User.Host == "" {
		if n.URL == "" && n.URI == "" && !a.SendsEmojis() {
			n.URL = a.origin.String() + "/notes/" + url.PathEscape(n.ID)
		}
		texts := []string{}
		for _, text := range []*string{n.Warning(), n.Text} {
			if text != nil {
				texts = append(texts, *text)
			}
		}
		if n.Poll != nil {
			for _, choice := range n.Poll.Choices {
				texts = append(texts, choice.Text)
			}
		}
		c.emojis(&n.Emojis, texts...)
	}
	c.reactions(n)
	for _, inside := range []*misskey.Note{n.Reply, n.Renote} {
		if inside != nil {
			c.note(a, inside)
		}
	}
}

func (c *completion) emojis(into *map[string]string, texts ...string) {
	var names []string
	for _, text := range texts {
		names = append(names, emojiNames(text)...)
	}
	if len(names) == 0 {
		return
	}
	c.names = append(c.names, names...)
	c.fill = append(c.fill, func(known map[string]Emoji) {
		found := map[string]string{}
		for _, name := range names {
			if emoji, ok := known[name]; ok {
				found[name] = emoji.URL
			}
		}
		*into = found
	})
}

// reactions adds the emoji of this server, whose host is ".", to those of
// others, and finds out which of all the account can react with: also in place
// of one of another server that has the same name.
func (c *completion) reactions(n *misskey.Note) {
	const own = "@."
	var names, ownNames []string
	for reaction := range n.Reactions {
		name, host, ok := strings.Cut(strings.Trim(reaction, ":"), "@")
		if !ok {
			continue
		}
		names = append(names, name)
		if host == "." {
			ownNames = append(ownNames, name)
		}
	}
	if len(names) == 0 {
		return
	}
	c.names = append(c.names, names...)
	c.fill = append(c.fill, func(known map[string]Emoji) {
		if n.ReactionEmojis == nil {
			n.ReactionEmojis = map[string]string{}
		}
		for _, name := range ownNames {
			if emoji, ok := known[name]; ok {
				n.ReactionEmojis[name+own] = emoji.URL
			}
		}
		n.UsableEmojis = map[string]string{}
		for _, name := range names {
			if emoji, ok := known[name]; ok && emoji.usableFor(n) {
				n.UsableEmojis[name] = emoji.URL
			}
		}
	})
}

// emojiNames returns whatever could be the name of a custom emoji in a
// text, where it stands between colons. Whether the markup really has an
// emoji there is for the browser to decide.
func emojiNames(text string) []string {
	parts := strings.Split(text, ":")
	if len(parts) < 3 {
		return nil
	}
	return slices.DeleteFunc(parts[1:len(parts)-1], func(name string) bool {
		return name == "" || len(name) > maxEmojiName || strings.Trim(name, emojiNameCharacters) != ""
	})
}

const emojiNameCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_+-"
