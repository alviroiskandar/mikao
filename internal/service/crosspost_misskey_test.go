//go:build misskey

package service_test

import (
	"path/filepath"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// One user has an account on each of the real servers, and two on the first.
func TestMisskeyCrossPost(t *testing.T) {
	instances := misskeytest.Instances(t)
	var hosts []string
	for _, in := range instances {
		hosts = append(hosts, strings.TrimPrefix(in.URL, "http://"))
	}
	guard, err := netguard.New(strings.Join(hosts, ","))
	must(t, err)
	f := &connected{fixture: newFixture(t), guard: guard, keyFile: filepath.Join(t.TempDir(), "mikao.key")}
	_, err = secret.CreateFile(f.keyFile)
	must(t, err)
	f.restart(guard, f.keyFile)
	owner := f.add("alice", authz.User)
	actor := service.AsUser(owner.ID)
	connect := func(in *misskeytest.Instance) service.Connection {
		t.Helper()
		c, err := f.Connect(t.Context(), actor, owner.ID, in.URL, config.NewSecret(in.NewAccount(t).Token))
		must(t, err)
		return c
	}
	accounts := []service.Connection{connect(instances[0])}
	for _, in := range instances {
		accounts = append(accounts, connect(in))
	}
	// What each account has posted, as its server tells it.
	posted := func(c service.Connection) (texts []string) {
		t.Helper()
		page, err := f.ReadUserNotes(t.Context(), actor, c.ID, service.UserRef{ID: c.RemoteID}, false, service.NotesRequest{})
		must(t, err)
		for _, n := range page.Notes {
			texts = append(texts, *n.Text+" "+string(n.Visibility))
		}
		return texts
	}

	p := cross(service.Post{Text: "from all", Visibility: "home"}, accounts...)
	own := "in other words"
	p.Targets[1].Text = &own
	for range 2 {
		results, err := f.CrossPost(t.Context(), actor, p)
		must(t, err)
		if !service.AllCross(results, service.CrossPosted) {
			t.Fatalf("got %+v", results)
		}
	}
	for i, c := range accounts {
		want := "from all home"
		if i == 1 {
			want = own + " home"
		}
		if got := posted(c); len(got) != 1 || got[0] != want {
			t.Errorf("%s has posted %q, want %q once", c.Address(), got, want)
		}
	}

	// Later, by two schedulers.
	later := &crossing{planned: &planned{f, owner, actor, accounts[0], ""}}
	posts := later.plan(cross(public("later"), accounts...))
	for _, one := range posts {
		later.moveTo(one, 0)
	}
	runScheduler(t, later.another())
	runScheduler(t, later.another())
	for i, one := range posts {
		later.wait("a post", one, service.ScheduledPosted)
		if got := posted(accounts[i]); len(got) != 2 || got[0] != "later public" {
			t.Errorf("%s has posted %q", accounts[i].Address(), got)
		}
	}
}
