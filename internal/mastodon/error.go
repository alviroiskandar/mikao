package mastodon

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// The kinds of failure. Each *Error is exactly one of them, or the
// context's error if the caller gave up; tell them apart with errors.Is.
// Look for ErrOutcomeUnknown before the context's errors: a change that
// the caller gave up on after sending it is both.
var (
	// ErrTokenRefused means that Mastodon does not know the token, or not
	// any more.
	ErrTokenRefused = errors.New("token refused")
	// ErrScopeMissing means that the token lacks the scope.
	ErrScopeMissing = errors.New("token lacks the scope")
	// ErrForbidden means that Mastodon does not let the account do this. If
	// even Me gives it, the account is disabled, suspended or not confirmed;
	// 4.7 has it for accounts that have moved, too. Mastodon says which only
	// in words.
	ErrForbidden = errors.New("not allowed to the account")
	// ErrRateLimited means that a limit was reached; see
	// Error.RetryAfter.
	ErrRateLimited = errors.New("rate limited")
	// ErrNotFound means that the post or user does not exist, or that
	// Mastodon does not admit it does.
	ErrNotFound = errors.New("not found")
	// ErrRefused means that Mastodon does not accept what was asked for.
	// OAuth has a code for the reason; see Error.Code.
	ErrRefused = errors.New("refused")
	// ErrLoginNeeded means that the server answers this only with a token,
	// and none was sent.
	ErrLoginNeeded = errors.New("the server does not answer without a token")
	// ErrUnavailable means that the server could not be reached, did not
	// answer in time or failed. If it could not be reached, the chain
	// holds the *netguard.DialError.
	ErrUnavailable = errors.New("server unavailable")
	// ErrBusy means that nothing was sent, because the call did not get its
	// turn; see Client.InTurn.
	ErrBusy = errors.New("too many calls at once")
	// ErrNotMastodon means that the answer is not what a supported release
	// of Mastodon sends.
	ErrNotMastodon = errors.New("not an answer of Mastodon")
	// ErrTurnedAway is an ErrNotMastodon: something in front of the server
	// answered 403, most likely as it does not want mikao's address.
	ErrTurnedAway = fmt.Errorf("refused by something in front of the server: %w", ErrNotMastodon)
	// ErrOutcomeUnknown means that a change may have been made or not.
	ErrOutcomeUnknown = errors.New("outcome unknown")
)

// Error is a failed call. It never contains the token or another secret of
// the call. Message and Detail may come from the server: they are short and
// printable, but otherwise untrusted.
type Error struct {
	// Call names what was asked for, such as "GET /api/v1/timelines/home",
	// without its parameters.
	Call string
	// Kind is one of the kinds above, or the context's error if the
	// caller gave up before anything can have been changed.
	Kind error
	// Status is that of the answer, or 0 if there was none.
	Status int
	// Code is that of OAuth for the error, such as "invalid_grant", or
	// empty.
	Code string
	// Unexpected has the names of users, as in Account.Acct, whom a post names
	// though NewStatus.AllowedMentions does not have them.
	Unexpected []string
	// Message is Mastodon's explanation, in any language. It is for logs.
	Message string
	// Detail describes a failure that Mastodon did not explain. It is for
	// logs: it may name mikao's own address.
	Detail string
	// RetryAfter is how long to wait after ErrRateLimited, or 0 if the
	// server did not say.
	RetryAfter time.Duration

	cause     error // from netguard or the context
	transient bool  // whether another try could succeed right away
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %v", e.Call, e.Kind)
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
	maxText       = 300
	maxRetryAfter = 24 * time.Hour
)

// clean makes text of a server fit for logs. The server knows the secrets
// of a call, so it could repeat them.
func clean(text string, secrets []Secret) string {
	for _, s := range secrets {
		if !s.IsZero() {
			text = strings.ReplaceAll(text, s.Reveal(), redacted)
		}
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

// oauthCodes are the reasons of RFC 6749 and RFC 6750 that Mastodon's answers
// have.
var oauthCodes = map[string]bool{
	"invalid_request": true, "invalid_client": true, "invalid_grant": true, "unauthorized_client": true,
	"unsupported_grant_type": true, "invalid_scope": true,
}

// explanation returns what an error answer says. isMastodon is false if it
// is not in the form of Mastodon's API, as when a proxy has answered.
func explanation(body []byte, secrets []Secret) (code, message string, isMastodon bool) {
	var answer struct {
		Error       *string `json:"error"`
		Description string  `json:"error_description"`
	}
	if json.Unmarshal(body, &answer) != nil || answer.Error == nil {
		return "", "", false
	}
	message = *answer.Error
	if oauthCodes[message] {
		code, message = message, answer.Description
	}
	return code, clean(message, secrets), true
}

// unexpected returns whom Error.Unexpected is about.
func unexpected(body []byte, secrets []Secret) (names []string) {
	var answer struct {
		Accounts []struct {
			Acct string `json:"acct"`
		} `json:"unexpected_accounts"`
	}
	const most = 50
	if json.Unmarshal(body, &answer) != nil {
		return nil
	}
	for _, a := range answer.Accounts[:min(len(answer.Accounts), most)] {
		names = append(names, clean(a.Acct, secrets))
	}
	return names
}

// kindOf classifies an error answer. Only Mastodon itself can blame the
// token or the account, since a proxy in front of the server may answer 401
// or 403 for reasons of its own.
func kindOf(status int, challenge, code string, isMastodon, withToken bool) error {
	switch {
	case status == http.StatusTooManyRequests:
		return ErrRateLimited
	case status >= 500 || status == http.StatusRequestTimeout:
		return ErrUnavailable
	case !isMastodon && status == http.StatusForbidden:
		return ErrTurnedAway
	case !isMastodon:
		return ErrNotMastodon
	case code != "":
		return ErrRefused
	case status == http.StatusUnauthorized && !withToken:
		return ErrLoginNeeded
	case status == http.StatusUnauthorized && strings.Contains(challenge, `error="invalid_token"`):
		return ErrTokenRefused
	case status == http.StatusUnauthorized:
		return ErrNotMastodon
	case status == http.StatusForbidden && strings.Contains(challenge, `error="insufficient_scope"`):
		return ErrScopeMissing
	case status == http.StatusForbidden:
		return ErrForbidden
	case status == http.StatusNotFound || status == http.StatusGone:
		return ErrNotFound
	}
	return ErrRefused
}

// retryAfter reads how long to wait. Mastodon names the time at which the
// limit begins anew; a proxy may send Retry-After, in seconds or as a date.
func retryAfter(h http.Header) time.Duration {
	var d time.Duration
	header := h.Get("Retry-After")
	if seconds, err := strconv.ParseUint(header, 10, 31); err == nil {
		d = time.Duration(seconds) * time.Second
	} else if at, err := http.ParseTime(header); err == nil {
		d = time.Until(at)
	} else if at, err := time.Parse(time.RFC3339, h.Get("X-RateLimit-Reset")); err == nil {
		d = time.Until(at)
	} else {
		return 0
	}
	return min(max(d, time.Second), maxRetryAfter)
}
