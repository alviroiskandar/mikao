package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

// output can be read while a command writes it.
type output struct {
	mu   sync.Mutex
	text strings.Builder
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

// following is a command with --follow that runs.
type following struct {
	t           *testing.T
	out, errOut output
	interrupt   context.CancelFunc
	code        chan int
}

func (c *accountCLI) follow(args ...string) *following {
	c.t.Helper()
	f := c.begin(args...)
	c.wait("the stream", func() bool {
		_, channels := c.server.Watched()
		return len(channels) > 0
	})
	return f
}

// begin runs a command with --follow.
func (c *cli) begin(args ...string) *following {
	ctx, interrupt := context.WithTimeout(c.t.Context(), time.Minute)
	f := &following{t: c.t, interrupt: interrupt, code: make(chan int, 1)}
	c.t.Cleanup(interrupt)
	go func() { f.code <- run(ctx, append(args, "--follow"), strings.NewReader(""), &f.out, &f.errOut) }()
	return f
}

// ready waits until so many commands know what was there before them, which
// they do not tell. They look twice: at first, and once their stream is live.
func (c *accountCLI) ready(endpoint string, commands int) {
	c.t.Helper()
	looked := 0
	c.wait("the first looks", func() bool {
		for _, call := range c.server.Calls() {
			if call == endpoint {
				looked++
			}
		}
		return looked >= 2*commands
	})
}

func (c *cli) wait(what string, done func() bool) {
	c.t.Helper()
	for end := time.Now().Add(30 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			c.t.Fatalf("waited in vain: %s", what)
		}
	}
}

func (f *following) wantEnd(code int) {
	f.t.Helper()
	select {
	case got := <-f.code:
		if got != code {
			f.t.Errorf("exit code %d, want %d\n%s", got, code, f.errOut.String())
		}
	case <-time.After(30 * time.Second):
		f.t.Fatal("it does not end")
	}
}

func TestFollowTimelineCommand(t *testing.T) {
	c := newAccountCLI(t)
	connection, key := c.connect("alice", c.server, "ali")
	c.server.SetStreaming(true)
	c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "old"})
	account := connection.Account
	people := c.follow("timeline", "home", "--account", account)
	programs := c.follow("timeline", "home", "--account", account, "--json")
	c.ready("notes/timeline", 2)

	ids := c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "one\n<\x1b>"}, misskeytest.FakeNote{By: "uma", Text: "two"})
	c.wait("the notes", func() bool {
		return strings.Contains(people.out.String(), ids[1]) && strings.Contains(programs.out.String(), ids[1])
	})
	c.server.EndStreams(0)
	ids = append(ids, c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "three"})...)
	c.wait("what came in the gap", func() bool {
		return strings.Contains(people.out.String(), "three") && strings.Contains(programs.out.String(), "three")
	})
	for _, f := range []*following{people, programs} {
		f.interrupt()
		f.wantEnd(exitOK)
		if text := f.out.String() + f.errOut.String(); strings.Contains(text, key) || strings.Contains(text, "mikao: ") {
			t.Errorf("got\n%s", text)
		}
	}
	lines := strings.Split(strings.TrimSpace(programs.out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %q", lines)
	}
	for i, line := range lines {
		if note := decode[api.Note](t, line); note.ID != ids[i] {
			t.Errorf("line %d: got %+v", i, note)
		}
	}
	if !strings.Contains(lines[0], `one\n<\u001b>`) {
		t.Errorf("got %s", lines[0])
	}
	text := people.out.String()
	if strings.Contains(text, "old") || strings.Count(text, "\n\nThe uma") != 2 || !strings.Contains(text, `    <\u001b>`) {
		t.Errorf("got\n%s", text)
	}
	if !strings.Contains(people.errOut.String(), "Waiting for new notes") || !strings.Contains(people.errOut.String(), "will be tried again") {
		t.Errorf("got the messages\n%s", people.errOut.String())
	}

	// One entry for each command.
	out, _ := c.run(exitOK, "", "audit", "list", "--json")
	read := 0
	for _, entry := range decode[api.Page[api.AuditEntry]](t, out).Items {
		if entry.Action == service.ActionConnectionReadTimeline {
			read++
		}
	}
	if read != 2 {
		t.Errorf("%d entries in the audit log", read)
	}
}

func TestFollowNotificationsCommand(t *testing.T) {
	c := newAccountCLI(t)
	// The other command says through it that it has disabled the account.
	t.Setenv("MIKAO_REDIS_URL", redistest.URL(t))
	connection, _ := c.connect("alice", c.server, "ali")
	c.server.SetStreaming(true)
	f := c.follow("notifications", "--account", connection.Account, "--json")
	c.ready("i/notifications", 1)
	id := c.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "follow", By: "uma"})[0]
	c.wait("the notification", func() bool { return strings.HasSuffix(f.out.String(), "}\n") })
	if n := decode[api.Notification](t, f.out.String()); n.ID != id || c.server.Unread("ali") != 1 {
		t.Errorf("got %+v", n)
	}
	c.run(exitOK, "", "account", "disable", connection.Account)
	f.wantEnd(exitRefused)
	if text := f.errOut.String(); !strings.Contains(text, "disabled") {
		t.Errorf("got %q", text)
	}
}

func TestFollowRefusesPages(t *testing.T) {
	c := newAccountCLI(t)
	for _, option := range []string{"--after=n1", "--limit=3"} {
		c.run(exitUsage, "", "timeline", "home", "--account", "a@b", "--follow", option)
		c.run(exitUsage, "", "notifications", "--account", "a@b", "--follow", option)
	}
}
