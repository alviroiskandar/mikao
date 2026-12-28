package misskey

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckPermissions(t *testing.T) {
	t.Parallel()
	var limited atomic.Int32
	client, count := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		endpoint := strings.TrimPrefix(r.URL.Path, "/api/")
		switch endpoint {
		case "i":
			answer(200, userJSON)(w, r)
		case "following/requests/list":
			answer(403, misskeyError("PERMISSION_DENIED"))(w, r)
		case "i/notifications-grouped":
			if !strings.Contains(string(body), `"markAsRead":false`) {
				t.Errorf("could mark notifications as read: %s", body)
			}
			answer(400, misskeyError("INVALID_PARAM"))(w, r)
		case "notes/delete": // limited at first
			if limited.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				answer(429, misskeyError("RATE_LIMIT_EXCEEDED"))(w, r)
				return
			}
			answer(400, misskeyError("INVALID_PARAM"))(w, r)
		case "notifications/create": // limited for long
			w.Header().Set("Retry-After", "60")
			answer(429, misskeyError("RATE_LIMIT_EXCEEDED"))(w, r)
		case "notes/reactions/create", "notes/polls/vote":
			answer(403, misskeyError("YOUR_ACCOUNT_MOVED"))(w, r)
		case "drive/files/delete", "following/requests/accept":
			answer(400, misskeyError("INVALID_PARAM"))(w, r)
		default:
			t.Errorf("called %s", endpoint)
		}
	})
	k, err := client.CheckPermissions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		got, want []Permission
	}{
		{"granted", k.Granted, []Permission{"read:account", "read:notifications", "write:drive", "write:following", "write:notes"}},
		{"missing", k.Missing, []Permission{"read:following"}},
		{"unknown", k.Unknown, []Permission{"write:notifications", "write:reactions", "write:votes"}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.want)
		}
	}
	if n := count.Load(); n != 10 {
		t.Errorf("got %d requests, want 10", n)
	}
}

func TestCheckPermissionsFailsWithTheKey(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]error{
		"AUTHENTICATION_FAILED":  ErrKeyRefused,
		"YOUR_ACCOUNT_SUSPENDED": ErrAccountSuspended,
		"INTERNAL_ERROR":         ErrUnavailable,
	} {
		client, _ := fakeServer(t, answer(400, misskeyError(code)))
		_, err := client.CheckPermissions(t.Context())
		checkError(t, err, want)
	}
}

// A server that always limits must not keep the caller waiting.
func TestCheckPermissionsGivesUpWaiting(t *testing.T) {
	t.Parallel()
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		answer(429, "")(w, r)
	})
	start := time.Now()
	k, err := client.CheckPermissions(t.Context())
	if err != nil || len(k.Unknown) != len(Permissions) {
		t.Errorf("got %+v, %v", k, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

// An error without the server in it would look like one of mikao.
func TestCheckPermissionsRunsOutOfTime(t *testing.T) {
	client, _ := fakeServer(t, func(_ http.ResponseWriter, r *http.Request) {
		// Only then the server notices that the client is gone.
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := client.CheckPermissions(ctx)
	var e *Error
	if !errors.As(err, &e) || !errors.Is(e.Kind, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

func TestEveryPermissionHasAProbe(t *testing.T) {
	for _, p := range Permissions {
		if probes[p].endpoint == "" {
			t.Errorf("no probe for %s", p)
		}
	}
	if len(probes) != len(Permissions) {
		t.Errorf("got %d probes for %d permissions", len(probes), len(Permissions))
	}
}
