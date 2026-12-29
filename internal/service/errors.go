package service

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"mikao/internal/misskey"
)

// The errors that callers turn into messages, besides InputError. Any
// other error is a failure of mikao or its database.
var (
	// ErrNotFound means that there is no such thing, or that the
	// actor may not know that there is.
	ErrNotFound = errors.New("not found")
	// ErrAccountNotFound means that one of several connections does not exist,
	// or is not the actor's own. Nothing was done with any of them.
	ErrAccountNotFound = fmt.Errorf("one of the accounts: %w", ErrNotFound)
	// ErrTooManySets means that the owner has MaxAccountSets.
	ErrTooManySets = errors.New("the user has saved as many choices of accounts as allowed")
	// ErrNotAllowed means that the actor may not do this. It is also
	// the answer to an actor who was disabled or deleted meanwhile.
	ErrNotAllowed = errors.New("not allowed")
	// ErrNameTaken means that another user has the name, perhaps in
	// other case.
	ErrNameTaken = errors.New("the name is taken")
	// ErrLastSuperadmin means that nobody could administer mikao
	// afterwards.
	ErrLastSuperadmin = errors.New("this is the last enabled superadmin")
	// ErrSuperadminExists means that mikao is already set up.
	ErrSuperadminExists = errors.New("there is a superadmin already")
	// ErrWrongPassword means that a login or one's current password
	// is wrong. For a login it also stands for an unknown name and a
	// disabled user.
	ErrWrongPassword = errors.New("wrong password")
	// ErrCodeRequired means that the password is right, but that the user
	// has a second login step and gave no code.
	ErrCodeRequired = errors.New("a code is needed as well")
	// ErrWrongCode means that a code of the second login step is wrong or
	// was used before.
	ErrWrongCode = errors.New("wrong code")
	// ErrTOTPOn and ErrTOTPOff say why something about the second login
	// step of a user is not possible.
	ErrTOTPOn  = errors.New("the second login step is on already")
	ErrTOTPOff = errors.New("the second login step is off")
	// ErrAlreadyConnected means that the owner has a connection to the
	// account, or one with the same name on the same server.
	ErrAlreadyConnected = errors.New("the account is already connected")
	// ErrSeveralOwners means that several users have connected the
	// account, and the actor did not say whose connection to take.
	ErrSeveralOwners = errors.New("several users have connected this account")
	// ErrOtherAccount means that a new key belongs to another account
	// than the connection.
	ErrOtherAccount = errors.New("the key belongs to another account")
	// ErrDisabledByAdministrator means that the owner has to wait until
	// an administrator enables the connection.
	ErrDisabledByAdministrator = errors.New("an administrator has disabled the connection")
	// ErrDisabled means that the owner has disabled the connection.
	ErrDisabled = errors.New("the connection is disabled")
	// ErrKeyInvalid means that Misskey refused the connection's key
	// earlier, so that it needs a new one.
	ErrKeyInvalid = errors.New("the connection needs a new key")
	// ErrTimelineOff means that the server or a role of the account turns
	// the timeline off.
	ErrTimelineOff = errors.New("the server has turned this timeline off for the account")
	// ErrNoTimeline means that the servers of this kind have no such timeline.
	ErrNoTimeline = errors.New("the server has no such timeline")
	// ErrNotSupported means that mikao cannot do something with the accounts
	// on a server; see Abilities.
	ErrNotSupported = errors.New("mikao cannot do this yet with accounts on this server")
	// ErrApprovalNeeded means that mikao did not ask for what this takes when
	// the account was connected. Nothing was sent.
	ErrApprovalNeeded = fmt.Errorf("mikao did not need this when the account was connected, and has to be approved again: %w", misskey.ErrPermissionMissing)
	// ErrUserUnresolved means that the account's server does not know a
	// user of another server, and could not get them from there either.
	ErrUserUnresolved = errors.New("the account's server cannot find this user on the other server")
	// ErrListHidden means that a user does not let the account see who
	// follows them or whom they follow.
	ErrListHidden = errors.New("the user hides this list from the account")
	// ErrBlocked means that a user has blocked the account.
	ErrBlocked = errors.New("the user blocks the account")
	// ErrBlocking means that the account has blocked a user.
	ErrBlocking = errors.New("the account blocks the user")
	// ErrServerBlocked means that the account has blocked the whole server of
	// a user.
	ErrServerBlocked = errors.New("the account blocks the server of the user")
	// ErrUserMoved means that a user has moved to another account, so that
	// nobody can follow this one any more.
	ErrUserMoved = errors.New("the user has moved to another account, which can be followed instead")
	// ErrFollowLimit means that the server has refused that an account
	// follows a user, where it does so only for one that follows too many.
	ErrFollowLimit = errors.New("the server refused this, most likely as the account follows as many users as it may")
	// ErrNoFollowRequest means that a user does not ask to follow the
	// account, or not any more.
	ErrNoFollowRequest = errors.New("the user does not ask to follow the account")
	// ErrStillSending means that a note with this key is being posted.
	ErrStillSending = errors.New("the note is being posted at this moment")
	// ErrKeyUsed means that something else was posted with the key, or may
	// have been.
	ErrKeyUsed = errors.New("another note was sent with this key")
	// ErrAlreadyScheduled means that the draft with this key was scheduled,
	// perhaps with another text or time.
	ErrAlreadyScheduled = errors.New("the draft with this key is scheduled already")
	// ErrTooManyScheduled means that the owner has MaxScheduled posts.
	ErrTooManyScheduled = errors.New("the user has as many scheduled posts as allowed")
	// These say in which state a scheduled post is that does not allow
	// what was asked for.
	ErrScheduledPending   = errors.New("the scheduled post still waits for its time")
	ErrScheduledSending   = errors.New("the scheduled post is being sent at this moment")
	ErrScheduledPosted    = errors.New("the scheduled post was posted already")
	ErrScheduledFailed    = errors.New("the scheduled post has failed and will not be sent by itself")
	ErrScheduledUnknown   = errors.New("nobody knows whether the scheduled post was posted")
	ErrScheduledCancelled = errors.New("the scheduled post was cancelled")
	// ErrScheduledChanged means that a scheduled post is not any more what
	// the actor has seen.
	ErrScheduledChanged = errors.New("the scheduled post has been changed in the meantime")
	// ErrNoteHidden means that the account may not read a note.
	ErrNoteHidden = errors.New("the author does not let the account see the note")
	// ErrNotToPassOn means that a note is not for everybody, so that others
	// than its author can neither renote nor quote it.
	ErrNotToPassOn = errors.New("the author does not let the note be renoted or quoted")
	// ErrNotToQuote means that the author of a note does not let the account
	// quote it, though it may renote it.
	ErrNotToQuote = errors.New("the author does not let the account quote the note")
	// ErrFileNotReady means that the server still works on a file, so that no
	// note can have it yet. Nothing was sent.
	ErrFileNotReady = errors.New("the server still works on a file; nothing was sent")
	// ErrLocalNotesLeave means that a note is to stay on the server, by the
	// wish of its author or as it is about one that does, but that the
	// server would send it to others. ErrLocalNotesUnsure means that the
	// server does not say whether it would.
	ErrLocalNotesLeave  = errors.New("the note was not sent: it is to stay on the server, but this server sends every note to other servers too")
	ErrLocalNotesUnsure = errors.New("the note was not sent: it is to stay on the server, but the server does not say whether it would keep it to itself")
	// ErrDeletionLimit means that an account has deleted as many posts as its
	// server allows for now.
	ErrDeletionLimit = errors.New("the server allows an account 30 deletions in half an hour")
	// ErrNotOwnNote means that somebody else has written a note.
	ErrNotOwnNote = errors.New("the note is by somebody else")
	// ErrNotApproved means that a MiAuth request was not approved, or
	// that its key was collected before.
	ErrNotApproved = errors.New("the server knows of no approval")
	// ErrNoSession means that a token belongs to no session, or to one
	// that has ended.
	ErrNoSession = errors.New("not logged in")
	// ErrSettingChanged means that a setting no longer has the value the
	// actor has seen.
	ErrSettingChanged = errors.New("the setting has been changed in the meantime")
	// ErrColumnsChanged means that the columns of a user are not arranged any
	// more as the actor has seen them.
	ErrColumnsChanged = errors.New("the columns have been changed in the meantime")
	// ErrSettingUnreadable means that the database holds a value which
	// mikao does not understand.
	ErrSettingUnreadable = errors.New("the stored value of a setting cannot be read")
	// ErrConnectionsClosed means that the settings allow no new
	// connections.
	ErrConnectionsClosed = errors.New("no further accounts may be connected")
	// ErrServerNotAllowed means that the settings do not list the server.
	ErrServerNotAllowed = errors.New("accounts on this server may not be connected")
	// ErrServerLacks means that a server does not have all that mikao
	// needs, by its own list. The text is for users.
	ErrServerLacks = errors.New("this server lacks functions that mikao needs; it works with Misskey from 2026.9.0 on, Sharkey from 2025.4.7 on and yojo-art from 1.12.0 on")
	// ErrTooManyConnections means that the owner has as many connections
	// as the settings allow.
	ErrTooManyConnections = errors.New("the user has as many connections as allowed")
)

// InputError means that a value cannot be accepted.
type InputError struct {
	Field   string // the parameter, such as "name"
	Problem string // completes a sentence that begins with the field
}

func (e *InputError) Error() string { return e.Field + " " + e.Problem }

// FilesExpireError means that something cannot be scheduled for a time by which
// its server has deleted a file. It is an InputError too.
type FilesExpireError struct {
	// Until is the latest time for which it can be scheduled.
	Until time.Time
}

func (e *FilesExpireError) Error() string { return e.input().Error() }

// Unwrap returns the InputError.
func (e *FilesExpireError) Unwrap() error { return e.input() }

func (e *FilesExpireError) input() *InputError {
	return &InputError{"time", "is too late for the files: the server deletes a file a day after its upload if nothing has it by then. " +
		"It must be " + e.Until.UTC().Format("2006-01-02 15:04 MST") + " at the latest, or the files uploaded later"}
}

// UnrevokedKeyError means that an operation failed for the reason in Err
// after a server had given mikao a key, which could not be revoked. The
// user can revoke it there.
type UnrevokedKeyError struct {
	Err error
	// Cause says why the key may still be valid. It is not part of the
	// chain, or it could be taken for the reason of the failure.
	Cause error
	// Software is what the server runs.
	Software Software
}

func (e *UnrevokedKeyError) Error() string {
	return e.Err.Error() + "; the key that was approved could not be revoked: " + e.Cause.Error()
}

func (e *UnrevokedKeyError) Unwrap() error { return e.Err }

// RefusalError means that a server refused for a reason that has an error
// of this package.
type RefusalError struct {
	Reason error
	Err    error // the server's own
}

func (e *RefusalError) Error() string { return e.Reason.Error() + ": " + e.Err.Error() }

func (e *RefusalError) Unwrap() []error { return []error{e.Reason, e.Err} }

// The reasons of a RefusalError.
var (
	ErrFileGone        = errors.New("a file is not on the server any more")
	ErrProhibitedWords = errors.New("the server does not allow some of the words")
	ErrTooManyMentions = errors.New("the server does not allow so many mentions")
	ErrDriveFull       = errors.New("the drive of the account is full")
	ErrFileRefused     = errors.New("the server does not allow this file")
	ErrFileTooLarge    = errors.New("the server does not allow files this large")
	ErrAlreadyVoted    = errors.New("the account has voted already")
	ErrPollEnded       = errors.New("the poll has ended")
	ErrChannelOnly     = errors.New("the channel does not let its notes be passed on outside")
)

// refusals has Misskey's codes for them.
var refusals = []struct {
	reason error
	codes  []string
}{
	{ErrFileGone, []string{"NO_SUCH_FILE"}},
	{ErrBlocked, []string{"YOU_HAVE_BEEN_BLOCKED"}},
	{ErrProhibitedWords, []string{"CONTAINS_PROHIBITED_WORDS"}},
	{ErrTooManyMentions, []string{"CONTAINS_TOO_MANY_MENTIONS"}},
	{ErrDriveFull, []string{"NO_FREE_SPACE"}},
	{ErrFileRefused, []string{"INAPPROPRIATE", "UNALLOWED_FILE_TYPE"}},
	{ErrFileTooLarge, []string{"MAX_FILE_SIZE_EXCEEDED"}},
	{ErrAlreadyVoted, []string{"ALREADY_VOTED"}},
	{ErrPollEnded, []string{"ALREADY_EXPIRED"}},
	{ErrChannelOnly, []string{"CANNOT_RENOTE_OUTSIDE_OF_CHANNEL"}},
	{ErrNotToPassOn, []string{"CANNOT_RENOTE_DUE_TO_VISIBILITY"}},
}

// explainRefusal gives refusals of Misskey that somebody can do something
// about an error of their own.
func explainRefusal(err error) error {
	var refused *misskey.Error
	if !errors.As(err, &refused) || errors.Is(err, misskey.ErrOutcomeUnknown) {
		return err
	}
	for _, r := range refusals {
		if slices.Contains(r.codes, refused.Code) {
			return &RefusalError{r.reason, err}
		}
	}
	return err
}
