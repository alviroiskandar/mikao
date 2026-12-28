package service_test

import (
	"net/http"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func TestSearchability(t *testing.T) {
	t.Parallel()
	const has = "searchableBy"
	for name, test := range map[string]struct {
		server  func(*misskeytest.Fake)
		setting string
		want    string
	}{
		"no such thing":       {func(*misskeytest.Fake) {}, "public", ""},
		"chosen":              {func(f *misskeytest.Fake) { f.SetTaking(has) }, "public", "public"},
		"chosen for some":     {func(f *misskeytest.Fake) { f.SetTaking(has) }, "reactedOnly", "reactedOnly"},
		"not chosen":          {func(f *misskeytest.Fake) { f.SetTaking(has) }, "", "private"},
		"chosen as something": {func(f *misskeytest.Fake) { f.SetTaking(has) }, "all", "private"},
		"setting not told": {func(f *misskeytest.Fake) {
			f.SetTaking(has)
			f.Fail("i", misskeytest.FakeFailure{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR"})
		}, "public", "private"},
		"does not say": {func(f *misskeytest.Fake) { f.SetUntold(true) }, "public", "private"},
		"no answer": {func(f *misskeytest.Fake) {
			f.Fail("endpoint", misskeytest.FakeFailure{Status: http.StatusBadGateway})
		}, "public", "private"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newConnected(t)
			alice := f.add("alice", authz.User)
			actor := service.AsUser(alice.ID)
			c, token := f.connect(alice, f.server, "ali")
			f.server.Set(token, misskeytest.FakeKey{ID: "idali", Username: "ali", Permissions: misskeytest.Permissions, SearchableBy: test.setting})
			test.server(f.server)
			// The narrowest visibility has it as well.
			direct := public("x")
			direct.Visibility = misskey.VisibilitySpecified
			posted, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), public("x"))
			must(t, err)
			_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), direct)
			must(t, err)
			_, err = f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), posted.ID, "")
			must(t, err)
			for _, post := range f.server.Posts() {
				if post.SearchableBy != test.want {
					t.Errorf("got %q in %+v, want %q", post.SearchableBy, post, test.want)
				}
			}
		})
	}
}
