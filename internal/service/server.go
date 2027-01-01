package service

import (
	"context"
	"errors"
	"time"

	"mikao/internal/misskey"
)

// keyClient is what a server says and does about the key of a client.
type keyClient interface {
	// Me returns the account the key belongs to.
	Me(context.Context) (misskey.Me, error)
	CheckPermissions(context.Context) (misskey.KeyPermissions, error)
	RevokeKey(context.Context) error
	// Quotes reports whether a text of the server contains the key.
	Quotes(text string) bool
}

// remoteServer is what an account's server can do for the account. It is the
// only way in which the operations reach the server, and they do not ask what
// software that runs. The words and the types are Misskey's;
// docs/design/05-misskey-access.md says what they mean for other servers.
//
// Each method asks the server, but for Limits, LocalNotes, SendsEmojis, Quotes
// and those that say so where they are implemented. Methods without a comment
// are those of misskey.Client.
type remoteServer interface {
	keyClient

	// The timelines and UserNotes answer what follows a note with the same
	// notes that the newest part of the list has.
	HomeTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	LocalTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	SocialTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	GlobalTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	Notifications(context.Context, misskey.Paging) (misskey.Page[misskey.Notification], error)
	// MarkNotificationsRead marks those up to seen as read, the newest one that
	// the user has seen. It is empty for whoever has seen that there are none,
	// and nil to mark all. exact is false if the server can only mark all:
	// what has arrived meanwhile may be marked too then.
	MarkNotificationsRead(ctx context.Context, seen *string) (exact bool, err error)
	// Waiting says what waits for the user of the account.
	Waiting(context.Context) (waiting, error)
	// HeldBack says what the server does not show among the notifications. It
	// returns nil if servers of this kind show all. After an error, what it
	// returns has no numbers.
	HeldBack(context.Context) (*HeldBack, error)

	Note(ctx context.Context, id string) (misskey.Note, error)
	// Thread returns a note, what it replies to and the replies to it after
	// the one given, or from the first on. Replies returns only the latter,
	// without the replies to them. How much of a thread they have, and in
	// how many calls, is up to them.
	Thread(ctx context.Context, noteID, after string) (Thread, error)
	Replies(ctx context.Context, noteID, after string) (Replies, error)

	// NoteReactions returns who reacted to a note, with a certain reaction or, if
	// that is empty, with any. The cursors need not be ids of anything.
	NoteReactions(ctx context.Context, id, reaction string, p misskey.Paging) (misskey.Page[misskey.NoteReaction], error)
	// PopularHashtags returns those that many use at the time, the most popular
	// first.
	PopularHashtags(context.Context) ([]misskey.Hashtag, error)
	// HashtagNotes returns the notes with a hashtag, named without "#". There are
	// none with one that nobody has used.
	HashtagNotes(ctx context.Context, tag string, p misskey.Paging) (misskey.Page[misskey.Note], error)
	UserByID(ctx context.Context, id string) (misskey.UserDetail, error)
	UserByName(ctx context.Context, username, host string) (misskey.UserDetail, error)
	// SearchUsers finds users whose names begin with username, and whose host
	// begins with host, "." for the account's server or empty for all. It never
	// asks other servers.
	SearchUsers(ctx context.Context, username, host string, limit int) ([]misskey.User, error)
	// Photos returns the URLs of the photos of users by their ids, for one call.
	// It is not for servers with Abilities.PhotosByName.
	Photos(ctx context.Context, ids []string) (map[string]string, error)
	// UserNotes without withReplies leaves out replies to others.
	UserNotes(ctx context.Context, id string, withReplies bool, p misskey.Paging) (misskey.Page[misskey.Note], error)
	Followers(ctx context.Context, id string, p misskey.Paging) (misskey.Page[misskey.Following], error)
	Following(ctx context.Context, id string, p misskey.Paging) (misskey.Page[misskey.Following], error)
	Follow(ctx context.Context, id string) error
	Unfollow(ctx context.Context, id string) error
	FollowRequests(context.Context, misskey.Paging) (misskey.Page[misskey.FollowRequest], error)
	AcceptFollowRequest(ctx context.Context, id string) error
	// RejectFollowRequest returns ErrNoFollowRequest, or an error with the code
	// that explainUserError takes for it, if there is none.
	RejectFollowRequest(ctx context.Context, id string) error
	CancelFollowRequest(ctx context.Context, id string) error

	// LocalNotes says whether the server can keep a note to itself. If latest
	// is false, the answer can be some minutes old. An error means that the
	// server did not answer, and LocalNotesUnsure that it does not say.
	LocalNotes(ctx context.Context, latest bool) (LocalNotes, error)
	// Searchability says who may find the account's next note by searching,
	// for CreateNote. It is empty where the server does not ask for that.
	Searchability(context.Context) misskey.Searchability
	// SendsEmojis reports whether notes and users come with their own URLs and
	// those of all their custom emoji, so that nothing has to be filled in.
	SendsEmojis() bool
	// Limits says what a note may have. It waits a little for the server at
	// most; what is not known then is zero.
	Limits(context.Context) Limits
	// PostDefaults returns what the account has set for new notes.
	PostDefaults(context.Context) (PostDefaults, error)
	// Prepare checks and completes a note as only the server's kind demands. It
	// comes last before CreateNote, and also before a note is scheduled.
	Prepare(context.Context, misskey.NewNote) (misskey.NewNote, error)
	// CreateNote never makes two notes, and never one that Prepare has not
	// returned.
	CreateNote(context.Context, misskey.NewNote) (misskey.Note, error)
	DeleteNote(ctx context.Context, id string) error
	// Unrenote takes back the renote of a note, by the id of the note and not
	// of the renote. ErrNotSupported means that it takes the latter.
	//
	// It and the next two return the note as it is then if the server says so,
	// or nil.
	Unrenote(ctx context.Context, id string) (*misskey.Note, error)
	React(ctx context.Context, id, reaction string) (*misskey.Note, error)
	Unreact(ctx context.Context, id string) (*misskey.Note, error)
	// Vote takes several choices only with Abilities.VotesTogether.
	Vote(ctx context.Context, id string, choices []int) error
	// KeptUntil says when the server deletes a file, by its id, if no note has
	// it. It is nil if it stays.
	KeptUntil(fileID string) *time.Time
	Upload(context.Context, misskey.NewFile) (misskey.DriveFile, error)
	DescribeFile(ctx context.Context, id, comment string, sensitive bool) (misskey.DriveFile, error)

	OpenStream(context.Context) (serverStream, error)
	// FinishStreamed completes a note that came through a stream, in a timeline
	// or, if that is empty, with a notification. If it takes a call to the
	// server, it makes one at most, and none unless mayAsk returns true. It
	// returns false if the note must not show. The only error is that the key was
	// refused.
	FinishStreamed(ctx context.Context, timeline TimelineName, n *misskey.Note, mayAsk func() bool) (bool, error)
	// NotesNow returns those of up to notesAtOnce notes that the account may
	// read, by their ids. Only servers without Abilities.TellsAll have it.
	NotesNow(ctx context.Context, ids []string) ([]misskey.Note, error)
}

// serverStream is an open stream of a server; see misskey.Stream.
type serverStream interface {
	Connect(ctx context.Context, id, channel string) error
	Disconnect(ctx context.Context, id string) error
	WatchNote(ctx context.Context, id string) error
	UnwatchNote(ctx context.Context, id string) error
	Read(context.Context) (misskey.StreamMessage, error)
	Ping(context.Context) error
	Close()
}

// misskeyServer is a remoteServer that runs Misskey.
type misskeyServer struct {
	*misskey.Client
	// details describes the server, mostly from the cache. It can take as
	// long as the context allows, if the server or others are slow.
	details func(context.Context) (misskey.Meta, error)
	// parameters are what it takes with a new note, from the cache unless
	// latest is true.
	parameters func(ctx context.Context, latest bool) (misskey.NoteParameters, error)
}

// Notifications returns those of the account. If Misskey has left out all that
// it has found, it is asked for as many as it gives: there are none only if it
// has none among those.
func (m misskeyServer) Notifications(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Notification], error) {
	page, err := m.Client.Notifications(ctx, p)
	if err == nil && page.Last == "" && p.Limit < MaxNotifications {
		p.Limit = MaxNotifications
		page, err = m.Client.Notifications(ctx, p)
	}
	return page, err
}

// MarkNotificationsRead marks all, whatever was seen.
func (m misskeyServer) MarkNotificationsRead(ctx context.Context, _ *string) (exact bool, err error) {
	return false, m.Client.MarkNotificationsRead(ctx)
}

// Waiting makes one call, which tells both.
func (m misskeyServer) Waiting(ctx context.Context) (waiting, error) {
	me, err := m.Me(ctx)
	if err != nil {
		return waiting{}, err
	}
	return waiting{true, max(me.UnreadNotifications, 0), me.HasFollowRequests}, nil
}

// HeldBack is nil: Misskey has nothing of that kind.
func (misskeyServer) HeldBack(context.Context) (*HeldBack, error) { return nil, nil } //nolint:nilnil // see remoteServer

// RejectFollowRequest makes two calls, as Misskey does not tell that there was
// no request.
func (m misskeyServer) RejectFollowRequest(ctx context.Context, id string) error {
	found, err := m.UserByID(ctx, id)
	switch {
	case errors.Is(err, misskey.ErrNotFound):
		// A suspended user has no profile, but the request is there.
	case err != nil:
		return err
	case !found.HasPendingRequestToMe:
		return ErrNoFollowRequest
	}
	return m.Client.RejectFollowRequest(ctx, id)
}

// SendsEmojis is false: Misskey leaves out those of its own users.
func (misskeyServer) SendsEmojis() bool { return false }

// Photos is not supported: they have addresses with the names of the users.
func (misskeyServer) Photos(context.Context, []string) (map[string]string, error) {
	return nil, ErrNotSupported
}

// detailsWait limits how long somebody waits for the limits of a server. A
// page should not wait long for details it can do without.
const detailsWait = 2 * time.Second

// Limits returns those of the server as far as it tells them, and those of
// Misskey itself.
func (m misskeyServer) Limits(ctx context.Context) Limits {
	limits := SoftwareMisskey.limits()
	ctx, cancel := context.WithTimeout(ctx, detailsWait)
	defer cancel()
	meta, err := m.details(ctx)
	if err != nil {
		return limits // The cache has logged it.
	}
	limits.TextLimit = max(meta.MaxNoteTextLength, 0)
	if meta.MaxFileSize > 0 {
		limits.FileLimit = min(meta.MaxFileSize, maxUpload)
	}
	return limits
}

// PostDefaults makes no call: Misskey's own client has such settings for itself.
func (misskeyServer) PostDefaults(context.Context) (PostDefaults, error) {
	return PostDefaults{Visibility: misskey.VisibilityPublic}, nil
}

// Prepare has nothing to do: Misskey checks the rest.
func (misskeyServer) Prepare(_ context.Context, n misskey.NewNote) (misskey.NewNote, error) {
	return n, nil
}

// Unrenote is not that of Misskey, which would delete the quotes of the note
// too.
func (misskeyServer) Unrenote(context.Context, string) (*misskey.Note, error) {
	return nil, ErrNotSupported
}

func (m misskeyServer) React(ctx context.Context, id, reaction string) (*misskey.Note, error) {
	return nil, m.Client.React(ctx, id, reaction)
}

func (m misskeyServer) Unreact(ctx context.Context, id string) (*misskey.Note, error) {
	return nil, m.Client.Unreact(ctx, id)
}

// Vote takes one choice.
func (m misskeyServer) Vote(ctx context.Context, id string, choices []int) error {
	return m.Client.Vote(ctx, id, choices[0])
}

// KeptUntil is nil: files stay in the drive.
func (misskeyServer) KeptUntil(string) *time.Time { return nil }

// FinishStreamed has nothing to do: Misskey sends all, and the hub looks into
// what was not checked; see misskey.Note.IsUnchecked.
func (misskeyServer) FinishStreamed(context.Context, TimelineName, *misskey.Note, func() bool) (bool, error) {
	return true, nil
}

// NotesNow is not needed, as Misskey tells of changes.
func (misskeyServer) NotesNow(context.Context, []string) ([]misskey.Note, error) {
	return nil, ErrNotSupported
}

// OpenStream is that of the client.
func (m misskeyServer) OpenStream(ctx context.Context) (serverStream, error) {
	stream, err := m.Client.OpenStream(ctx)
	if err != nil {
		return nil, err // and not a serverStream that holds nil
	}
	return stream, nil
}
