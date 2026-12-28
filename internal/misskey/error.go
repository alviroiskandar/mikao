package misskey

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// The kinds of failure. Each *Error is exactly one of them, or the
// context's error if the caller gave up; tell them apart with errors.Is.
// Look for ErrOutcomeUnknown before the context's errors: a write that
// the caller gave up on after sending it is both.
var (
	// ErrKeyRefused means that Misskey does not know the key.
	ErrKeyRefused = errors.New("key refused")
	// ErrPermissionMissing means that the key lacks the permission.
	ErrPermissionMissing = errors.New("key lacks the permission")
	// ErrAccountSuspended means that the key's account is suspended.
	ErrAccountSuspended = errors.New("account suspended")
	// ErrAccountDeleted means that the key's account was deleted.
	ErrAccountDeleted = errors.New("account deleted")
	// ErrAccountMoved means that the key's account has moved to another
	// one and can therefore no longer do this. It can do other things.
	ErrAccountMoved = errors.New("account moved")
	// ErrRateLimited means that a limit was reached; see
	// Error.RetryAfter.
	ErrRateLimited = errors.New("rate limited")
	// ErrNotFound means that the note, user, file or follow request does
	// not exist, or that Misskey does not admit it does.
	ErrNotFound = errors.New("not found")
	// ErrRefused means that Misskey refused for the reason in Error.Code.
	// A file beyond the size the server accepts may have no code, only
	// the status 413.
	ErrRefused = errors.New("refused")
	// ErrUnavailable means that the server could not be reached, did not
	// answer in time or failed. If it could not be reached, the chain
	// holds the *netguard.DialError.
	ErrUnavailable = errors.New("server unavailable")
	// ErrBusy means that nothing was sent, because the call did not get its
	// turn; see Client.InTurn.
	ErrBusy = errors.New("too many calls at once")
	// ErrNotMisskey means that the answer is not what a supported release
	// of Misskey sends.
	ErrNotMisskey = errors.New("not an answer of Misskey")
	// ErrTurnedAway is an ErrNotMisskey: something in front of the server
	// answered 403, most likely as it does not want mikao's address.
	ErrTurnedAway = fmt.Errorf("refused by something in front of the server: %w", ErrNotMisskey)
	// ErrOutcomeUnknown means that a write may have happened or not. It
	// must not be repeated without asking whoever wanted it.
	ErrOutcomeUnknown = errors.New("outcome unknown")
)

// Error is a failed call. It never contains the key. Code, Message and
// Detail may come from the server: they are short and printable, but
// otherwise untrusted.
type Error struct {
	Endpoint string
	// Kind is one of the kinds above, or the context's error if the
	// caller gave up before anything can have been changed.
	Kind error
	// Status is that of the answer, or 0 if there was none.
	Status int
	// Code is Misskey's own code for the error, such as
	// "ALREADY_REACTED", or empty.
	Code string
	// Message is Misskey's explanation, in English.
	Message string
	// Detail describes a failure that Misskey did not explain. It is for
	// logs: it may name mikao's own address.
	Detail string
	// RetryAfter is how long to wait after ErrRateLimited, or 0 if the
	// server did not say.
	RetryAfter time.Duration

	cause     error // from netguard or the context
	transient bool  // whether another try could succeed right away
	refused   bool  // whether a stream was closed for what the account may do
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %v", e.Endpoint, e.Kind)
	if e.Status != 0 {
		fmt.Fprintf(&b, ", status %d", e.Status)
	}
	if e.Code != "" {
		fmt.Fprintf(&b, ", %s", e.Code)
	}
	for _, s := range []string{e.Message, e.Detail} {
		if s != "" {
			fmt.Fprintf(&b, ": %q", s)
		}
	}
	return b.String()
}

// Unwrap gives errors.Is and errors.As the kind and the cause.
func (e *Error) Unwrap() []error {
	if e.cause == nil {
		return []error{e.Kind}
	}
	return []error{e.Kind, e.cause}
}

const (
	maxCode       = 64
	maxText       = 300
	maxRetryAfter = 24 * time.Hour
)

var codePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// clean makes text of a server fit for logs. The server knows the key,
// so it could repeat it.
func clean(text string, key Key) string {
	if k := key.Reveal(); k != "" {
		text = strings.ReplaceAll(text, k, redacted)
	}
	var b strings.Builder
	n := 0
	for _, r := range text {
		if n++; n > maxText {
			b.WriteString("...")
			break
		}
		if !unicode.IsPrint(r) {
			r = unicode.ReplacementChar
		}
		b.WriteRune(r)
	}
	return b.String()
}

// explanation returns the code and message of an error answer, or
// nothing if the answer is not in Misskey's form.
func explanation(body []byte, key Key) (code, message string) {
	var answer struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return "", ""
	}
	code = answer.Error.Code
	if len(code) > maxCode || !codePattern.MatchString(code) || clean(code, key) != code {
		return "", ""
	}
	return code, clean(answer.Error.Message, key)
}

// internalError is the code for whatever Misskey did not expect.
const internalError = "INTERNAL_ERROR"

// kindOf classifies an error answer. Only Misskey's own code can blame
// the key or the account, since a proxy in front of the server may
// answer 401 or 403 for reasons of its own. Many codes come with status
// 400, whatever they mean.
func kindOf(status int, code string, upload bool) error {
	switch code {
	case "AUTHENTICATION_FAILED":
		return ErrKeyRefused
	case "PERMISSION_DENIED":
		return ErrPermissionMissing
	case "YOUR_ACCOUNT_SUSPENDED":
		return ErrAccountSuspended
	case "USER_IS_DELETED":
		return ErrAccountDeleted
	case "YOUR_ACCOUNT_MOVED":
		return ErrAccountMoved
	case "RATE_LIMIT_EXCEEDED":
		return ErrRateLimited
	case internalError:
		return ErrUnavailable
	case "UNKNOWN_API_ENDPOINT":
		return ErrNotMisskey
	case "NO_FOLLOW_REQUEST", "FOLLOW_REQUEST_NOT_FOUND",
		// Misskey says that a suspended user does not exist.
		"USER_SUSPENDED":
		return ErrNotFound
	}
	switch {
	case strings.HasPrefix(code, "NO_SUCH_"):
		return ErrNotFound
	case status == http.StatusTooManyRequests:
		return ErrRateLimited
	case code != "":
		return ErrRefused
	case status >= 500 || status == http.StatusRequestTimeout:
		return ErrUnavailable
	case status == http.StatusRequestEntityTooLarge,
		// Misskey refuses a malformed upload without explaining.
		upload && status == http.StatusBadRequest:
		return ErrRefused
	case status == http.StatusForbidden:
		return ErrTurnedAway
	default:
		return ErrNotMisskey
	}
}

// retryAfter reads the header of that name: seconds or a date.
func retryAfter(header string) time.Duration {
	if header == "" {
		return 0
	}
	var d time.Duration
	if seconds, err := strconv.ParseUint(header, 10, 31); err == nil {
		d = time.Duration(seconds) * time.Second
	} else if at, err := http.ParseTime(header); err == nil {
		d = time.Until(at)
	} else {
		return 0
	}
	// Misskey says 0 for less than a second.
	return min(max(d, time.Second), maxRetryAfter)
}
