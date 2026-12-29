package main

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"mikao/internal/misskey"
	"mikao/internal/service"
)

// The exit codes. Scripts rely on them; docs/cli/scripts.md explains them.
const (
	exitOK          = 0
	exitFailure     = 1
	exitUsage       = 2
	exitNotFound    = 3
	exitRefused     = 4
	exitUnknown     = 5
	exitNotShown    = 6
	exitPartly      = 7
	exitInterrupted = 130 // what shells report for Ctrl-C
)

const exitCodesHelp = `Exit codes:
  0    done
  1    failure, such as a database or a server that cannot be reached
  2    the command line or a value in it or in the input is not valid
  3    what the command names does not exist
  4    refused, such as a name that is taken; nothing was changed
  5    a server gave no clear answer: it may have been done or not
  6    done, but the result could not be printed
  7    done with some of several accounts, and surely not with the others
  130  interrupted; a change may have been made`

// usageError is a mistake in how a command was called or answered.
type usageError string

func (e usageError) Error() string { return string(e) }

// outputError means that a result could not be printed. Whatever the command
// does was done before that, and doing it again could post a note twice.
type outputError struct{ err error }

func (e *outputError) Error() string {
	return "it was done, but the result could not be printed: " + e.err.Error()
}
func (e *outputError) Unwrap() error { return e.err }

// notPrinted marks the error of writing a result, if there is one.
func notPrinted(err error) error {
	if err == nil {
		return nil
	}
	return &outputError{err}
}

// errorOf names the account that an error is about. Mistakes in how the command
// was called have nothing to do with it.
func errorOf(c service.Connection, err error) error {
	var usage usageError
	var input *service.InputError
	if err == nil || errors.Is(err, errDeclined) || errors.As(err, &usage) || errors.As(err, &input) {
		return err
	}
	return aboutAccount(c, err)
}

// accountError is an error with an account, told in the words that the users
// of its server know.
type accountError struct {
	account service.Connection
	err     error
}

func aboutAccount(c service.Connection, err error) error { return &accountError{c, err} }

func (e *accountError) Error() string {
	text, words := e.err.Error(), e.account.Abilities().Words
	var input *service.InputError
	if errors.As(e.err, &input) {
		text = strings.Replace(text, input.Error(), words.SayInput(input), 1)
	}
	// Only the sentences of mikao: a server can have written the rest.
	for _, known := range explanations {
		if errors.Is(e.err, known.err) {
			text = strings.Replace(text, known.err.Error(), words.Say(known.err.Error()), 1)
		}
	}
	return e.account.Address() + ": " + text
}

func (e *accountError) Unwrap() error { return e.err }

var errDeclined = errors.New("not confirmed; nothing was changed")

var errNewerNotifications = errors.New("there are newer notifications; none was marked as read")

// explanations says what the errors with a meaning of their own lead to.
// The hint follows the error's text.
var explanations = []struct {
	err  error
	code int
	hint string
}{
	{service.ErrNotFound, exitNotFound, ""},
	{service.ErrNotAllowed, exitRefused, ""},
	{service.ErrNameTaken, exitRefused, ""},
	{service.ErrLastSuperadmin, exitRefused, "; create or enable another one first"},
	{service.ErrSuperadminExists, exitRefused, `; "mikao user create --role superadmin" adds another`},
	{service.ErrAlreadyConnected, exitRefused, `; "mikao account set-key" gives it another key`},
	{service.ErrSeveralOwners, exitUsage, "; name one with --owner"},
	{service.ErrOtherAccount, exitRefused, ""},
	{service.ErrTOTPOff, exitRefused, ""},
	{service.ErrNotApproved, exitRefused, "; a code works once, and for ten minutes"},
	{service.ErrDisabled, exitRefused, "; enable it first"},
	{service.ErrDisabledByAdministrator, exitRefused, "; enable it first"},
	{service.ErrKeyInvalid, exitRefused, `; "mikao account set-key" takes one`},
	{service.ErrKeyInFile, exitRefused, ""},
	{fs.ErrExist, exitRefused, ""},
	{service.ErrConnectionsClosed, exitRefused, `; "mikao settings set new-connections true" allows it`},
	{service.ErrServerNotAllowed, exitRefused, `; "mikao settings get allowed-servers" shows which may be used`},
	{service.ErrTooManyConnections, exitRefused, `; "mikao settings set connections-per-user" changes how many`},
	{service.ErrSettingUnreadable, exitFailure, `; "mikao settings reset" gives it its default`},
	{service.ErrServerLacks, exitRefused, ""},
	{service.ErrTimelineOff, exitRefused, ""},
	{service.ErrNoTimeline, exitRefused, ""},
	{service.ErrNotSupported, exitRefused, ""},
	{service.ErrUserUnresolved, exitNotFound, ""},
	{service.ErrListHidden, exitRefused, ""},
	{service.ErrBlocked, exitRefused, ""},
	{service.ErrBlocking, exitRefused, ""},
	{service.ErrServerBlocked, exitRefused, ""},
	{service.ErrUserMoved, exitRefused, ""},
	{service.ErrFollowLimit, exitRefused, ""},
	{service.ErrNoFollowRequest, exitNotFound, ""},
	{errAcceptedMeanwhile, exitRefused, ""},
	{service.ErrNoteHidden, exitRefused, ""},
	{service.ErrNotToPassOn, exitRefused, ""},
	{service.ErrNotToQuote, exitRefused, ""},
	{service.ErrFileNotReady, exitRefused, "; try again in a moment"},
	{service.ErrAlreadyVoted, exitRefused, ""},
	{service.ErrLocalNotesLeave, exitRefused, ""},
	{service.ErrLocalNotesUnsure, exitRefused, ""},
	{service.ErrDeletionLimit, exitRefused, ""},
	{service.ErrNotOwnNote, exitRefused, ""},
	{service.ErrFileGone, exitNotFound, ""},
	{errSetShrunk, exitRefused, ""},
	{service.ErrTooManySets, exitRefused, `; "mikao crosspost sets delete" makes room`},
	{service.ErrTooManyScheduled, exitRefused, "; cancel some, or wait"},
	{service.ErrScheduledPending, exitRefused, ""},
	{service.ErrScheduledSending, exitRefused, "; look at it again in a moment"},
	{service.ErrScheduledPosted, exitRefused, ""},
	{service.ErrScheduledFailed, exitRefused, `; "mikao schedule retry" sends it now`},
	{service.ErrScheduledUnknown, exitRefused, `; look for the note, then use "mikao schedule resolve"`},
	{service.ErrScheduledCancelled, exitRefused, ""},
	{service.ErrScheduledChanged, exitRefused, ""},
	{errDeclined, exitRefused, ""},
	{errNewerNotifications, exitRefused, ""},

	// Of the server of an account.
	{misskey.ErrKeyRefused, exitRefused, `; "mikao account set-key" gives the connection another one`},
	{misskey.ErrPermissionMissing, exitRefused, `; "mikao account set-key" gives the connection another key`},
	{misskey.ErrNotFound, exitNotFound, ""},
	{misskey.ErrRateLimited, exitRefused, ""},
	{misskey.ErrAccountSuspended, exitRefused, ""},
	{misskey.ErrAccountDeleted, exitRefused, ""},
	{misskey.ErrAccountMoved, exitRefused, ""},
	{misskey.ErrRefused, exitRefused, ""},
}

// explain returns what to tell about an error, and the exit code.
func explain(ctx context.Context, err error) (message string, code int) {
	var output *outputError
	if errors.As(err, &output) {
		return err.Error(), exitNotShown
	}
	// Before the interruption that may have been the cause: whoever tries
	// again has to know.
	if errors.Is(err, misskey.ErrOutcomeUnknown) {
		return err.Error() + "; it may have been done or not, so look before you try again", exitUnknown
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return "interrupted", exitInterrupted
	}
	for _, e := range explanations {
		if errors.Is(err, e.err) {
			var remote *misskey.Error
			if errors.As(err, &remote) && remote.RetryAfter > 0 {
				return err.Error() + "; try again in " + remote.RetryAfter.String(), e.code
			}
			return err.Error() + e.hint, e.code
		}
	}
	var cross *crossError
	if errors.As(err, &cross) {
		return err.Error(), cross.code
	}
	var usage usageError
	var input *service.InputError
	if errors.As(err, &usage) || errors.As(err, &input) {
		return err.Error(), exitUsage
	}
	return err.Error(), exitFailure
}
