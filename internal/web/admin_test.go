package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	apitypes "mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/service"
)

const adminUsers = "/api/v1/admin/users"

// decoded returns a successful answer.
func decoded[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != status ||
		w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("got %d %s with %v, want %d", w.Code, w.Body, w.Header(), status)
	}
	return result
}

// Every operation for every role, on every kind of user. The permissions
// themselves are tested with the service; this is about the answers.
func TestAdministrationRefusals(t *testing.T) {
	const ok, denied, hidden = "ok", "403 not_allowed", "404 not_found"
	type row [6]string // on oneself, a user, an admin, a superadmin, nobody, no id
	var (
		onlySelf  = row{ok, hidden, hidden, hidden, hidden, hidden}
		nobody    = row{denied, hidden, hidden, hidden, hidden, hidden}
		users     = row{denied, ok, hidden, hidden, hidden, hidden}
		anybody   = row{ok, ok, ok, ok, hidden, hidden}
		allOthers = row{denied, ok, ok, ok, hidden, hidden}
	)
	// In the order of operations.
	operations := []struct{ method, path, body string }{
		{"GET", "", ""},
		{"PUT", "/name", object("name", "renamed")},
		{"PUT", "/role", object("role", "admin")},
		{"POST", "/enable", ""},
		{"POST", "/disable", ""},
		{"POST", "/reset-password", ""},
		{"POST", "/disable-totp", ""},
		{"DELETE", "", ""},
	}
	for role, want := range map[authz.Role][]row{
		authz.User:       {onlySelf, nobody, nobody, nobody, nobody, nobody, nobody, nobody},
		authz.Admin:      {{ok, ok, hidden, hidden, hidden, hidden}, users, {denied, denied, hidden, hidden, hidden, hidden}, users, users, users, users, users},
		authz.Superadmin: {anybody, anybody, anybody, anybody, anybody, allOthers, allOthers, anybody},
	} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			s := newSite(t, nil)
			s.add("root", authz.Superadmin) // So that nobody else is the last one.
			remove := func(id uuid.UUID) {
				_, err := s.service.DeleteUser(t.Context(), service.AsCommandLine("test"), id)
				if err != nil && fmt.Sprint(err) != "not found" {
					t.Fatal(err)
				}
			}
			for i, operation := range operations {
				for column, want := range want[i] {
					actor := s.add("actor", role)
					b := s.browser().loginAs("actor")
					id, created := actor.ID.String(), actor
					switch column {
					case 1, 2, 3:
						created = s.add("subject", authz.Roles[column-1])
						id = created.ID.String()
					case 4:
						id = uuid.New().String()
					case 5:
						id = "x"
					}
					w := b.send(operation.method, adminUsers+"/"+id+operation.path, operation.body)
					got := ok
					if w.Code >= 300 {
						var body errorAnswer
						if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
							t.Error(err)
						}
						got = fmt.Sprint(w.Code, " ", body.Error.Code)
					}
					if got != want {
						t.Errorf("%s %s, column %d: got %s, want %s", operation.method, operation.path, column, got, want)
					}
					remove(actor.ID)
					remove(created.ID)
				}
			}
		})
	}
}

func TestAdministrationLists(t *testing.T) {
	s := newSite(t, nil)
	for _, role := range []authz.Role{authz.Admin, authz.Superadmin} {
		s.add(string(role), role)
	}
	user, admin, superadmin := s.browser().login(), s.browser().loginAs("admin"), s.browser().loginAs("superadmin")
	for path, b := range map[string]*browser{adminUsers: user, "/api/v1/admin/audit": user, "/api/v1/admin/audit?after=": admin} {
		checkError(t, path, b.send("GET", path, ""), http.StatusForbidden, "not_allowed")
	}

	names := func(b *browser, query string) (names string, next *string) {
		t.Helper()
		page := decoded[apitypes.Page[apitypes.User]](t, b.send("GET", adminUsers+query, ""), http.StatusOK)
		for _, user := range page.Items {
			names += user.Name + " "
		}
		return names, page.Next
	}
	if got, next := names(admin, ""); got != "alice " || next != nil {
		t.Errorf("an admin sees %q, %v", got, next)
	}
	got, next := names(superadmin, "?limit=2")
	if got != "admin alice " || next == nil || *next != "alice" {
		t.Fatalf("first page: %q, %v", got, next)
	}
	if got, next := names(superadmin, "?limit=2&after="+*next); got != "superadmin " || next != nil {
		t.Errorf("last page: %q, %v", got, next)
	}

	log := decoded[apitypes.Page[apitypes.AuditEntry]](t, superadmin.send("GET", "/api/v1/admin/audit?limit=1", ""), http.StatusOK)
	if len(log.Items) != 1 || log.Items[0].Action != service.ActionUserLogin || log.Items[0].Subject.Name != "superadmin" || log.Next == nil {
		t.Errorf("got %+v", log)
	}

	for _, path := range []string{adminUsers, "/api/v1/admin/audit"} {
		for query, field := range map[string]string{"limit=x": "limit", "limit=-1": "limit", "limit=201": "limit", "after=%00": "after"} {
			w := superadmin.send("GET", path+"?"+query, "")
			checkError(t, path+query, w, http.StatusUnprocessableEntity, "invalid")
			contains(t, w.Body.String(), `"field":"`+field+`"`)
		}
	}
}

func TestCreateUser(t *testing.T) {
	s := newSite(t, nil)
	s.add("admin", authz.Admin)
	s.add("superadmin", authz.Superadmin)
	user, admin, superadmin := s.browser().login(), s.browser().loginAs("admin"), s.browser().loginAs("superadmin")
	create := func(b *browser, name, role string) *httptest.ResponseRecorder {
		return b.send("POST", adminUsers, object("name", name, "role", role))
	}
	for _, role := range []string{"user", "admin", "superadmin"} {
		checkError(t, "user creates "+role, create(user, "new", role), http.StatusForbidden, "not_allowed")
		if role != "user" {
			checkError(t, "admin creates "+role, create(admin, "new", role), http.StatusForbidden, "not_allowed")
		}
		created := decoded[apitypes.UserWithPassword](t, create(superadmin, "new-"+role, role), http.StatusCreated)
		if created.Name != "new-"+role || string(created.Role) != role || created.Disabled {
			t.Errorf("got %+v", created.User)
		}
	}
	created := decoded[apitypes.UserWithPassword](t, create(admin, "bob", "user"), http.StatusCreated)
	if w := s.browser().tryLogin("bob", created.Password); w.Code != http.StatusNoContent {
		t.Errorf("the password does not work: %d %s", w.Code, w.Body)
	}
	checkError(t, "taken, though hidden", create(admin, "SuperAdmin", "user"), http.StatusConflict, "name_taken")
	checkError(t, "bad name", create(admin, "a b", "user"), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "bad role", create(admin, "carol", "root"), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no role", create(admin, "carol", ""), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no JSON", admin.send("POST", adminUsers, "{"), http.StatusBadRequest, "malformed")
}

func TestChangeUser(t *testing.T) {
	s := newSite(t, nil)
	s.add("superadmin", authz.Superadmin)
	root, bob := s.browser().loginAs("superadmin"), s.add("bob", authz.User)
	path := adminUsers + "/" + bob.ID.String()
	change := func(method, operation, body string) apitypes.User {
		t.Helper()
		return decoded[apitypes.User](t, root.send(method, path+operation, body), http.StatusOK)
	}

	session := s.browser().loginAs("bob")
	if got := change("PUT", "/name", object("name", "robert")); got.Name != "robert" || !session.loggedIn() {
		t.Errorf("rename: got %+v", got)
	}
	if got := change("PUT", "/role", object("role", "admin")); got.Role != authz.Admin || session.loggedIn() {
		t.Errorf("role: got %+v", got)
	}
	session = s.browser().loginAs("robert")
	if got := change("POST", "/disable", ""); !got.Disabled || session.loggedIn() {
		t.Errorf("disable: got %+v", got)
	}
	if got := change("POST", "/enable", ""); got.Disabled || session.loggedIn() {
		t.Errorf("enable: got %+v", got)
	}
	session = s.browser().loginAs("robert")
	reset := decoded[apitypes.UserWithPassword](t, root.send("POST", path+"/reset-password", ""), http.StatusOK)
	if session.loggedIn() {
		t.Error("reset password: the session goes on")
	}
	checkError(t, "old password", s.browser().tryLogin("robert", goodPassword), http.StatusForbidden, "wrong_login")
	if w := s.browser().tryLogin("robert", reset.Password); w.Code != http.StatusNoContent {
		t.Errorf("new password: got %d", w.Code)
	}
	checkError(t, "name", root.send("PUT", path+"/name", object("name", "ALICE")), http.StatusConflict, "name_taken")
	checkError(t, "role", root.send("PUT", path+"/role", object("role", "root")), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no JSON", root.send("PUT", path+"/role", ""), http.StatusBadRequest, "malformed")
	if w := root.send("DELETE", path, ""); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Errorf("delete: got %d %s", w.Code, w.Body)
	}
	checkError(t, "deleted", root.send("GET", path, ""), http.StatusNotFound, "not_found")

	// Generated passwords appear nowhere but in the answer.
	log := root.send("GET", "/api/v1/admin/audit", "").Body.String()
	contains(t, log, "user.reset_password")
	if strings.Contains(log, reset.Password) {
		t.Error("the audit log has the password")
	}
}

func TestLastSuperadmin(t *testing.T) {
	s := newSite(t, nil)
	root := s.add("root", authz.Superadmin)
	b := s.browser().loginAs("root")
	path := adminUsers + "/" + root.ID.String()
	refused := func() {
		t.Helper()
		checkError(t, "disable", b.send("POST", path+"/disable", ""), http.StatusConflict, "last_superadmin")
		checkError(t, "delete", b.send("DELETE", path, ""), http.StatusConflict, "last_superadmin")
		checkError(t, "demote", b.send("PUT", path+"/role", object("role", "user")), http.StatusConflict, "last_superadmin")
	}
	refused()
	if !b.loggedIn() {
		t.Error("a refusal ended the session")
	}
	// A disabled one does not count.
	second := s.add("second", authz.Superadmin)
	if _, err := s.service.DisableUser(t.Context(), service.AsCommandLine("test"), second.ID); err != nil {
		t.Fatal(err)
	}
	refused()

	s.add("third", authz.Superadmin)
	if got := decoded[apitypes.User](t, b.send("PUT", path+"/role", object("role", "admin")), http.StatusOK); got.Role != authz.Admin {
		t.Errorf("got %+v", got)
	}
	if b.loggedIn() {
		t.Error("the session outlives one's role")
	}
}

// A client that sends a password must not believe it was set.
func TestResetPasswordIgnoresTheBody(t *testing.T) {
	s := newSite(t, nil)
	s.add("admin", authz.Admin)
	b := s.browser().loginAs("admin")
	reset := decoded[apitypes.UserWithPassword](t, b.send("POST", adminUsers+"/"+s.alice.ID.String()+"/reset-password", object("password", newPassword)), http.StatusOK)
	if reset.Password == newPassword || len(reset.Password) < 20 {
		t.Errorf("got %q", reset.Password)
	}
	if _, err := s.service.VerifyLogin(t.Context(), "alice", config.NewSecret(newPassword)); err == nil {
		t.Error("the password of the request was set")
	}
}

// adminView is what the tests look at in the view of a page.
type adminView struct {
	User struct {
		Administration []struct{ Path string }
	}
	Page struct {
		Name string
		Data json.RawMessage
	}
}

func (b *browser) adminView(path string) (adminView, int) {
	b.site.t.Helper()
	w := b.send("GET", pagesAPI+path, "")
	var got adminView
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		b.site.t.Fatalf("%s: %v in %s", path, err, w.Body)
	}
	return got, w.Code
}

func TestAdministrationPages(t *testing.T) {
	s := newSite(t, nil)
	admin, superadmin := s.add("admin", authz.Admin), s.add("superadmin", authz.Superadmin)
	other := s.add("other", authz.User)
	const missing = "not-found"
	pages := map[string]map[string]string{ // The page each reader gets.
		"/admin/users":                                  {"alice": missing, "admin": "admin-users", "superadmin": "admin-users"},
		"/admin/users?after=%00":                        {"alice": missing, "admin": missing, "superadmin": missing},
		"/admin/users/new":                              {"alice": missing, "admin": "admin-new-user", "superadmin": "admin-new-user"},
		"/admin/users/" + s.alice.ID.String():           {"alice": missing, "admin": "admin-user", "superadmin": "admin-user"},
		"/admin/users/" + other.ID.String():             {"alice": missing, "admin": "admin-user", "superadmin": "admin-user"},
		"/admin/users/" + admin.ID.String():             {"alice": missing, "admin": "admin-user", "superadmin": "admin-user"},
		"/admin/users/" + superadmin.ID.String():        {"alice": missing, "admin": missing, "superadmin": "admin-user"},
		"/admin/users/" + uuid.New().String():           {"alice": missing, "admin": missing, "superadmin": missing},
		"/admin/users/x":                                {"alice": missing, "admin": missing, "superadmin": missing},
		"/admin/audit":                                  {"alice": missing, "admin": missing, "superadmin": "admin-audit"},
		"/admin/audit?after=x":                          {"alice": missing, "admin": missing, "superadmin": missing},
		"/admin/audit?after=" + uuid.New().String():     {"alice": missing, "admin": missing, "superadmin": "admin-audit"},
		"/admin/connections":                            {"alice": missing, "admin": "admin-connections", "superadmin": "admin-connections"},
		"/admin/connections?owner=" + other.ID.String(): {"alice": missing, "admin": "admin-connections", "superadmin": "admin-connections"},
		"/admin/settings":                               {"alice": missing, "admin": missing, "superadmin": "system-settings"},
	}
	sections := map[string]string{
		"alice": "[]", "admin": "[{/admin/users} {/admin/connections}]",
		"superadmin": "[{/admin/users} {/admin/connections} {/admin/audit} {/admin/settings}]",
	}
	for name, want := range sections {
		b := s.browser().loginAs(name)
		for path, readers := range pages {
			got, status := b.adminView(path)
			wantStatus := http.StatusOK
			if readers[name] == missing {
				wantStatus = http.StatusNotFound
			}
			if got.Page.Name != readers[name] || status != wantStatus {
				t.Errorf("%s gets %s: %d %s, want %s", name, path, status, got.Page.Name, readers[name])
			}
			if fmt.Sprint(got.User.Administration) != want {
				t.Errorf("%s is offered %v on %s, want %s", name, got.User.Administration, path, want)
			}
			// Every link of the navigation leads somewhere.
			for _, section := range got.User.Administration {
				if readers := pages[section.Path]; readers[name] == missing || readers == nil {
					t.Errorf("%s is offered %s", name, section.Path)
				}
			}
		}
		w := b.send("GET", "/admin", "")
		if name == "alice" {
			if w.Code != http.StatusNotFound {
				t.Errorf("/admin for a user: got %d", w.Code)
			}
		} else if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/users" {
			t.Errorf("/admin for %s: got %d, %v", name, w.Code, w.Header())
		}
	}
}

func TestUserPageOffers(t *testing.T) {
	s := newSite(t, nil)
	admin, superadmin := s.add("admin", authz.Admin), s.add("superadmin", authz.Superadmin)
	for _, test := range []struct {
		reader  string
		subject service.User
		want    string
	}{
		{"admin", s.alice, `"self":false,"manage":true,"resetPassword":true,"disableTotp":false,"roles":[]}`},
		{"admin", admin, `"self":true,"manage":false,"resetPassword":false,"disableTotp":false,"roles":[]}`},
		{"superadmin", s.alice, `"self":false,"manage":true,"resetPassword":true,"disableTotp":false,"roles":["admin","superadmin"]}`},
		{"superadmin", admin, `"self":false,"manage":true,"resetPassword":true,"disableTotp":false,"roles":["user","superadmin"]}`},
		{"superadmin", superadmin, `"self":true,"manage":true,"resetPassword":false,"disableTotp":false,"roles":["user","admin"]}`},
	} {
		got, _ := s.browser().loginAs(test.reader).adminView("/admin/users/" + test.subject.ID.String())
		if !strings.HasSuffix(string(got.Page.Data), test.want) {
			t.Errorf("%s on %s: got %s, want %s", test.reader, test.subject.Name, got.Page.Data, test.want)
		}
	}
	for reader, want := range map[string]string{
		"admin": `{"roles":["user"]}`, "superadmin": `{"roles":["user","admin","superadmin"]}`,
	} {
		if got, _ := s.browser().loginAs(reader).adminView("/admin/users/new"); string(got.Page.Data) != want {
			t.Errorf("%s: got %s, want %s", reader, got.Page.Data, want)
		}
	}
}

func TestPagesOfLists(t *testing.T) {
	s := newSite(t, nil)
	s.add("superadmin", authz.Superadmin)
	for i := range service.DefaultLimit {
		s.add(fmt.Sprintf("b%02d", i), authz.User)
	}
	b := s.browser().loginAs("superadmin")
	for path, list := range map[string]string{"/admin/users": "users", "/admin/audit": "entries"} {
		part := func(query string) (count int, next string, first bool) {
			t.Helper()
			got, _ := b.adminView(path + query)
			var data map[string]json.RawMessage
			var page apitypes.Page[struct{ ID string }]
			if err := json.Unmarshal(got.Page.Data, &data); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data[list], &page); err != nil {
				t.Fatal(err)
			}
			if page.Next != nil {
				next = *page.Next
			}
			return len(page.Items), next, string(data["first"]) == "true"
		}
		count, next, first := part("")
		if count != service.DefaultLimit || next == "" || !first {
			t.Errorf("%s: got %d, %q, %v", path, count, next, first)
		}
		count, next, first = part("?after=" + next)
		if count == 0 || count > 5 || next != "" || first {
			t.Errorf("%s, the rest: got %d, %q, %v", path, count, next, first)
		}
	}
}

func TestUnrevokedAccounts(t *testing.T) {
	got := unrevoked([]service.Revocation{
		{Connection: service.Connection{Username: "a", Host: "one.example"}},
		{Connection: service.Connection{Username: "b", Host: "two.example"}, Err: errors.New("down")},
	})
	if len(got) != 1 || got[0] != "b@two.example" {
		t.Errorf("got %v", got)
	}
	if got := unrevoked(nil); got != nil {
		t.Errorf("got %v", got)
	}
}
