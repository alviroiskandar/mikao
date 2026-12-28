package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/service"
)

// chain is an error like those of internal/misskey, whose cause only that
// package can set.
type chain struct{ errs []error }

func (c chain) Error() string   { return "chain" }
func (c chain) Unwrap() []error { return c.errs }

// What a server writes stays out of the answers.
func TestErrorsOfServers(t *testing.T) {
	remote := func(kind error) *misskey.Error {
		return &misskey.Error{Endpoint: "i", Kind: kind, Message: "<b>stranger</b>", Detail: "10.1.2.3"}
	}
	limited := remote(misskey.ErrRateLimited)
	limited.RetryAfter = 90 * time.Second
	for _, test := range []struct {
		name       string
		err        error
		status     int
		code, says string
	}{
		{"key refused", remote(misskey.ErrKeyRefused), http.StatusConflict, "key_refused", "new one"},
		{"permission", remote(misskey.ErrPermissionMissing), http.StatusForbidden, "permission_missing", "does not allow"},
		{"suspended", remote(misskey.ErrAccountSuspended), http.StatusForbidden, "account_suspended", "suspended"},
		{"deleted", remote(misskey.ErrAccountDeleted), http.StatusConflict, "account_deleted", "deleted"},
		{"moved", remote(misskey.ErrAccountMoved), http.StatusConflict, "account_moved", "moved"},
		{"limit", limited, http.StatusTooManyRequests, "rate_limited", "2 minutes"},
		{"limit without a time", remote(misskey.ErrRateLimited), http.StatusTooManyRequests, "rate_limited", "often"},
		{"missing", remote(misskey.ErrNotFound), http.StatusNotFound, "not_found_on_server", "on the server"},
		{"refused", remote(misskey.ErrRefused), http.StatusConflict, "server_refused", "refused"},
		{"down", remote(misskey.ErrUnavailable), http.StatusServiceUnavailable, "server_unavailable", "at the moment"},
		{"slow", remote(context.DeadlineExceeded), http.StatusServiceUnavailable, "server_unavailable", "at the moment"},
		{"blocked", remote(misskey.ErrTurnedAway), http.StatusServiceUnavailable, "server_blocks", "refuses connections"},
		{"something else", remote(misskey.ErrNotMisskey), http.StatusServiceUnavailable, "not_misskey", "Misskey"},
		{"unknown outcome", remote(misskey.ErrOutcomeUnknown), http.StatusServiceUnavailable, "outcome_unknown", "or not"},
		{"unknown outcome, slow", chain{[]error{misskey.ErrOutcomeUnknown, context.DeadlineExceeded}}, http.StatusServiceUnavailable, "outcome_unknown", "or not"},
		{"no such name", chain{[]error{misskey.ErrUnavailable, &netguard.DialError{Kind: netguard.ErrNotFound}}}, http.StatusServiceUnavailable, "server_not_found", "no server"},
		{"internal address", chain{[]error{misskey.ErrUnavailable, &netguard.DialError{Kind: netguard.ErrAddressNotAllowed}}}, http.StatusServiceUnavailable, "server_not_public", "public"},
		{"unreachable", chain{[]error{misskey.ErrUnavailable, &netguard.DialError{Kind: netguard.ErrUnreachable}}}, http.StatusServiceUnavailable, "server_unavailable", "reached"},
		{"exempt no longer", fmt.Errorf("http://10.1.2.3: %w", netguard.ErrNotHTTPS), http.StatusServiceUnavailable, "server_not_possible", "HTTPS"},
		{"mikao slow", context.DeadlineExceeded, http.StatusServiceUnavailable, "busy", "mikao"},
		{"connected", service.ErrAlreadyConnected, http.StatusConflict, "already_connected", "already"},
		{"another account", service.ErrOtherAccount, http.StatusConflict, "other_account", "another account"},
		{"by an administrator", service.ErrDisabledByAdministrator, http.StatusForbidden, "disabled_by_administrator", "Only an administrator"},
		{"by the owner", service.ErrDisabled, http.StatusConflict, "connection_disabled", "Enable it"},
		{"invalid", service.ErrKeyInvalid, http.StatusConflict, "key_refused", "new one"},
		{"no approval", service.ErrNotApproved, http.StatusConflict, "not_approved", "begin again"},
		{"a key is left", &service.UnrevokedKeyError{Err: service.ErrAlreadyConnected, Cause: remote(misskey.ErrUnavailable)},
			http.StatusConflict, "already_connected", "may still be valid"},
		{"a key is left after bad input", &service.UnrevokedKeyError{Err: &service.InputError{Field: "key", Problem: "is odd"}, Cause: errors.New("x")},
			http.StatusUnprocessableEntity, "invalid", "The key is odd. The access token that was approved may still"},
	} {
		w := httptest.NewRecorder()
		writeError(w, httptest.NewRequest("POST", "/", nil), slog.New(slog.DiscardHandler), test.err)
		checkError(t, test.name, w, test.status, test.code)
		body := w.Body.String()
		if !strings.Contains(body, test.says) || strings.Contains(body, "stranger") || strings.Contains(body, "10.1.2.3") {
			t.Errorf("%s: got %s", test.name, body)
		}
		if (w.Header().Get("Retry-After") != "") != (test.status == http.StatusTooManyRequests) {
			t.Errorf("%s: Retry-After is %q", test.name, w.Header().Get("Retry-After"))
		}
	}
}

// The log explains what the answer leaves out.
func TestErrorsOfServersAreLogged(t *testing.T) {
	down := &misskey.Error{Endpoint: "i", Kind: misskey.ErrUnavailable, Detail: "details"}
	for name, test := range map[string]struct {
		err  error
		want bool
	}{
		"a server":           {down, true},
		"a key that is left": {&service.UnrevokedKeyError{Err: service.ErrAlreadyConnected, Cause: down}, true},
		"mikao's refusal":    {service.ErrAlreadyConnected, false},
		"the reader left":    {&misskey.Error{Endpoint: "i", Kind: context.Canceled}, false},
	} {
		var log bytes.Buffer
		writeError(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), slog.New(slog.NewTextHandler(&log, nil)), test.err)
		if got := strings.Contains(log.String(), "details"); got != test.want {
			t.Errorf("%s: logged %q", name, &log)
		}
	}
}
