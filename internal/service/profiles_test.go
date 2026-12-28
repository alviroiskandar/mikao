package service_test

import (
	"slices"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

// ref names a user of the fake server by id.
func ref(username string) service.UserRef { return service.UserRef{ID: "id" + username} }

func TestParseUserName(t *testing.T) {
	t.Parallel()
	const own = "misskey.example:3000"
	for text, want := range map[string]string{
		"bob":                      "bob",
		"@Bob":                     "Bob",
		"bob@Remote.Example":       "bob@remote.example",
		"@bob@remote.example:443":  "bob@remote.example",
		"bob@remote.example:8443":  "bob@remote.example:8443",
		"bob@MISSKEY.example:3000": "bob",
		"bob@bücher.example":       "bob@xn--bcher-kva.example",
		"b.o-b_@remote.example":    "b.o-b_@remote.example",
	} {
		name, err := service.ParseUserName(text, own)
		if err != nil || name.String() != want {
			t.Errorf("%s: got %q, %v", text, name, err)
		}
		if again, err := service.ParseUserName(name.String(), own); err != nil || again != name {
			t.Errorf("%s: %q becomes %q, %v", text, name, again, err)
		}
	}
	for _, text := range []string{
		"", "@", "@@", "bob@", "@@bob", "bo b", ".bob", "bob.", "..", "bob/x", "bob@a/b", "bob@a@b", "bob@a?b", "bob@1.2.3.4x..",
		"böb", strings.Repeat("a", 129), "bob@remote.example/", "bob@http://a", "bob\n",
	} {
		_, err := service.ParseUserName(text, own)
		wantInputError(t, text, err, "user", "")
	}
}

func TestReadProfile(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.SetEmojis(map[string]string{"cat": "https://media.example/cat", "dog": "https://media.example/dog", "fox": "https://media.example/fox"})
	f.server.AddUsers(
		misskeytest.FakeUser{Username: "Uma", More: map[string]any{
			"name": "Uma :cat:", "description": "I have a :dog:", "movedTo": "idvic",
			"fields": []map[string]string{{"name": "pet", "value": ":fox: :gone:"}},
		}},
		misskeytest.FakeUser{Username: "vic", Host: "remote.example", More: map[string]any{"name": "Vic"}},
	)
	read := func(name string) service.Profile {
		t.Helper()
		parsed, err := service.ParseUserName(name, c.Host)
		must(t, err)
		p, err := f.ReadProfile(t.Context(), actor, c.ID, parsed)
		must(t, err)
		return p
	}
	p := read("uma")
	if p.Name.String() != "Uma" || p.Self || p.SettingsURL != "" || len(p.User.Emojis) != 3 || p.User.Emojis["fox"] != "https://media.example/fox" ||
		p.User.URL != f.server.URL+"/@Uma" || p.MovedTo == nil || p.MovedTo.Name != "Vic" {
		t.Errorf("got %+v", p)
	}
	if calls := f.server.Calls(); !slices.Equal(calls, []string{"users/show", "users/show", "emojis"}) {
		t.Errorf("the server was asked %v", calls)
	}
	// Another spelling finds the same answer.
	if again := read("@UMA@" + c.Host); again.User.ID != p.User.ID || len(f.server.Calls()) != 0 {
		t.Errorf("got %+v", again)
	}
	if p := read("vic@remote.example"); p.Name.String() != "vic@remote.example" || p.User.URI == "" || p.User.URL != "" {
		t.Errorf("got %+v", p)
	}
	if p := read("ali"); !p.Self || p.SettingsURL != f.server.URL+"/settings/profile" || p.User.IsFollowing != nil {
		t.Errorf("got %+v", p)
	}

	// Without the new account, the profile still shows.
	f.server.AddUsers(misskeytest.FakeUser{Username: "tom", More: map[string]any{"movedTo": "idnobody"}},
		misskeytest.FakeUser{Username: "nobody", Missing: true})
	if p := read("tom"); p.MovedTo != nil || p.User.MovedTo == "" {
		t.Errorf("got %+v", p)
	}
}

func TestReadProfileFails(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.AddUsers(
		misskeytest.FakeUser{Username: "gone", Missing: true},
		misskeytest.FakeUser{Username: "far", Host: "remote.example", Missing: true},
		misskeytest.FakeUser{Username: "odd", More: map[string]any{"username": "../odd"}},
	)
	_, err := f.ReadProfile(t.Context(), actor, c.ID, service.UserName{Username: "gone"})
	wantError(t, "missing", err, misskey.ErrNotFound)
	_, err = f.ReadProfile(t.Context(), actor, c.ID, service.UserName{Username: "far", Host: "remote.example"})
	wantError(t, "of another server", err, service.ErrUserUnresolved)
	_, err = f.ReadProfile(t.Context(), actor, c.ID, service.UserName{Username: "odd"})
	wantError(t, "a strange name", err, misskey.ErrNotMisskey)
	_, err = f.ReadProfile(t.Context(), actor, c.ID, service.UserName{})
	wantInputError(t, "no name", err, "user", "")
	f.server.Calls()

	// Every operation is closed to others, and refuses strange input before
	// it asks the server.
	for name, call := range map[string]func(service.Actor, service.UserRef) error{
		"profile": func(actor service.Actor, _ service.UserRef) error {
			_, err := f.ReadProfile(t.Context(), actor, c.ID, service.UserName{Username: "uma"})
			return err
		},
		"notes": func(actor service.Actor, user service.UserRef) error {
			_, err := f.ReadUserNotes(t.Context(), actor, c.ID, user, true, service.NotesRequest{})
			return err
		},
		"followers": func(actor service.Actor, user service.UserRef) error {
			_, err := f.ReadFollows(t.Context(), actor, c.ID, user, service.ListFollowers, service.PageRequest{})
			return err
		},
		"requests": func(actor service.Actor, _ service.UserRef) error {
			_, err := f.ReadFollowRequests(t.Context(), actor, c.ID, service.PageRequest{})
			return err
		},
		"follow": func(actor service.Actor, user service.UserRef) error {
			_, err := f.Follow(t.Context(), actor, c.ID, user)
			return err
		},
		"unfollow": func(actor service.Actor, user service.UserRef) error {
			_, err := f.Unfollow(t.Context(), actor, c.ID, user)
			return err
		},
		"cancel": func(actor service.Actor, user service.UserRef) error {
			_, err := f.CancelFollowRequest(t.Context(), actor, c.ID, user)
			return err
		},
		"accept": func(actor service.Actor, user service.UserRef) error {
			return f.AcceptFollowRequest(t.Context(), actor, c.ID, user)
		},
		"reject": func(actor service.Actor, user service.UserRef) error {
			return f.RejectFollowRequest(t.Context(), actor, c.ID, user)
		},
	} {
		wantError(t, name, call(service.AsUser(bob.ID), ref("uma")), service.ErrNotFound)
		if name != "profile" && name != "requests" {
			wantInputError(t, name, call(actor, service.UserRef{ID: "../i"}), "user", "")
			wantInputError(t, name, call(actor, service.UserRef{}), "user", "")
		}
	}
	_, err = f.ReadUserNotes(t.Context(), actor, c.ID, ref("uma"), false, service.NotesRequest{Until: "a/b"})
	wantInputError(t, "until", err, "until", "")
	_, err = f.ReadFollows(t.Context(), actor, c.ID, ref("uma"), service.ListFollowers, service.PageRequest{After: "a/b"})
	wantInputError(t, "after", err, "after", "")
	_, err = f.ReadFollowRequests(t.Context(), actor, c.ID, service.PageRequest{Limit: 101})
	wantInputError(t, "limit", err, "limit", "")
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestReadUserNotes(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.AddNotes(
		misskeytest.FakeNote{ID: "n1", By: "uma", Text: "first"},
		misskeytest.FakeNote{ID: "n2", By: "vic", Text: "of somebody else"},
		misskeytest.FakeNote{ID: "n3", By: "uma", Text: "to others", ReplyID: "n2"},
		misskeytest.FakeNote{ID: "n4", By: "uma", Text: "second"},
		misskeytest.FakeNote{ID: "n5", By: "uma", Text: "to others", ReplyID: "n2"},
		misskeytest.FakeNote{ID: "n6", By: "uma", Text: "third"},
	)
	read := func(withReplies bool, r service.NotesRequest) service.NotePage {
		t.Helper()
		page, err := f.ReadUserNotes(t.Context(), service.AsUser(alice.ID), c.ID, ref("uma"), withReplies, r)
		must(t, err)
		return page
	}
	wantIDs(t, "without replies", noteIDs(read(false, service.NotesRequest{}).Notes), "n6", "n4", "n1")
	wantIDs(t, "with replies", noteIDs(read(true, service.NotesRequest{}).Notes), "n6", "n5", "n4", "n3", "n1")
	f.server.Calls()
	// Misskey has replies in this part, which count for where it ends.
	page := read(false, service.NotesRequest{Until: "n6", Limit: 2})
	wantIDs(t, "older", noteIDs(page.Notes), "n4")
	if page.Older != "n4" {
		t.Errorf("got %+v", page)
	}
	page = read(false, service.NotesRequest{Until: "n4", Limit: 1})
	if len(page.Notes) != 0 || page.Older != "n3" {
		t.Errorf("only replies: got %+v", page)
	}
	if calls := f.server.Calls(); len(calls) != 2 {
		t.Errorf("the server was asked %v", calls)
	}
	wantIDs(t, "newer", noteIDs(read(false, service.NotesRequest{Since: "n1"}).Notes), "n6", "n4")
}

func TestReadFollows(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.SetEmojis(map[string]string{"cat": "https://media.example/cat"})
	f.server.AddUsers(misskeytest.FakeUser{Username: "bo", More: map[string]any{"name": ":cat:"}})
	for _, from := range []string{"ali", "bo", "cy"} {
		f.server.AddFollow(from, "uma")
	}
	f.server.AddFollow("uma", "vic")
	read := func(list service.FollowList, r service.PageRequest) (service.Page[misskey.UserDetail], error) {
		return f.ReadFollows(t.Context(), service.AsUser(alice.ID), c.ID, ref("uma"), list, r)
	}
	names := func(page service.Page[misskey.UserDetail], err error) []string {
		t.Helper()
		must(t, err)
		list := []string{}
		for _, u := range page.Items {
			list = append(list, u.Username)
		}
		return list
	}
	first, err := read(service.ListFollowers, service.PageRequest{Limit: 2})
	wantIDs(t, "followers", names(first, err), "cy", "bo")
	if first.Items[1].Emojis["cat"] == "" || first.Next == "" {
		t.Errorf("got %+v", first)
	}
	last, err := read(service.ListFollowers, service.PageRequest{Limit: 2, After: first.Next})
	wantIDs(t, "more followers", names(last, err), "ali")
	if last.Next != "" {
		t.Errorf("it continues at %q", last.Next)
	}
	wantIDs(t, "following", names(read(service.ListFollowing, service.PageRequest{})), "vic")

	f.server.AddUsers(misskeytest.FakeUser{Username: "uma", More: map[string]any{"followersVisibility": "private"}})
	_, err = read(service.ListFollowers, service.PageRequest{})
	wantError(t, "hidden", err, service.ErrListHidden)
	wantIDs(t, "not hidden", names(read(service.ListFollowing, service.PageRequest{})), "vic")
}
