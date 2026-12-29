package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"mikao/internal/cache"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/service"
)

const (
	// maxBody is the largest JSON body.
	maxBody = 64 << 10
	// bodyTimeout is how long a client may take to send it.
	bodyTimeout = 10 * time.Second
	// apiTimeout limits an operation, such as one that waits for its
	// turn to hash a password.
	apiTimeout = 30 * time.Second
)

// api answers the requests of the JSON API.
type api struct {
	auth *auth
	log  *slog.Logger
}

// handle registers an operation for users who are logged in. Others get
// the status 401. h answers the request or returns an error, which
// becomes the answer.
func (a *api) handle(r chi.Router, method, pattern string, h func(http.ResponseWriter, *http.Request, service.Login) error) {
	a.handleWithin(r, apiTimeout, method, pattern, h)
}

// handleWithin is handle for an operation that has another time limit.
func (a *api) handleWithin(r chi.Router, timeout time.Duration, method, pattern string, h func(http.ResponseWriter, *http.Request, service.Login) error) {
	a.serve(r, timeout, method, pattern, func(w http.ResponseWriter, r *http.Request, login *service.Login) error {
		if login == nil {
			return errNotLoggedIn
		}
		return h(w, r, *login)
	})
}

// handlePublic registers an operation for everybody. login is nil if the
// request has no valid session.
func (a *api) handlePublic(r chi.Router, method, pattern string, h func(w http.ResponseWriter, r *http.Request, login *service.Login) error) {
	a.serve(r, apiTimeout, method, pattern, h)
}

func (a *api) serve(r chi.Router, timeout time.Duration, method, pattern string, h func(w http.ResponseWriter, r *http.Request, login *service.Login) error) {
	r.MethodFunc(method, pattern, func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		r = r.WithContext(ctx)
		private(w)
		login, err := a.auth.login(r)
		if err == nil {
			err = h(w, r, login)
		}
		if err != nil {
			writeError(w, r, a.log, err)
		}
	})
}

// Errors that arise in this package. The first three are the ones that
// loaders and handlers return too.
var (
	errNotFound    = errors.New("not found")
	errNotLoggedIn = errors.New("not logged in")
	errWrongLogin  = errors.New("wrong name or password")

	errOriginUnknown = errors.New("no address of mikao to come back to")
	errMiAuthEnded   = errors.New("no such MiAuth session")

	errCrossOrigin = errors.New("request from another site")
	errNoJSON      = errors.New("the body is not JSON")
	errMediaType   = errors.New("the body has another type than JSON")
	errTooLarge    = errors.New("the body is too large")

	errOtherConnection = errors.New("the page shows another connection")
	errUploadType      = errors.New("the body is not sent as a file")
	errNoLength        = errors.New("the size of the file is missing")
	errUploadBroken    = errors.New("the upload broke off")
	errNoUpgrade       = errors.New("the request does not open a WebSocket")
)

// errorAnswer is the body of every answer of the API with an error
// status; docs/api/README.md describes it.
type errorAnswer struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	// Code is for programs and does not change.
	Code string `json:"code"`
	// Message is a sentence for people.
	Message string `json:"message"`
	// Field is the input that is to blame, if it is one.
	Field string `json:"field,omitempty"`
	// To is the path of the page that is meant, if it is another one.
	To string `json:"to,omitempty"`
}

// apiErrors maps errors to answers. It is the only place that does.
var apiErrors = []struct {
	err           error
	status        int
	code, message string
}{
	{errNotLoggedIn, http.StatusUnauthorized, "not_logged_in", "You are not logged in."},
	// Not 401, which means that there is no session.
	{errWrongLogin, http.StatusForbidden, "wrong_login", "Wrong name or password."},
	{errCrossOrigin, http.StatusForbidden, "cross_origin", "The request came from another site."},
	{errNoJSON, http.StatusBadRequest, "malformed", "The request is malformed."},
	{errMediaType, http.StatusUnsupportedMediaType, "media_type", "The request must have the type application/json."},
	{errTooLarge, http.StatusRequestEntityTooLarge, "too_large", "The request is too large."},
	{errOriginUnknown, http.StatusBadRequest, "origin_unknown", "mikao does not know its own address. Whoever runs it has to set MIKAO_ORIGIN."},
	{errMiAuthEnded, http.StatusConflict, "miauth_ended", "This approval is not valid any more, or another user of mikao asked for it. Please begin again."},
	{errOtherConnection, http.StatusConflict, "other_connection", "This page does not belong to an account of yours any more, so nothing was changed. Please load it again."},
	{errUploadType, http.StatusUnsupportedMediaType, "media_type", "A file must be sent with the type application/octet-stream."},
	{errNoLength, http.StatusLengthRequired, "length_required", "The size of the file must be sent with it."},
	{errUploadBroken, http.StatusBadRequest, "upload_broken", "The upload broke off. Please try again."},
	{errNoUpgrade, http.StatusUpgradeRequired, "upgrade_required", "This has to be opened as a WebSocket."},
	{errNotFound, http.StatusNotFound, "not_found", "This does not exist."},
	{service.ErrAccountNotFound, http.StatusConflict, "other_connection", "One of these accounts is not connected any more, or somebody else has logged in here. Nothing was done with any of them. Please load the page again."},
	{service.ErrTooManySets, http.StatusConflict, "too_many_sets", "You have saved as many choices of accounts as you may. Delete one to save another."},
	{service.ErrNotFound, http.StatusNotFound, "not_found", "This does not exist."},
	{service.ErrNotAllowed, http.StatusForbidden, "not_allowed", "You are not allowed to do this."},
	{service.ErrWrongPassword, http.StatusForbidden, "wrong_password", "The current password is wrong."},
	{service.ErrCodeRequired, http.StatusForbidden, "code_required", "A code from your authenticator app is needed as well."},
	{service.ErrWrongCode, http.StatusForbidden, "wrong_code", "This code is wrong or was used already. Wait until your app shows the next one, or use a recovery code. If you have neither, an administrator can help."},
	{service.ErrTOTPOn, http.StatusConflict, "totp_on", "The second login step is on already."},
	{service.ErrTOTPOff, http.StatusConflict, "totp_off", "The second login step is off already."},
	{service.ErrNameTaken, http.StatusConflict, "name_taken", "This name is taken."},
	{service.ErrLastSuperadmin, http.StatusConflict, "last_superadmin", "This is the last enabled superadmin."},
	{service.ErrSettingChanged, http.StatusConflict, "setting_changed", "The setting has been changed in the meantime."},
	{service.ErrColumnsChanged, http.StatusConflict, "columns_changed", "The columns have been changed in the meantime, perhaps from another tab."},
	{service.ErrConnectionsClosed, http.StatusForbidden, "connections_closed", "No further accounts may be connected at the moment."},
	{service.ErrServerNotAllowed, http.StatusForbidden, "server_not_allowed", "Accounts on this server may not be connected here."},
	{service.ErrTooManyConnections, http.StatusConflict, "too_many_connections", "You have connected as many accounts as you may. Remove one to connect another."},
	{service.ErrAlreadyConnected, http.StatusConflict, "already_connected", "You have connected this account already."},
	{service.ErrOtherAccount, http.StatusConflict, "other_account", "The access token belongs to another account than this connection."},
	{service.ErrDisabledByAdministrator, http.StatusForbidden, "disabled_by_administrator", "An administrator has disabled this connection. Only an administrator can enable it again."},
	{service.ErrDisabled, http.StatusConflict, "connection_disabled", "This connection is disabled. Enable it first."},
	{service.ErrKeyInvalid, http.StatusConflict, "key_refused", "The server no longer accepts the access token of this connection. It needs a new one."},
	{service.ErrServerLacks, http.StatusUnprocessableEntity, "server_lacks", "This server lacks functions that mikao needs. It works with Misskey from 2026.9.0 on, Sharkey from 2025.4.7 on and yojo-art from 1.12.0 on."},
	{service.ErrTimelineOff, http.StatusForbidden, "timeline_off", "The server, or a role that this account has there, turns this timeline off."},
	{service.ErrNoTimeline, http.StatusNotFound, "no_timeline", "The server of this account has no such timeline."},
	{service.ErrNotSupported, http.StatusForbidden, "not_supported", "mikao cannot do this yet with accounts on this server."},
	{service.ErrUserUnresolved, http.StatusNotFound, "user_unresolved", "The server of this account does not know this user and could not find them on their own server."},
	{service.ErrListHidden, http.StatusForbidden, "list_hidden", "This user does not let the account see this list."},
	{service.ErrBlocked, http.StatusForbidden, "blocked", "This user blocks the account."},
	{service.ErrBlocking, http.StatusForbidden, "blocking", "The account blocks this user. Unblock them on the server first."},
	{service.ErrServerBlocked, http.StatusForbidden, "server_blocked", "The account blocks the whole server of this user. Unblock that on the account's server first."},
	{service.ErrUserMoved, http.StatusConflict, "user_moved", "This user has moved to another account. Nobody can follow this one any more, but you can follow the new one."},
	{service.ErrFollowLimit, http.StatusConflict, "follow_limit", "The server refused this, most likely because this account follows as many users as it may."},
	{service.ErrNoFollowRequest, http.StatusNotFound, "no_follow_request", "This user does not ask to follow the account any more."},
	{service.ErrStillSending, http.StatusConflict, "still_sending", "This note is just being posted. Please try again in a moment; it will not be posted twice."},
	{service.ErrKeyUsed, http.StatusConflict, "key_used", "Another version of this draft has been sent already, perhaps from another tab."},
	{service.ErrAlreadyScheduled, http.StatusConflict, "already_scheduled", "This draft is scheduled already, perhaps from another tab. Look at the scheduled posts to change it."},
	{service.ErrTooManyScheduled, http.StatusConflict, "too_many_scheduled", "You have as many scheduled posts as you may. Cancel one to schedule another."},
	{service.ErrScheduledPending, http.StatusConflict, "scheduled_pending", "This post waits for its time."},
	{service.ErrScheduledSending, http.StatusConflict, "scheduled_sending", "It is too late: this post is being sent at this moment."},
	{service.ErrScheduledPosted, http.StatusConflict, "scheduled_posted", "It is too late: this post was posted already."},
	{service.ErrScheduledFailed, http.StatusConflict, "scheduled_failed", "This post was not sent, and it will not be by itself. Load the page again to see why."},
	{service.ErrScheduledUnknown, http.StatusConflict, "scheduled_unknown", "This post may have been posted or not. Load the page again to decide what to do."},
	{service.ErrScheduledCancelled, http.StatusConflict, "scheduled_cancelled", "This post was cancelled."},
	{service.ErrScheduledChanged, http.StatusConflict, "scheduled_changed", "This post has been changed in the meantime, perhaps from another tab. Load the page again to see it."},
	{service.ErrNoteHidden, http.StatusForbidden, "note_hidden", "The author does not let this account see the note."},
	{service.ErrNotToPassOn, http.StatusForbidden, "not_to_pass_on", "The author does not let others pass this note on."},
	{service.ErrNotToQuote, http.StatusForbidden, "not_to_quote", "The author does not let this account quote the note."},
	{service.ErrFileNotReady, http.StatusConflict, "file_not_ready", "Nothing was sent: the server still works on a file. Please try again in a moment."},
	{service.ErrLocalNotesLeave, http.StatusUnprocessableEntity, "local_notes_leave", "Nothing was sent: this note is to stay on the server, but this server sends every note to other servers too."},
	{service.ErrLocalNotesUnsure, http.StatusUnprocessableEntity, "local_notes_unsure", "Nothing was sent: this note is to stay on the server, but the server does not say whether it would keep it to itself."},
	{service.ErrNotOwnNote, http.StatusForbidden, "not_own_note", "This account has not written the note."},
	{service.ErrFileGone, http.StatusConflict, "file_gone", "A file is no longer on the server. Remove it and attach it again."},
	{service.ErrProhibitedWords, http.StatusConflict, "prohibited_words", "The server does not allow some of the words in this note."},
	{service.ErrTooManyMentions, http.StatusConflict, "too_many_mentions", "The server does not allow so many mentions in a note."},
	{service.ErrDriveFull, http.StatusConflict, "drive_full", "The drive of this account is full."},
	{service.ErrFileRefused, http.StatusConflict, "file_refused", "The server does not allow this file."},
	{service.ErrFileTooLarge, http.StatusRequestEntityTooLarge, "file_too_large", "The server does not allow files this large."},
	{service.ErrAlreadyVoted, http.StatusConflict, "already_voted", "This account has voted already."},
	{service.ErrPollEnded, http.StatusConflict, "poll_ended", "This poll has ended."},
	{service.ErrChannelOnly, http.StatusForbidden, "channel_only", "Notes in this channel cannot be passed on outside of it."},
	{service.ErrNotApproved, http.StatusConflict, "not_approved", "The server knows of no approval. Please begin again."},

	// Of a Misskey server, in mikao's words: its own are untrusted. The
	// first that matches counts. An unknown outcome goes before its cause.
	// The status is not 502 or 504: Cloudflare replaces such answers with a
	// page of its own, and nobody would learn what is wrong.
	{misskey.ErrOutcomeUnknown, http.StatusServiceUnavailable, "outcome_unknown", "The server gave no clear answer. This may have happened or not."},
	{netguard.ErrAddressNotAllowed, http.StatusServiceUnavailable, "server_not_public", "This server has no public address, so mikao does not connect to it."},
	{netguard.ErrNotFound, http.StatusServiceUnavailable, "server_not_found", "There is no server of this name."},
	{netguard.ErrInvalidURL, http.StatusServiceUnavailable, "server_not_possible", "mikao cannot connect to this server any more."},
	{netguard.ErrNotHTTPS, http.StatusServiceUnavailable, "server_not_possible", "mikao cannot connect to this server without HTTPS."},
	{netguard.ErrUnreachable, http.StatusServiceUnavailable, "server_unavailable", "The server cannot be reached at the moment."},
	{misskey.ErrKeyRefused, http.StatusConflict, "key_refused", "The server no longer accepts the access token of this connection. It needs a new one."},
	{service.ErrApprovalNeeded, http.StatusForbidden, "approval_needed", "mikao did not need this when the account was connected. It has to ask the server for your approval again."},
	{misskey.ErrPermissionMissing, http.StatusForbidden, "permission_missing", "The access token of this connection does not allow this."},
	{misskey.ErrAccountSuspended, http.StatusForbidden, "account_suspended", "The server has suspended this account."},
	{misskey.ErrAccountDeleted, http.StatusConflict, "account_deleted", "This account has been deleted on its server."},
	{misskey.ErrAccountMoved, http.StatusConflict, "account_moved", "This account has moved to another one and can no longer do this."},
	{misskey.ErrRateLimited, http.StatusTooManyRequests, "rate_limited", "The server does not allow this so often."},
	{misskey.ErrNotFound, http.StatusNotFound, "not_found_on_server", "This does not exist on the server."},
	{misskey.ErrRefused, http.StatusConflict, "server_refused", "The server refused this."},
	{misskey.ErrTurnedAway, http.StatusServiceUnavailable, "server_blocks", "The server, or a service that protects it, refuses connections from mikao. Its administrators can allow them."},
	{misskey.ErrNotMisskey, http.StatusServiceUnavailable, "not_misskey", "The server does not answer like a Misskey or Mastodon that mikao supports."},
	{misskey.ErrUnavailable, http.StatusServiceUnavailable, "server_unavailable", "The server does not answer properly at the moment."},

	{misskey.ErrBusy, http.StatusServiceUnavailable, "busy", "mikao is busy. Please try again in a moment."},
	{cache.ErrBusy, http.StatusServiceUnavailable, "busy", "mikao is busy. Please try again in a moment."},
	{context.DeadlineExceeded, http.StatusServiceUnavailable, "busy", "mikao is busy. Please try again in a moment."},
}

// accountError is an error of an account, to be told in the words that the
// users of its server know.
type accountError struct {
	words service.Words
	err   error
}

func aboutAccount(c service.Connection, err error) error {
	if words := c.Abilities().Words; err != nil && words != service.WordsNotes {
		return &accountError{words, err}
	}
	return err
}

func (e *accountError) Error() string { return e.err.Error() }
func (e *accountError) Unwrap() error { return e.err }

// describe returns the status and the body for an error. It reports
// false if the error is a failure of mikao, which it does not describe.
func describe(err error) (status int, detail errorDetail, known bool) {
	var about *accountError
	if errors.As(err, &about) {
		status, detail, known = describe(about.err)
		var input *service.InputError
		if errors.As(about.err, &input) {
			detail.Message = "The " + about.words.SayInput(input) + "."
		} else {
			detail.Message = about.words.Say(detail.Message)
		}
		return status, detail, known
	}
	var unrevoked *service.UnrevokedKeyError
	if errors.As(err, &unrevoked) {
		status, detail, known = describe(unrevoked.Err)
		where := "Misskey"
		if unrevoked.Software == service.SoftwareMastodon {
			where = "the server"
		}
		detail.Message += " The access token that was approved may still be valid; you can revoke it in the settings of " + where + "."
		return status, detail, known
	}
	var input *service.InputError
	if errors.As(err, &input) {
		code := "invalid"
		var expire *service.FilesExpireError
		if errors.As(err, &expire) {
			code = "files_expire"
		}
		return http.StatusUnprocessableEntity, errorDetail{
			Code: code, Message: "The " + input.Error() + ".", Field: input.Field,
		}, true
	}
	var remote *misskey.Error
	if errors.Is(err, service.ErrDeletionLimit) {
		return http.StatusTooManyRequests, errorDetail{
			Code: "rate_limited", Message: "The server allows an account 30 deletions in half an hour. Please try again in " + soon(retryAfter(err)) + ".",
		}, true
	}
	if errors.As(err, &remote) {
		if errors.Is(remote.Kind, context.DeadlineExceeded) {
			err = misskey.ErrUnavailable // It is not mikao that is busy.
		}
		if errors.Is(remote.Kind, misskey.ErrRateLimited) && remote.RetryAfter > 0 {
			return http.StatusTooManyRequests, errorDetail{
				Code: "rate_limited", Message: "The server does not allow this so often. Please try again in " + soon(remote.RetryAfter) + ".",
			}, true
		}
	}
	var throttled *throttledError
	if errors.As(err, &throttled) {
		return http.StatusTooManyRequests, errorDetail{
			Code: "throttled", Message: "Too many failed attempts. Please try again in " + minutes(throttled.retryAfter) + ".",
		}, true
	}
	var elsewhere *redirectError
	if errors.As(err, &elsewhere) {
		return http.StatusConflict, errorDetail{
			Code: "load_document", Message: "This page has to be loaded as a document.", To: elsewhere.to,
		}, true
	}
	for _, e := range apiErrors {
		if errors.Is(err, e.err) {
			return e.status, errorDetail{Code: e.code, Message: e.message}, true
		}
	}
	return http.StatusInternalServerError, errorDetail{
		Code: "internal", Message: "Something went wrong. Please try again in a moment.",
	}, false
}

// soon is minutes for limits that can also be a matter of seconds.
func soon(d time.Duration) string {
	if d <= 10*time.Second {
		return "a few seconds"
	}
	return minutes(d)
}

func minutes(d time.Duration) string {
	if d > 2*time.Hour {
		return strconv.Itoa(int(math.Ceil(d.Hours()))) + " hours"
	}
	if n := int(math.Ceil(d.Minutes())); n > 1 {
		return strconv.Itoa(n) + " minutes"
	}
	return "a minute"
}

// writeError answers with an error.
func writeError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	status, detail, known := describe(err)
	if !known && !errors.Is(err, context.Canceled) {
		log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	}
	logRemote(r, log, err)
	if status == http.StatusTooManyRequests {
		setRetryAfter(w, retryAfter(err))
	}
	body, err := json.Marshal(errorAnswer{detail})
	if err != nil { // It has only strings.
		panic(err)
	}
	private(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// writeJSON answers with a result.
func writeJSON(w http.ResponseWriter, status int, result any) error {
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
	return nil
}

func setRetryAfter(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
}

// retryAfter returns how long to wait after the status 429.
func retryAfter(err error) time.Duration {
	var throttled *throttledError
	if errors.As(err, &throttled) {
		return throttled.retryAfter
	}
	var remote *misskey.Error
	if errors.As(err, &remote) && remote.RetryAfter > 0 {
		return remote.RetryAfter
	}
	return time.Minute // The server did not say.
}

// isOfServer reports whether a Misskey server is to blame for an error, or
// its address.
func isOfServer(err error) bool {
	var remote *misskey.Error
	if errors.As(err, &remote) {
		return true
	}
	for _, kind := range []error{
		misskey.ErrNotMisskey, netguard.ErrAddressNotAllowed, netguard.ErrInvalidURL, netguard.ErrNotHTTPS,
	} {
		if errors.Is(err, kind) {
			return true
		}
	}
	return false
}

// logRemote logs what a Misskey server did, of which the answer has only
// the kind.
func logRemote(r *http.Request, log *slog.Logger, err error) {
	var unrevoked *service.UnrevokedKeyError // It hides the server's from the chain.
	if !isOfServer(err) && !errors.As(err, &unrevoked) || errors.Is(err, context.Canceled) {
		return
	}
	attributes := []any{"method", r.Method, "path", r.URL.Path, "error", err}
	var dial *netguard.DialError
	if errors.As(err, &dial) {
		attributes = append(attributes, "cause", dial.Cause)
	}
	log.Info("a Misskey server failed", attributes...)
}

// decode reads a JSON body into the struct that into points to. The
// errors don't quote the body, which may hold a password.
func decode(w http.ResponseWriter, r *http.Request, into any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errMediaType
	}
	body, err := readBody(w, r, bodyTimeout)
	if err != nil {
		return err
	}
	if json.Unmarshal(body, into) != nil {
		return errNoJSON
	}
	return nil
}

func readBody(w http.ResponseWriter, r *http.Request, timeout time.Duration) ([]byte, error) {
	// Without the deadline, clients that never finish would hold on to
	// their connections. The server lifts it at the end of the body.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(timeout))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, errTooLarge
	}
	if err != nil {
		return nil, errNoJSON
	}
	return body, nil
}

// sameOrigin refuses requests that other sites make browsers send. It
// covers every route, so a handler need not think of it, as long as it
// changes nothing for the methods GET and HEAD.
//
// Browsers say in Sec-Fetch-Site whether a request comes from the same
// origin. Older ones send Origin, whose host is compared with that of
// the request; origin is accepted too, for a proxy that changes the
// host. It may be empty.
func sameOrigin(origin string, log *slog.Logger) (func(http.Handler) http.Handler, error) {
	protection := http.NewCrossOriginProtection()
	if origin != "" {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			return nil, err
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			checked := r
			if r.Header.Get("Upgrade") != "" {
				// A WebSocket begins with a GET, which is let through,
				// but another site could read from it.
				checked = r.WithContext(r.Context())
				checked.Method = http.MethodPost
			}
			if protection.Check(checked) != nil {
				writeError(w, r, log, errCrossOrigin)
				return
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}
