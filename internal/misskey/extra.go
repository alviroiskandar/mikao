package misskey

import (
	"time"

	"mikao/internal/richtext"
)

// NoteExtra is what servers of other software say of a note, for whoever
// answers for them in the types of this package. Misskey's notes have none.
type NoteExtra struct {
	// Content is Text as a tree. Text is not in Misskey's markup then, nor
	// is the content warning. It is nil only for a mere renote.
	Content  []richtext.ContentNode
	EditedAt *time.Time
	// LeftOut means that a missing Reply or Renote was not sent along. It
	// says nothing of whether that note is deleted.
	LeftOut bool
	// QuoteState says why a quoted note is missing.
	QuoteState QuoteState
	// Renoted means that the account has renoted the note.
	Renoted bool
	// Filters are the names of those of the account that the note matches.
	Filters []string
	// FilteredOut means that they hide the note for good. There is nothing
	// of it but its id and time then.
	FilteredOut bool
	// VotesHidden means that the poll tells no votes yet, and Voters is how
	// many have voted, if that is known.
	VotesHidden bool
	Voters      *int
	// VoteClosed means that the account cannot vote in the poll, or not any
	// more, as in its own ones.
	VoteClosed bool
	// Mentions are the users whom the note names.
	Mentions []User
	// Quotable says whether the account may quote the note.
	Quotable Quotable
	// Unchecked means that Renote, which the note quotes, came through a stream
	// that is the same for everybody: whether the account may and wants to see
	// it was not checked.
	Unchecked bool
}

// UnmarshalJSON reads nothing. What a server sends under this name is not
// what this package promises: a tree could have any size, for one.
func (*NoteExtra) UnmarshalJSON([]byte) error { return nil }

// Quotable says whether an account may quote a note. It is empty where the
// server has no rules for that but the visibility.
type Quotable string

// The answers.
const (
	QuotableYes  Quotable = "yes"
	QuotableAsks Quotable = "asks" // the author has to agree afterwards
	QuotableNo   Quotable = "no"
)

// Values returns the answers as text, for the TypeScript of the pages.
func (Quotable) Values() []string {
	return []string{string(QuotableYes), string(QuotableAsks), string(QuotableNo)}
}

// QuoteState says why a quoted note is not there. It is empty if it is, or if
// a note quotes none.
type QuoteState string

// The states.
const (
	QuotePending     QuoteState = "pending"     // its author has not agreed yet
	QuoteRefused     QuoteState = "refused"     // or does not agree any more
	QuoteDeleted     QuoteState = "deleted"     // it is gone
	QuoteMuted       QuoteState = "muted"       // the account mutes or blocks its author
	QuoteUnavailable QuoteState = "unavailable" // the account may not see it, or anything else
)

// Values returns the states as text, for the TypeScript of the pages.
func (QuoteState) Values() []string {
	return []string{
		string(QuotePending), string(QuoteRefused), string(QuoteDeleted), string(QuoteMuted), string(QuoteUnavailable),
	}
}

// NotificationExtra is like NoteExtra for a notification.
type NotificationExtra struct {
	// Name is what the server calls the type.
	Name string
	// Subject names what the notification is about, and Text is what somebody
	// has written about it. Both may be empty.
	Subject, Text string
	// URL is a page of the server with more about it, or empty.
	URL string
}

// UnmarshalJSON reads nothing; see NoteExtra.
func (*NotificationExtra) UnmarshalJSON([]byte) error { return nil }

// The types of notifications that only servers of other software have, with
// what they have besides ID, CreatedAt, Type and Extra. A Misskey server can
// have types with these names too, which mean what it wants.
const (
	NotificationEdited            NotificationType = "edited"            // User, Note: one that the account had to do with
	NotificationQuotedEdited      NotificationType = "quotedEdited"      // User, Note: one that the account quotes
	NotificationFollowsLost       NotificationType = "followsLost"       // Subject: the server or user that was blocked or suspended
	NotificationModerationWarning NotificationType = "moderationWarning" // Subject: what was done; Text
	NotificationYearInReview      NotificationType = "yearInReview"      //
	NotificationUserSignedUp      NotificationType = "userSignedUp"      // User; for moderators
	NotificationUserReported      NotificationType = "userReported"      // User, Subject: who was reported, Text; for moderators
	NotificationCollected         NotificationType = "collected"         // User, Subject: a list that has the account now
	NotificationCollectionEdited  NotificationType = "collectionEdited"  // User, Subject
)

// ExtraNotificationTypes are all of them.
var ExtraNotificationTypes = []NotificationType{
	NotificationEdited, NotificationQuotedEdited, NotificationFollowsLost, NotificationModerationWarning, NotificationYearInReview,
	NotificationUserSignedUp, NotificationUserReported, NotificationCollected, NotificationCollectionEdited,
}

// UserExtra is like NoteExtra for a user's profile.
type UserExtra struct {
	// Description is that of the profile as a tree, and never nil.
	Description []richtext.ContentNode
	Fields      []FieldExtra // of each field of the profile
	// Address is the name by which other servers know a user of this one, as
	// this one says, if it has another host than the server.
	Address string
	// ServerBlocked means that the account blocks the server of the user.
	ServerBlocked bool
}

// FieldExtra is the value of a field as a tree.
type FieldExtra struct {
	Value []richtext.ContentNode
	// VerifiedAt is when the server saw that the page behind the link names
	// the user, too.
	VerifiedAt *time.Time
}

// UnmarshalJSON reads nothing; see NoteExtra.
func (*UserExtra) UnmarshalJSON([]byte) error { return nil }
