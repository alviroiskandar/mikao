package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
)

const (
	// mastodonFileLife is how long a server keeps a file that no post has.
	mastodonFileLife = 24 * time.Hour
	// processedAfterUpload is how long an upload waits until the server has
	// processed the file, and processedBeforePost how long a post does.
	processedAfterUpload = time.Minute
	processedBeforePost  = 10 * time.Second
	processedPause       = time.Second
	// maxNamesAsked is how many names in a direct post are looked up. One with
	// more is refused.
	maxNamesAsked = 20
)

// Limits returns those that the server tells.
func (m mastodonServer) Limits(ctx context.Context) Limits {
	limits := SoftwareMastodon.limits()
	limits.FileLimit = maxUpload
	ctx, cancel := context.WithTimeout(ctx, detailsWait)
	defer cancel()
	about, err := m.instance(ctx)
	if err != nil {
		return limits // The cache has logged it.
	}
	c := about.Configuration
	limits.TextLimit, limits.URLLength = max(c.Statuses.MaxCharacters, 0), max(c.Statuses.CharactersPerURL, 0)
	limits.MaxFiles, limits.DescriptionLimit = max(c.Statuses.MaxMediaAttachments, 0), max(c.MediaAttachments.DescriptionLimit, 0)
	limits.MaxChoices, limits.ChoiceLimit = max(c.Polls.MaxOptions, 0), max(c.Polls.MaxCharactersPerOption, 0)
	limits.MinOpenFor, limits.MaxOpenFor = max(c.Polls.MinExpiration, 0), max(c.Polls.MaxExpiration, 0)
	images, others := max(c.MediaAttachments.ImageSizeLimit, 0), max(c.MediaAttachments.VideoSizeLimit, 0)
	if most := max(images, others); most > 0 {
		limits.FileLimit = min(most, maxUpload)
	}
	if images > 0 && images < limits.FileLimit {
		limits.ImageLimit = images
	}
	return limits
}

// LocalNotes: Mastodon has no posts that stay on their server.
func (mastodonServer) LocalNotes(context.Context, bool) (LocalNotes, error) {
	return LocalNotesLeave, nil
}

// Searchability is empty: Mastodon does not ask for it with a post.
func (mastodonServer) Searchability(context.Context) misskey.Searchability { return "" }

// PostDefaults makes one call to the server.
func (m mastodonServer) PostDefaults(ctx context.Context) (PostDefaults, error) {
	found, err := m.client.Preferences(ctx)
	if err != nil {
		return PostDefaults{}, fromMastodon(err)
	}
	visibility, known := mastodonVisibilities[found.Visibility]
	if !known {
		visibility = misskey.VisibilitySpecified // It may not be for everybody.
	}
	defaults := PostDefaults{Visibility: visibility, Sensitive: found.Sensitive}
	if languagePattern.MatchString(found.Language) {
		defaults.Language = found.Language
	}
	return defaults, nil
}

// KeptUntil goes by the time that the id has in it.
func (mastodonServer) KeptUntil(fileID string) *time.Time {
	at, ok := mastodon.MediaTime(fileID)
	if !ok {
		return nil
	}
	until := at.Add(mastodonFileLife)
	return &until
}

// Prepare writes the names of the recipients in front of the text, as nobody
// else gets to know of a post, and looks for what the server would refuse or
// change without a word. It takes one call for the recipients, one for each
// file, one for each other name in a direct post, and one if the language is
// not given.
func (m mastodonServer) Prepare(ctx context.Context, n misskey.NewNote) (misskey.NewNote, error) {
	if isBoost(n) {
		return n, nil
	}
	if err := m.addNames(ctx, &n); err != nil {
		return misskey.NewNote{}, err
	}
	switch {
	case !isBlank(n.Text):
	case n.CW != "" && n.RenoteID == "":
		return misskey.NewNote{}, &InputError{"cw", "needs a text: this server would show the warning in place of it"}
	case n.Poll != nil && len(n.FileIDs) == 0 && n.RenoteID == "":
		return misskey.NewNote{}, &InputError{"text", "is missing, and this server wants one with a poll"}
	}
	if err := m.Limits(ctx).checkText(n.Text, n.CW); err != nil {
		return misskey.NewNote{}, err
	}
	if err := m.checkFiles(ctx, n.FileIDs, processedBeforePost); err != nil {
		return misskey.NewNote{}, err
	}
	if n.Language == "" {
		// Not left to the server: a scheduled post keeps what its author has
		// seen.
		defaults, err := m.PostDefaults(ctx)
		if err != nil {
			return misskey.NewNote{}, err
		}
		n.Language = defaults.Language
	}
	return n, nil
}

func isBoost(n misskey.NewNote) bool {
	return n.RenoteID != "" && n.Text == "" && n.CW == "" && len(n.FileIDs) == 0 && n.Poll == nil
}

// addNames puts the names of the recipients in front of the text, but for those
// that it has already.
func (m mastodonServer) addNames(ctx context.Context, n *misskey.NewNote) error {
	users, err := m.client.Accounts(ctx, n.VisibleUserIDs)
	if err != nil {
		return fromMastodon(err)
	}
	inText := m.namesIn(n.Text)
	var missing []string
	chosen := map[UserName]bool{}
	for _, id := range n.VisibleUserIDs {
		i := slices.IndexFunc(users, func(a mastodon.Account) bool { return a.ID == id })
		if i < 0 {
			return &InputError{"recipients", "include a user who does not exist any more"}
		}
		name, err := ParseUserName(users[i].Acct, m.origin.Host())
		if err != nil {
			return errStrangeUser
		}
		key := lowerName(name)
		if !slices.Contains(inText, key) && !chosen[key] {
			missing = append(missing, "@"+users[i].Acct)
		}
		chosen[key] = true
	}
	if n.Visibility == misskey.VisibilitySpecified {
		if err := m.checkOtherNames(ctx, inText, chosen, n.VisibleUserIDs); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		n.Text = strings.TrimRight(strings.Join(missing, " ")+" "+n.Text, " ")
	}
	return nil
}

// checkOtherNames refuses a direct post whose text names somebody who was not
// chosen: the post would go to them. The server refuses it as well, but mikao
// does not want to depend on that alone, and a scheduled post should be refused
// at once.
func (m mastodonServer) checkOtherNames(ctx context.Context, inText []UserName, chosen map[UserName]bool, ids []string) error {
	var others []string
	asked := 0
	for _, name := range inText {
		if chosen[name] {
			continue
		}
		if asked == maxNamesAsked {
			return &InputError{"text", fmt.Sprintf("names more than %d users who were not chosen; choose them too, or change the text", maxNamesAsked)}
		}
		asked++
		user, err := m.client.LookupAccount(ctx, name.String())
		if errors.Is(err, mastodon.ErrNotFound) {
			continue // No user, as far as the server knows.
		}
		if err != nil {
			return fromMastodon(err)
		}
		if user.ID != m.self && !slices.Contains(ids, user.ID) {
			others = append(others, "@"+name.String())
		}
	}
	return namesOthers(others)
}

// namesOthers says that a direct post would go to users who were not chosen.
func namesOthers(names []string) error {
	if len(names) == 0 {
		return nil
	}
	return &InputError{"text", "names " + strings.Join(names, ", ") + ", who would get it but was not chosen; choose them too, or change the text"}
}

var mastodonMention = regexp.MustCompile(`@([A-Za-z0-9_]+(?:[.-]+[A-Za-z0-9_]+)*)(?:@([\p{L}\p{M}\p{N}_]+(?:[.-]+[\p{L}\p{M}\p{N}_]+)*))?`)

// namesIn returns whom a text names, in lower case, as the server finds them.
func (m mastodonServer) namesIn(text string) (names []UserName) {
	for from := 0; ; {
		found := mastodonMention.FindStringSubmatchIndex(text[from:])
		if found == nil {
			return names
		}
		start := from + found[0]
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		if start > 0 && (strings.ContainsRune("=/_", before) || unicode.In(before, unicode.L, unicode.M, unicode.N)) {
			from = start + 1
			continue
		}
		if name, err := ParseUserName(text[start:from+found[1]], m.origin.Host()); err == nil {
			if name = lowerName(name); !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
		from += found[1]
	}
}

func lowerName(n UserName) UserName {
	return UserName{strings.ToLower(n.Username), strings.ToLower(n.Host)}
}

// checkFiles makes sure that a post can have the files: no post has them yet,
// the server has not deleted them, and it has processed them, for which it is
// asked again until the time is up.
func (m mastodonServer) checkFiles(ctx context.Context, ids []string, wait time.Duration) error {
	files, errs := make([]mastodon.Media, len(ids)), make([]error, len(ids))
	var asking sync.WaitGroup
	for i, id := range ids {
		asking.Go(func() { files[i], errs[i] = m.processed(ctx, id, wait) })
	}
	asking.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	alone := func(f mastodon.Media) bool { return f.Type == mastodon.MediaVideo || f.Type == mastodon.MediaAudio }
	if len(files) > 1 && slices.ContainsFunc(files, alone) {
		return &InputError{"files", "are too many: this server allows several pictures, but a video or a sound only alone"}
	}
	return nil
}

// processed waits until the server has processed a file.
func (m mastodonServer) processed(ctx context.Context, id string, wait time.Duration) (mastodon.Media, error) {
	for end := time.Now().Add(wait); ; {
		file, ready, err := m.client.Media(ctx, id)
		switch {
		case errors.Is(err, mastodon.ErrNotFound):
			return file, withCode(asMisskey(err, misskey.ErrRefused), "NO_SUCH_FILE")
		case errors.Is(err, mastodon.ErrRefused):
			return file, withCode(fromMastodon(err), "UNALLOWED_FILE_TYPE")
		case err != nil:
			return file, fromMastodon(err)
		case ready:
			return file, nil
		case time.Now().Add(processedPause).After(end):
			return file, ErrFileNotReady
		}
		select {
		case <-ctx.Done():
			return file, ErrFileNotReady
		case <-time.After(processedPause):
		}
	}
}

// CreateNote makes one call to the server that posts.
func (m mastodonServer) CreateNote(ctx context.Context, n misskey.NewNote) (misskey.Note, error) {
	visibility, known := mastodonVisibility(n.Visibility)
	if !known {
		return misskey.Note{}, &InputError{"visibility", "is not known"}
	}
	if n.LocalOnly {
		return misskey.Note{}, ErrLocalNotesLeave
	}
	if isBoost(n) {
		made, err := m.client.Reblog(ctx, n.RenoteID, visibility)
		return m.made(made), fromMastodon(err)
	}
	status := mastodon.NewStatus{
		Key: n.Key, Text: n.Text, SpoilerText: n.CW, Visibility: visibility, Sensitive: n.Sensitive, Language: n.Language,
		InReplyToID: n.ReplyID, QuotedStatusID: n.RenoteID, MediaIDs: n.FileIDs,
	}
	if n.Poll != nil {
		status.Poll = &mastodon.NewPoll{Options: n.Poll.Choices, Multiple: n.Poll.Multiple, ExpiresIn: int(n.Poll.OpenFor / time.Second)}
	}
	if visibility == mastodon.VisibilityDirect {
		// To name oneself does no harm.
		status.AllowedMentions = append([]string{m.self}, n.VisibleUserIDs...)
	}
	made, err := m.client.CreateStatus(ctx, status)
	var refused *mastodon.Error
	if errors.As(err, &refused) && errors.Is(err, mastodon.ErrRefused) {
		return misskey.Note{}, m.whyRefused(ctx, n, refused)
	}
	return m.made(made), fromMastodon(err)
}

func mastodonVisibility(v misskey.Visibility) (mastodon.Visibility, bool) {
	for theirs, ours := range mastodonVisibilities {
		if ours == v {
			return theirs, true
		}
	}
	return "", false
}

// whyRefused finds out more about a post that was not made. The server says it
// only in words.
func (m mastodonServer) whyRefused(ctx context.Context, n misskey.NewNote, refused *mastodon.Error) error {
	if len(refused.Unexpected) > 0 {
		var names []string
		for _, unexpected := range refused.Unexpected {
			if name, err := ParseUserName(unexpected, m.origin.Host()); err == nil {
				names = append(names, "@"+name.String())
			}
		}
		if err := namesOthers(names); err != nil {
			return err
		}
	}
	if refused.Status == http.StatusUnprocessableEntity {
		// Somebody can have deleted a file since it was looked at.
		var gone *misskey.Error
		if err := m.checkFiles(ctx, n.FileIDs, 0); errors.As(err, &gone) && gone.Code == "NO_SUCH_FILE" {
			return err
		}
	}
	return fromMastodon(refused)
}

// made presents a post that exists, as far as the server has described it.
func (m mastodonServer) made(s mastodon.Status) misskey.Note {
	if s.Account.ID != "" && s.Visibility != "" {
		if n, ok := m.reader("thread").note(s); ok {
			return n
		}
	}
	return misskey.Note{ID: s.ID}
}

// DeleteNote deletes the files, too.
func (m mastodonServer) DeleteNote(ctx context.Context, id string) error {
	err := fromMastodon(m.client.DeleteStatus(ctx, id))
	if errors.Is(err, misskey.ErrRateLimited) {
		return &RefusalError{ErrDeletionLimit, err}
	}
	return err
}

// Unrenote makes one call to the server.
func (m mastodonServer) Unrenote(ctx context.Context, id string) (*misskey.Note, error) {
	return m.changed(m.client.Unreblog(ctx, id))
}

// React makes the note a favourite. The caller has made sure that the reaction
// is a heart.
func (m mastodonServer) React(ctx context.Context, id, _ string) (*misskey.Note, error) {
	return m.changed(m.client.Favourite(ctx, id))
}

// Unreact returns the note, as the server would show it unchanged for a while.
func (m mastodonServer) Unreact(ctx context.Context, id string) (*misskey.Note, error) {
	return m.changed(m.client.Unfavourite(ctx, id))
}

func (m mastodonServer) changed(s mastodon.Status, err error) (*misskey.Note, error) {
	if err != nil {
		return nil, fromMastodon(err)
	}
	n := m.made(s)
	if n.User.ID == "" {
		return nil, nil //nolint:nilnil // see remoteServer
	}
	return &n, nil
}

// Vote makes two calls to the server: votes are for a poll, which has an id of
// its own, and the server says only in words why it refuses one.
func (m mastodonServer) Vote(ctx context.Context, id string, choices []int) error {
	const call = "GET /api/v1/statuses/:id"
	s, err := m.client.Status(ctx, id)
	if err != nil {
		return fromMastodon(err)
	}
	refuse := func(code string) error { return &misskey.Error{Endpoint: call, Kind: misskey.ErrRefused, Code: code} }
	switch p := s.Poll; {
	case p == nil:
		return &misskey.Error{Endpoint: call, Kind: misskey.ErrNotFound, Detail: "it has no poll"}
	case slices.ContainsFunc(choices, func(choice int) bool { return choice >= len(p.Options) }):
		return &InputError{"choice", "does not exist"}
	case p.Expired:
		return refuse("ALREADY_EXPIRED")
	case s.Account.ID == m.self:
		return &InputError{"note", "is by the account itself, which cannot vote in its own polls"}
	case p.Voted:
		return refuse("ALREADY_VOTED")
	default:
		return fromMastodon(m.client.Vote(ctx, p.ID, choices))
	}
}

// Upload waits until the server has processed the file. If that takes too long,
// it returns the file all the same: Prepare looks again.
func (m mastodonServer) Upload(ctx context.Context, f misskey.NewFile) (misskey.DriveFile, error) {
	stored, ready, err := m.client.UploadMedia(ctx, mastodon.NewMedia{
		Name: cmp.Or(f.Name, "file"), Description: f.Comment, Size: f.Size, Content: f.Content,
	})
	if errors.Is(err, mastodon.ErrRefused) {
		return misskey.DriveFile{}, withCode(fromMastodon(err), "UNALLOWED_FILE_TYPE")
	}
	if err != nil {
		return misskey.DriveFile{}, fromMastodon(err)
	}
	if !ready {
		processed, err := m.processed(ctx, stored.ID, processedAfterUpload)
		var refused *misskey.Error
		if errors.As(err, &refused) && errors.Is(refused.Kind, misskey.ErrRefused) {
			return misskey.DriveFile{}, fmt.Errorf("while the server processed the file: %w", err)
		}
		if err == nil {
			stored = processed
		}
	}
	return m.file(stored, f.Name), nil
}

// DescribeFile returns no name, which the server does not know.
func (m mastodonServer) DescribeFile(ctx context.Context, id, comment string, _ bool) (misskey.DriveFile, error) {
	stored, err := m.client.DescribeMedia(ctx, id, comment)
	if errors.Is(err, mastodon.ErrNotFound) {
		return misskey.DriveFile{}, withCode(asMisskey(err, misskey.ErrRefused), "NO_SUCH_FILE")
	}
	if err != nil {
		return misskey.DriveFile{}, fromMastodon(err)
	}
	return m.file(stored, ""), nil
}

func (m mastodonServer) file(stored mastodon.Media, name string) misskey.DriveFile {
	f := fileOf(stored, false)
	f.Name = name
	f.KeptUntil = m.KeptUntil(stored.ID)
	return f
}
