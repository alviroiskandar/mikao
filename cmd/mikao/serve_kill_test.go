package main

import (
	"bufio"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/service"
)

// TestServeForKill is no test: it is the server that TestKilledServer kills.
func TestServeForKill(t *testing.T) {
	if os.Getenv("MIKAO_TEST_SERVE") == "" {
		t.Skip("only for TestKilledServer")
	}
	os.Exit(run(t.Context(), []string{"serve"}, strings.NewReader(""), os.Stdout, os.Stderr))
}

// startServe runs "mikao serve" in a process of its own until it listens.
func startServe(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestServeForKill$")
	cmd.Env = append(os.Environ(), "MIKAO_TEST_SERVE=1", "MIKAO_LISTEN=127.0.0.1:0")
	logged, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for lines := bufio.NewScanner(logged); lines.Scan(); {
		if strings.Contains(lines.Text(), `"msg":"listening"`) {
			return cmd
		}
	}
	t.Fatal("the server ended before it listened")
	return nil
}

// Whether the server had taken the note when mikao was killed, nobody knows.
// Another mikao does not send it again.
func TestKilledServer(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	account := []string{"--account", connection.Account, "--json"}
	run := func(args ...string) api.ScheduledPost {
		t.Helper()
		out, _ := c.run(exitOK, "", append(append([]string{"schedule"}, args...), account...)...)
		return decode[api.ScheduledPost](t, out)
	}
	made := run("post", "once", "--at", time.Now().UTC().Format("2006-01-02T15:04Z"))

	inside, release := make(chan struct{}), make(chan struct{})
	c.server.Before("notes/create", func() { close(inside); <-release })
	first := startServe(t)
	select {
	case <-inside:
	case <-time.After(20 * time.Second):
		t.Fatal("the post was not sent")
	}
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = first.Wait()
	close(release)
	if got := run("show", made.ID); got.State != service.ScheduledSending {
		t.Errorf("right after that it is %s", got.State)
	}

	if _, err := c.pool.Exec(t.Context(), "UPDATE scheduled_posts SET claimed_at = now() - interval '121 seconds'"); err != nil {
		t.Fatal(err)
	}
	// No server has to run for this.
	if got := run("show", made.ID); got.State != service.ScheduledUnknown || got.Problem == nil {
		t.Errorf("later it is %+v", got)
	}
	marker := run("post", "marker", "--at", time.Now().UTC().Format("2006-01-02T15:04Z"))
	startServe(t)
	for end := time.Now().Add(20 * time.Second); run("show", marker.ID).State != service.ScheduledPosted; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the second server posts nothing")
		}
	}
	if got := run("show", made.ID); got.State != service.ScheduledUnknown || got.Post == nil {
		t.Errorf("with another server it is %+v", got)
	}
	var texts []string
	for _, p := range c.server.Posts() {
		texts = append(texts, p.Text)
	}
	if want := []string{"once", "marker"}; !reflect.DeepEqual(texts, want) {
		t.Errorf("posted were %q", texts)
	}
}
