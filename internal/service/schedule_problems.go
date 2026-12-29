package service

import (
	"context"
	"errors"

	"mikao/internal/misskey"
)

// ScheduleProblem says why a scheduled post was not posted, or not yet. It
// is stored, so a name must not change.
type ScheduleProblem string

// The problems that the scheduler itself has. The others are in problems.
const (
	// ProblemInterrupted means that mikao ended while it sent the post.
	ProblemInterrupted ScheduleProblem = "interrupted"
	// ProblemRestored is written by deploy/production/restore.sh.
	ProblemRestored ScheduleProblem = "restored"
	// ProblemMissed means that nobody has tried to send it in time, as when
	// mikao did not run.
	ProblemMissed ScheduleProblem = "missed"
	// ProblemUnusable means that the connection or its owner is disabled,
	// or the key invalid.
	ProblemUnusable ScheduleProblem = "account_unusable"

	// ProblemOtherAudience is that of a post that was posted, but not for
	// those whom its author chose. The detail says all.
	ProblemOtherAudience ScheduleProblem = "other_audience"

	problemNoAnswer    ScheduleProblem = "no_answer"
	problemInvalid     ScheduleProblem = "invalid"
	problemRateLimited ScheduleProblem = "rate_limited"
	problemServer      ScheduleProblem = "server_unavailable"
	problemInternal    ScheduleProblem = "internal"
)

// problem is what an error means for a scheduled post.
type problem struct {
	name ScheduleProblem
	err  error
	text string
	// retry means that another try may succeed soon, and unusable that it
	// takes somebody to enable the connection.
	retry, unusable bool
	// unknown means that the post may have been posted.
	unknown bool
}

// problems has the errors after which a post was not sent, but for the
// first. The first that matches counts.
var problems = []problem{
	{name: problemNoAnswer, err: misskey.ErrOutcomeUnknown, unknown: true, text: "The server gave no clear answer."},

	{name: ProblemUnusable, err: ErrDisabled, unusable: true, text: "The account could not be used at that time."},
	{name: ProblemUnusable, err: ErrDisabledByAdministrator, unusable: true},
	{name: ProblemUnusable, err: ErrKeyInvalid, unusable: true},
	{name: ProblemUnusable, err: misskey.ErrKeyRefused, unusable: true},
	{name: ProblemUnusable, err: ErrNotAllowed, unusable: true},
	{name: ProblemUnusable, err: ErrNotFound, unusable: true},

	{name: "file_gone", err: ErrFileGone, text: "A file is not on the server any more."},
	{name: "blocked", err: ErrBlocked, text: "The author of the other note blocks the account."},
	{name: "prohibited_words", err: ErrProhibitedWords, text: "The server does not allow some of the words."},
	{name: "too_many_mentions", err: ErrTooManyMentions, text: "The server does not allow so many mentions."},
	{name: "not_to_pass_on", err: ErrNotToPassOn, text: "The author of the other note does not let it be quoted."},
	{name: "not_to_pass_on", err: ErrChannelOnly},
	{name: "local_notes_leave", err: ErrLocalNotesLeave, text: "It is to stay on the server, but this server sends every note to other servers too."},
	{name: "local_notes_unsure", err: ErrLocalNotesUnsure, text: "It is to stay on the server, but the server does not say whether it would keep it to itself."},
	{name: "not_to_pass_on", err: ErrNotToQuote},
	{name: "note_gone", err: ErrNoteHidden, text: "The note that it replies to or quotes was deleted, or cannot be read any more."},
	{name: "note_gone", err: misskey.ErrNotFound},
	{name: "permission_missing", err: misskey.ErrPermissionMissing, text: "The access token of the account does not allow this."},
	{name: "account_gone", err: misskey.ErrAccountSuspended, text: "The account is suspended, was deleted or has moved."},
	{name: "account_gone", err: misskey.ErrAccountDeleted},
	{name: "account_gone", err: misskey.ErrAccountMoved},
	{name: "refused", err: misskey.ErrRefused, text: "The server refused it."},

	{name: "file_not_ready", err: ErrFileNotReady, retry: true, text: "The server still worked on a file."},
	{name: problemRateLimited, err: misskey.ErrRateLimited, retry: true, text: "The server does not allow so many notes at once."},
	{name: problemServer, err: misskey.ErrUnavailable, retry: true, text: "The server could not be reached."},
	{name: problemServer, err: misskey.ErrNotMisskey, retry: true},
	{name: problemServer, err: context.DeadlineExceeded, retry: true},
	{name: problemServer, err: misskey.ErrBusy, retry: true},

	// Not for errors.
	{name: ProblemInterrupted, text: "mikao was interrupted while it sent this."},
	{name: ProblemRestored, text: "mikao was restored from a backup, and does not know what became of this since."},
	{name: ProblemMissed, text: "It could not be sent within an hour of its time."},
	{name: problemInvalid, text: "It cannot be posted like this."},
	{name: problemInternal, text: "mikao had a problem of its own."},
}

// classify returns what an error means for a scheduled post. One that
// nobody has thought of is a problem of mikao, before anything was sent.
func classify(err error) problem {
	var input *InputError
	if errors.As(err, &input) {
		return problem{name: problemInvalid}
	}
	for _, p := range problems {
		if p.err != nil && errors.Is(err, p.err) {
			return p
		}
	}
	return problem{name: problemInternal, retry: true}
}

// Explain says it in a sentence, or returns nothing if there is none.
func (p ScheduleProblem) Explain() string {
	for _, known := range problems {
		if known.name == p && known.text != "" {
			return known.text
		}
	}
	return ""
}
