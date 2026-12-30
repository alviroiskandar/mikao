package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// What the text of a note means depends on the server.

var (
	// textURL is roughly what servers take for an address. What looks like a
	// name or an emoji inside of one is none.
	textURL = regexp.MustCompile(`(?i)https?://[a-z0-9.,_/:%#@$&?!~=+\-]+`)
	// textName finds names of users. A server is missing if the third part is
	// empty. Before it, there is no letter or digit, or it is an address of mail.
	textName = regexp.MustCompile(`(^|[^A-Za-z0-9])@([A-Za-z0-9_](?:[A-Za-z0-9_.\-]*[A-Za-z0-9_])?)(@[\pL\pN])?`)
	// textEmoji finds names of custom emoji; what is around them decides.
	textEmoji = regexp.MustCompile(`(?i):[a-z0-9_+\-]+:`)
	// textMarkup finds what is most likely meant as Misskey's markup: effects,
	// bold text, code, links with a label, and its tags.
	textMarkup = regexp.MustCompile("(?s)\\$\\[[a-z0-9]|\\*\\*[^*\\s]|```|\\]\\(https?://|</?(?:center|small|plain|i|b|s)>")
)

// parts returns all of a note in which servers look for names and emoji.
func (p Post) parts() string {
	all := []string{p.CW, p.Text}
	if p.Poll != nil {
		all = append(all, p.Poll.Choices...)
	}
	return textURL.ReplaceAllString(strings.Join(all, "\n"), " ")
}

// bareName returns the first name of a user in a text that has no server, or
// nothing.
func bareName(text string) string {
	for _, match := range textName.FindAllStringSubmatch(text, -1) {
		if match[3] == "" {
			return "@" + match[2]
		}
	}
	return ""
}

// bareNames returns an error for each account whose text names somebody
// without a server, although accounts of several servers have it: that is
// another person on each, who would even be shown a note for followers.
//
// A text that was written for one account means the users of its server. The
// content warning and the poll belong to all accounts.
func bareNames(connections []ownedConnection, p CrossPost) []error {
	errs := make([]error, len(connections))
	all, sharing := map[string]bool{}, map[string]bool{} // servers
	for i, c := range connections {
		all[c.Host] = true
		if p.Targets[i].Text == nil {
			sharing[c.Host] = true
		}
	}
	if len(all) < 2 {
		return errs
	}
	common := p.Post
	common.Text = ""
	for i, c := range connections {
		if name := bareName(common.parts()); name != "" {
			errs[i] = &InputError{"note", fmt.Sprintf("names %s in its content warning or poll, who is somebody else on each server; write %s@%s, for example", name, name, c.Host)}
		} else if name := bareName(p.Post.parts()); name != "" && p.Targets[i].Text == nil && len(sharing) > 1 {
			errs[i] = &InputError{"text", fmt.Sprintf("names %s, who is somebody else on each server; write %s@%s, for example, or give the accounts on other servers another text", name, name, c.Host)}
		}
	}
	return errs
}

// customEmojis returns the names of the custom emoji in a text.
func customEmojis(text string) []string {
	var names []string
	letter := func(i int) bool {
		return i >= 0 && i < len(text) && (text[i] >= '0' && text[i] <= '9' || text[i]|0x20 >= 'a' && text[i]|0x20 <= 'z')
	}
	for start := 0; ; {
		found := textEmoji.FindStringIndex(text[start:])
		if found == nil {
			return names
		}
		from, to := start+found[0], start+found[1]
		if letter(from-1) || letter(to) {
			start = to - 1 // The second colon can begin another one.
			continue
		}
		if name := text[from+1 : to-1]; !slices.Contains(names, name) {
			names = append(names, name)
		}
		start = to
	}
}

// warnings says what the account's server will not show as its author may
// think. It waits a little for the server at most.
func (a *activeAccount) warnings(ctx context.Context, p Post) []CrossWarning {
	var said []CrossWarning
	if !a.can().Markup && textMarkup.MatchString(p.CW+"\n"+p.Text) {
		said = append(said, CrossWarning{"markup shows", "The server shows Misskey's markup as it is written."})
	}
	if names := a.missingEmojis(ctx, customEmojis(p.parts())); len(names) > 0 {
		said = append(said, CrossWarning{
			Sign: fmt.Sprintf("%d emoji missing", len(names)),
			Text: fmt.Sprintf("The server has no emoji :%s:, so the name shows as text.", strings.Join(names, ":, :")),
		})
	}
	return said
}

// missingEmojis returns which of the names the server has no emoji for, as far as
// one knows.
func (a *activeAccount) missingEmojis(ctx context.Context, names []string) []string {
	if len(names) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, emojiWait)
	defer cancel()
	list, err := a.service.emojisFor(Software(a.connection.Software)).Get(ctx, a.connection.OwnerID, a.origin)
	// Some servers tell strangers nothing, which looks as if they had none.
	if err != nil || list.cut || len(list.list) == 0 && a.SendsEmojis() {
		return nil // Nobody knows.
	}
	return slices.DeleteFunc(names, func(name string) bool {
		_, exists := list.byName[name]
		return exists
	})
}
