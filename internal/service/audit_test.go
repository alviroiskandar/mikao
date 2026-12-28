package service_test

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/service"
)

func TestAuditLog(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := t.Context()
	start := time.Now().Add(-time.Minute) // The clocks may differ a little.
	root, err := f.Bootstrap(ctx, commandLine, "root", goodSecret)
	if err != nil {
		t.Fatal(err)
	}
	boss := f.add("boss", authz.Superadmin)
	actor := service.AsUser(boss.ID)
	alice, err := f.CreateUser(ctx, actor, "alice", authz.User, goodSecret)
	if err != nil {
		t.Fatal(err)
	}
	_, renameErr := f.RenameUser(ctx, actor, alice.ID, "alicia")
	_, disableErr := f.DisableUser(ctx, actor, alice.ID)
	_, disableAgainErr := f.DisableUser(ctx, actor, alice.ID)
	_, enableErr := f.EnableUser(ctx, actor, alice.ID)
	_, roleErr := f.ChangeRole(ctx, actor, alice.ID, authz.Admin)
	_, resetErr := f.ResetPassword(ctx, actor, alice.ID, newSecret)
	_, changeErr := f.ChangeOwnPassword(ctx, service.AsUser(alice.ID), service.Proof{Password: newSecret}, goodSecret, laptop)
	err = errors.Join(renameErr, disableErr, disableAgainErr, enableErr, roleErr, resetErr, changeErr,
		f.deleteUser(actor, alice.ID), f.deleteUser(commandLine, boss.ID))
	if err != nil {
		t.Fatal(err)
	}

	type entry struct {
		actor, subject service.User
		subjectName    string
		action         service.Action
		details        service.Details
	}
	shell := service.User{Name: "root"}
	alicia := service.User{ID: alice.ID, Name: "alicia"}
	want := []entry{ // Newest first.
		{shell, boss, "boss", service.ActionUserDelete, service.Details{"role": "superadmin"}},
		{boss, alice, "alicia", service.ActionUserDelete, service.Details{"role": "admin"}},
		{alicia, alice, "alicia", service.ActionUserChangePassword, nil},
		{boss, alice, "alicia", service.ActionUserResetPassword, nil},
		{boss, alice, "alicia", service.ActionUserChangeRole, service.Details{"from": "user", "to": "admin"}},
		{boss, alice, "alicia", service.ActionUserEnable, nil},
		{boss, alice, "alicia", service.ActionUserDisable, nil},
		{boss, alice, "alicia", service.ActionUserRename, service.Details{"from": "alice", "to": "alicia"}},
		{boss, alice, "alice", service.ActionUserCreate, service.Details{"role": "user"}},
		{shell, boss, "boss", service.ActionUserCreate, service.Details{"role": "superadmin"}},
		{shell, root, "root", service.ActionUserCreate, service.Details{"role": "superadmin"}},
	}

	var got []service.AuditEntry
	request := service.PageRequest{Limit: 4}
	for pages := 1; ; pages++ {
		page, err := f.ListAudit(ctx, service.AsUser(root.ID), request)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, page.Items...)
		if page.Next == "" {
			if pages != 3 {
				t.Errorf("got %d pages", pages)
			}
			break
		}
		request.After = page.Next
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
	for i, want := range want {
		got := got[i]
		kind, actorOK := service.KindCommandLine, got.ActorID == nil
		if want.actor.Name != "root" {
			kind, actorOK = service.KindUser, got.ActorID != nil && *got.ActorID == want.actor.ID
		}
		if got.ActorKind != kind || !actorOK || got.ActorName != want.actor.Name ||
			got.Action != want.action || got.SubjectID == nil || *got.SubjectID != want.subject.ID ||
			got.SubjectName != want.subjectName || !maps.Equal(got.Details, want.details) ||
			got.At.Before(start) || got.At.After(time.Now().Add(time.Minute)) {
			t.Errorf("entry %d: got %+v, want %+v", i, got, want)
		}
	}

	var all string
	f.scan(&all, "SELECT string_agg(audit_log::text, ' ') FROM audit_log")
	for _, secret := range []string{goodSecret.Reveal(), newSecret.Reveal(), "argon2"} {
		if strings.Contains(all, secret) {
			t.Errorf("the audit log contains %q", secret)
		}
	}
}

// Nothing happens that cannot be recorded.
func TestAuditLogIsPartOfTheOperation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.exec("ALTER TABLE audit_log RENAME TO elsewhere")
	if _, err := f.CreateUser(t.Context(), commandLine, "alice", authz.User, goodSecret); err == nil {
		t.Error("got no error")
	}
	var users int
	f.scan(&users, "SELECT count(*) FROM users")
	if users != 0 {
		t.Error("the user was created")
	}
}

func TestListAuditPermissions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for role, want := range map[authz.Role]error{
		authz.User: service.ErrNotAllowed, authz.Admin: service.ErrNotAllowed, authz.Superadmin: nil,
	} {
		actor := service.AsUser(f.add(string(role), role).ID)
		if _, err := f.ListAudit(t.Context(), actor, service.PageRequest{}); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", role, err, want)
		}
	}
	if _, err := f.ListAudit(t.Context(), commandLine, service.PageRequest{}); err != nil {
		t.Errorf("command line: %v", err)
	}
	_, err := f.ListAudit(t.Context(), commandLine, service.PageRequest{After: "x"})
	if input := new(service.InputError); !errors.As(err, &input) || input.Field != "after" {
		t.Errorf("a malformed position: got %v", err)
	}
}
