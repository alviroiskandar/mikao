package service

import (
	"context"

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
// Each method but Quotes asks the server. Those without a comment are of
// misskey.Client.
type remoteServer interface {
	keyClient

	HomeTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	LocalTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	SocialTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	GlobalTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error)
	Notifications(context.Context, misskey.Paging) (misskey.Page[misskey.Notification], error)
	MarkNotificationsRead(context.Context) error

	Note(ctx context.Context, id string) (misskey.Note, error)
	// Thread returns a note, what it replies to and the replies to it after
	// the one given, or from the first on. Replies returns only the latter,
	// without the replies to them. How much of a thread they have, and in
	// how many calls, is up to them.
	Thread(ctx context.Context, noteID, after string) (Thread, error)
	Replies(ctx context.Context, noteID, after string) (Replies, error)

	UserByID(ctx context.Context, id string) (misskey.UserDetail, error)
	UserByName(ctx context.Context, username, host string) (misskey.UserDetail, error)
	UserNotes(ctx context.Context, id string, withReplies bool, p misskey.Paging) (misskey.Page[misskey.Note], error)
	Followers(ctx context.Context, id string, p misskey.Paging) (misskey.Page[misskey.Following], error)
	Following(ctx context.Context, id string, p misskey.Paging) (misskey.Page[misskey.Following], error)
	Follow(ctx context.Context, id string) error
	Unfollow(ctx context.Context, id string) error
	FollowRequests(context.Context, misskey.Paging) (misskey.Page[misskey.FollowRequest], error)
	AcceptFollowRequest(ctx context.Context, id string) error
	RejectFollowRequest(ctx context.Context, id string) error
	CancelFollowRequest(ctx context.Context, id string) error

	CreateNote(context.Context, misskey.NewNote) (misskey.Note, error)
	DeleteNote(ctx context.Context, id string) error
	React(ctx context.Context, id, reaction string) error
	Unreact(ctx context.Context, id string) error
	Vote(ctx context.Context, id string, choice int) error
	Upload(context.Context, misskey.NewFile) (misskey.DriveFile, error)
	DescribeFile(ctx context.Context, id, comment string, sensitive bool) (misskey.DriveFile, error)

	OpenStream(context.Context) (serverStream, error)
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
}

// OpenStream is that of the client.
func (m misskeyServer) OpenStream(ctx context.Context) (serverStream, error) {
	stream, err := m.Client.OpenStream(ctx)
	if err != nil {
		return nil, err // and not a serverStream that holds nil
	}
	return stream, nil
}
