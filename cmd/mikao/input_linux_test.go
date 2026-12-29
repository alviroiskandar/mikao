package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskeytest"
)

// typist sits at a terminal on which a command runs. The terminal shows
// the messages of the command and what it echoes; standard output goes
// elsewhere.
type typist struct {
	t      *testing.T
	tty    *os.File // the command's end
	keys   *os.File // the typist's end
	mu     sync.Mutex
	screen strings.Builder
	out    bytes.Buffer
	cancel context.CancelFunc
	code   chan int
}

func startOnTerminal(t *testing.T, args ...string) *typist {
	t.Helper()
	keys, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fd := int(keys.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	u := &typist{t: t, tty: tty, keys: keys, cancel: cancel, code: make(chan int, 1)}
	shown := make(chan struct{})
	go func() {
		defer close(shown)
		buffer := make([]byte, 1024)
		for {
			n, err := keys.Read(buffer) // It fails once tty is closed.
			u.mu.Lock()
			u.screen.Write(buffer[:n])
			u.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		_, _ = io.WriteString(keys, "\n") // Ends a read that was given up.
		_ = tty.Close()
		<-shown
		_ = keys.Close()
	})
	go func() { u.code <- run(ctx, args, tty, &u.out, tty) }()
	return u
}

func (u *typist) seen() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.screen.String()
}

func (u *typist) echoes() bool {
	u.t.Helper()
	state, err := unix.IoctlGetTermios(int(u.tty.Fd()), unix.TCGETS)
	if err != nil {
		u.t.Fatal(err)
	}
	return state.Lflag&unix.ECHO != 0
}

// waitFor waits until the screen shows the text and the terminal echoes,
// or does not.
func (u *typist) waitFor(text string, echo bool) {
	u.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(u.seen(), text) || u.echoes() != echo {
		if time.Now().After(deadline) {
			u.t.Fatalf("no %q with echo %t on the screen:\n%s", text, echo, u.seen())
		}
		time.Sleep(time.Millisecond)
	}
}

func (u *typist) enter(text string) {
	u.t.Helper()
	if _, err := io.WriteString(u.keys, text); err != nil {
		u.t.Fatal(err)
	}
}

// wait waits for the command and checks that the terminal echoes again.
func (u *typist) wait(code int) {
	u.t.Helper()
	select {
	case got := <-u.code:
		if got != code {
			u.t.Errorf("exit code %d, want %d; the screen:\n%s", got, code, u.seen())
		}
	case <-time.After(30 * time.Second):
		u.t.Fatalf("the command did not end; the screen:\n%s", u.seen())
	}
	if !u.echoes() {
		u.t.Error("the terminal does not echo any more")
	}
}

func TestPasswordFromTerminal(t *testing.T) {
	c := newCLI(t)
	for name, test := range map[string]struct {
		repeated string
		code     int
	}{
		"same":  {goodPassword, exitOK},
		"other": {goodPassword + "!", exitUsage},
	} {
		u := startOnTerminal(t, "user", "create", name)
		u.waitFor("New password for "+name+": ", false)
		u.enter(goodPassword + "\n")
		u.waitFor("Repeat it: ", false)
		u.enter(test.repeated + "\n")
		u.wait(test.code)
		if strings.Contains(u.seen()+u.out.String(), goodPassword) {
			t.Errorf("%s: the password shows", name)
		}
		if got := c.login(name, goodPassword); got != (test.code == exitOK) {
			t.Errorf("%s: login gives %t", name, got)
		}
	}
}

// Ctrl-C only ends the context, whatever waits for input.
func TestInterruptedAtTheTerminal(t *testing.T) {
	c := newCLI(t)
	c.add("alice", authz.User)

	u := startOnTerminal(t, "user", "reset-password", "alice")
	u.waitFor("New password for alice: ", false)
	u.cancel()
	u.wait(exitInterrupted)

	u = startOnTerminal(t, "user", "delete", "alice")
	u.waitFor("[y/N] ", true)
	u.cancel()
	u.wait(exitInterrupted)

	if !c.login("alice", goodPassword) {
		t.Error("alice was changed")
	}
}

func TestDeleteAsksOnTheTerminal(t *testing.T) {
	c := newCLI(t)
	alice := c.add("alice", authz.User)
	const ctrlD = "\x04"
	for _, test := range []struct {
		answer string
		code   int
	}{{ctrlD, exitRefused}, {"\n", exitRefused}, {"n\n", exitRefused}, {"yess\n", exitRefused}, {"Yes\n", exitOK}} {
		u := startOnTerminal(t, "user", "delete", "ALICE")
		u.waitFor("Delete alice (role user, id "+alice.ID.String()+") for good? [y/N] ", true)
		u.enter(test.answer)
		u.wait(test.code)
		if got, want := u.out.String() == "deleted alice\n", test.code == exitOK; got != want {
			t.Errorf("%q: printed %q", test.answer, u.out.String())
		}
		if got := c.login("alice", goodPassword); got == (test.code == exitOK) {
			t.Errorf("%q: login gives %t", test.answer, got)
		}
	}
}

// Some servers delete more than the note itself.
func TestDeletingANoteWarns(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	id := c.server.AddNotes(misskeytest.FakeNote{By: "ali", Text: "mine"})[0]
	u := startOnTerminal(t, "note", "delete", id, "--account", connection.Account)
	u.waitFor("replies and quotes by others may be deleted with it. Delete the note "+id+" (\"mine\") of "+connection.Account+" for good? [y/N] ", true)
	u.enter("n\n")
	u.wait(exitRefused)
	c.run(exitOK, "", "note", "show", id, "--account", connection.Account)
}

// The question names every note that goes, each on a line of its own.
func TestDeletingEverywhereAsks(t *testing.T) {
	c := newAccountCLI(t)
	ali, _ := c.connect("alice", c.server, "ali")
	cat, _ := c.connect("alice", c.other, "cat")
	out, _ := c.run(exitOK, "", "crosspost", "post", "mine", "--account", ali.Account, "--account", cat.Account, "--json")
	results := decode[api.CrossPostResults](t, out).Results
	one, two := results[0].NoteID, results[1].NoteID
	u := startOnTerminal(t, "note", "delete", one, "--account", ali.Account, "--everywhere")
	u.waitFor("Delete 2 notes for good? [y/N] ", true)
	for _, line := range []string{ali.Account + ": " + one + " (\"mine\")", cat.Account + ": " + two + " (\"mine\")"} {
		if !strings.Contains(u.seen(), line) {
			t.Errorf("%q is not in %q", line, u.seen())
		}
	}
	if strings.Contains(u.seen(), `\u`) {
		t.Errorf("escaped: %q", u.seen())
	}
	u.enter("n\n")
	u.wait(exitRefused)
	c.run(exitOK, "", "note", "show", one, "--account", ali.Account)
	c.run(exitOK, "", "note", "show", two, "--account", cat.Account)
}

// Before a connection is removed, one learns that its key stays valid.
func TestRemovingAsksOnTheTerminal(t *testing.T) {
	c := newAccountCLI(t)
	connection, key := c.connect("alice", c.server, "ali")
	for _, stay := range []bool{true, false} {
		c.server.SetKeysStay(stay)
		u := startOnTerminal(t, "account", "remove", connection.Account)
		u.waitFor("[y/N] ", true)
		if got := strings.Contains(u.seen(), "does not let mikao revoke"); got != stay {
			t.Errorf("the screen shows\n%s", u.seen())
		}
		u.enter("n\n")
		u.wait(exitRefused)
	}
	if !c.server.Works(key) {
		t.Error("the key was revoked")
	}
}
