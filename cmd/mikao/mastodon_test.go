package main

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/service"
)

// notes is what a command prints while it runs.
type notes struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (n *notes) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text.Write(p)
}

func (n *notes) String() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text.String()
}

var pageLine = regexp.MustCompile(`(?m)^  (http\S+)$`)

// approving runs a command that shows a page on which to approve mikao, and
// answers it with the code that approve gets there.
func approving(t *testing.T, code int, approve func(page string) string, args ...string) (out, errOut string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	in, typed := io.Pipe()
	var o, e notes
	done := make(chan int, 1)
	go func() { done <- run(ctx, args, in, &o, &e) }()
	for {
		if page := pageLine.FindStringSubmatch(e.String()); page != nil {
			_, _ = io.WriteString(typed, approve(page[1])+"\n")
			_ = typed.Close()
			break
		}
		select {
		case got := <-done:
			t.Fatalf("%q: ended with %d before it showed a page: %s", args, got, e.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if got := <-done; got != code {
		t.Fatalf("%q: exit code %d, want %d\n%s%s", args, got, code, o.String(), e.String())
	}
	return o.String(), e.String()
}

func allowMastodon(t *testing.T) {
	t.Helper()
	before := moreOptions
	moreOptions = []service.Option{service.WithMastodon()}
	t.Cleanup(func() { moreOptions = before })
}

func TestAccountOnMastodon(t *testing.T) {
	c := newCLI(t)
	server := mastodontest.NewFake(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", server.Host)
	c.add("alice", authz.User)
	var seen strings.Builder
	look := func(when string) {
		t.Helper()
		text := seen.String() + c.dump()
		if len(server.Secrets()) < 4 {
			t.Errorf("%s, there are only %d secrets", when, len(server.Secrets()))
		}
		for _, one := range server.Secrets() {
			for _, form := range forms(one) {
				if strings.Contains(text, form) {
					t.Errorf("%s, %s shows as %s in:\n%s", when, one, form, text)
				}
			}
		}
	}
	approve := func(page string) string { return server.Approve(t, "ali", page).Get("code") }

	if moreOptions == nil {
		// Nothing but another build of mikao allows it.
		_, errOut := c.run(exitFailure, "", "account", "add", server.URL, "--owner", "alice")
		if calls := server.Calls(); len(calls) != 1 || calls[0] != "/api/meta" {
			t.Errorf("the server was asked %v: %s", calls, errOut)
		}
	}

	allowMastodon(t)
	out, errOut := approving(t, exitOK, approve, "account", "add", server.URL, "--owner", "alice", "--json")
	seen.WriteString(out + errOut)
	made := decode[api.Connection](t, out)
	if made.Account != "ali@"+server.Host || made.Software != service.SoftwareMastodon || made.Owner.Name != "alice" {
		t.Errorf("got %+v", made)
	}
	look("connected")
	out, errOut = approving(t, exitRefused, func(string) string { return "wrong" }, "account", "add", server.URL, "--owner", "alice")
	seen.WriteString(out + errOut)
	out, errOut = approving(t, exitRefused, approve, "account", "add", server.URL, "--owner", "alice")
	seen.WriteString(out + errOut)
	if len(server.Tokens()) != 1 {
		t.Errorf("valid are %v", server.Tokens())
	}

	server.Revoke(server.Tokens()[0])
	out, errOut = approving(t, exitOK, approve, "account", "set-key", made.Account, "--json")
	seen.WriteString(out + errOut)
	if got := decode[accountOutput](t, out); got.State != service.StateActive || !*got.OldKeyRevoked {
		t.Errorf("got %+v", got)
	}
	run := func(code int, args ...string) string {
		t.Helper()
		out, errOut := c.run(code, "", args...)
		seen.WriteString(out + errOut)
		return out
	}
	run(exitOK, "account", "check", made.Account)
	run(exitOK, "key", "add")
	if out := run(exitOK, "key", "rotate"); !regexp.MustCompile(`current +1 +0 +1\n`).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	run(exitOK, "audit", "list", "--json")
	look("rotated")
	server.Fail("/oauth/revoke", 500)
	if out := run(exitOK, "account", "remove", made.Account, "--yes", "--json"); *decode[accountOutput](t, out).KeyRevoked {
		t.Errorf("got %s", out)
	}
	if !strings.Contains(seen.String(), "the settings of the server") {
		t.Error("nobody is told where to revoke the token")
	}
	look("removed")
}
