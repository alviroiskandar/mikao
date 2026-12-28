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
	a.handlePublic(r, method, pattern, func(w http.ResponseWriter, r *http.Request, login *service.Login) error {
		if login == nil {
			return errNotLoggedIn
		}
		return h(w, r, *login)
	})
}

// handlePublic registers an operation for everybody. login is nil if the
// request has no valid session.
func (a *api) handlePublic(r chi.Router, method, pattern string, h func(w http.ResponseWriter, r *http.Request, login *service.Login) error) {
	r.MethodFunc(method, pattern, func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), apiTimeout)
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

	errCrossOrigin = errors.New("request from another site")
	errNoJSON      = errors.New("the body is not JSON")
	errMediaType   = errors.New("the body has another type than JSON")
	errTooLarge    = errors.New("the body is too large")
)

// errorAnswer is the body of every answer of the API with an error
// status; docs/design/06-web.md describes it.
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
	{errNotFound, http.StatusNotFound, "not_found", "This does not exist."},
	{service.ErrNotFound, http.StatusNotFound, "not_found", "This does not exist."},
	{service.ErrNotAllowed, http.StatusForbidden, "not_allowed", "You are not allowed to do this."},
	{service.ErrWrongPassword, http.StatusForbidden, "wrong_password", "The current password is wrong."},
	{service.ErrNameTaken, http.StatusConflict, "name_taken", "This name is taken."},
	{service.ErrLastSuperadmin, http.StatusConflict, "last_superadmin", "This is the last enabled superadmin."},
	{service.ErrSettingChanged, http.StatusConflict, "setting_changed", "The setting has been changed in the meantime."},
	{service.ErrConnectionsClosed, http.StatusForbidden, "connections_closed", "No further accounts may be connected at the moment."},
	{service.ErrServerNotAllowed, http.StatusForbidden, "server_not_allowed", "Accounts on this server may not be connected here."},
	{context.DeadlineExceeded, http.StatusServiceUnavailable, "busy", "mikao is busy. Please try again in a moment."},
}

// describe returns the status and the body for an error. It reports
// false if the error is a failure of mikao, which it does not describe.
func describe(err error) (status int, detail errorDetail, known bool) {
	var input *service.InputError
	if errors.As(err, &input) {
		return http.StatusUnprocessableEntity, errorDetail{
			Code: "invalid", Message: "The " + input.Error() + ".", Field: input.Field,
		}, true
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
			Code: "load_document", Message: "This page has to be loaded as a document.",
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

func minutes(d time.Duration) string {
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
	var throttled *throttledError
	if errors.As(err, &throttled) {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(throttled.retryAfter.Seconds()))))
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
