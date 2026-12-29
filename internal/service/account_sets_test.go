package service_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/service"
)

func TestAccountSets(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	ids := []uuid.UUID{c.far.ID, c.c.ID}
	set, err := c.CreateAccountSet(t.Context(), c.actor, "  Project news ", ids)
	must(t, err)
	if set.Name != "Project news" || set.Missing != 0 || len(set.Accounts) != 2 || set.Accounts[0].ID != c.c.ID {
		t.Errorf("got %+v", set)
	}
	_, err = c.CreateAccountSet(t.Context(), c.actor, "PROJECT news", ids)
	wantError(t, "the same name", err, service.ErrNameTaken)
	for name, field := range map[string]string{" ": "name", strings.Repeat("ü", 51): "name", "a\nb": "name", "a\u202eb": "name"} {
		_, err := c.CreateAccountSet(t.Context(), c.actor, name, ids)
		wantInputError(t, name, err, field, "")
	}
	_, err = c.CreateAccountSet(t.Context(), c.actor, "none", nil)
	wantInputError(t, "no accounts", err, "accounts", "missing")
	_, err = c.CreateAccountSet(t.Context(), c.actor, "twice", []uuid.UUID{c.c.ID, c.c.ID})
	wantInputError(t, "one twice", err, "accounts", "twice")

	set, err = c.ChangeAccountSet(t.Context(), c.actor, set.ID, "News", []uuid.UUID{c.same.ID, c.far.ID})
	must(t, err)
	if set.Name != "News" || len(set.Accounts) != 2 || set.Accounts[0].ID != c.same.ID {
		t.Errorf("got %+v", set)
	}

	// One that is disabled stays in the set, and one that is removed is missed.
	_, err = c.DisableConnection(t.Context(), c.actor, c.same.ID)
	must(t, err)
	_, err = c.RemoveConnection(t.Context(), c.actor, c.far.ID)
	must(t, err)
	list, err := c.ListAccountSets(t.Context(), c.actor, c.owner.ID)
	must(t, err)
	if len(list) != 1 || list[0].Missing != 1 || len(list[0].Accounts) != 1 || list[0].Accounts[0].State != service.StateDisabled {
		t.Errorf("got %+v", list)
	}

	// Nobody else has it, and the name is free for them.
	eve := c.add("eve", authz.Superadmin)
	theirs, _ := c.connect(eve, c.other, "eve")
	as := service.AsUser(eve.ID)
	_, err = c.ListAccountSets(t.Context(), as, c.owner.ID)
	wantError(t, "listing somebody else's", err, service.ErrNotFound)
	_, err = c.ChangeAccountSet(t.Context(), as, set.ID, "mine", []uuid.UUID{theirs.ID})
	wantError(t, "changing somebody else's", err, service.ErrNotFound)
	wantError(t, "deleting somebody else's", c.DeleteAccountSet(t.Context(), as, set.ID), service.ErrNotFound)
	_, err = c.FindAccountSet(t.Context(), as, "news", nil)
	wantError(t, "finding somebody else's", err, service.ErrNotFound)
	_, err = c.CreateAccountSet(t.Context(), as, "news", []uuid.UUID{theirs.ID})
	must(t, err)

	_, err = c.FindAccountSet(t.Context(), commandLine, "NEWS", nil)
	wantError(t, "of two users", err, service.ErrSeveralOwners)
	found, err := c.FindAccountSet(t.Context(), commandLine, "NEWS", &c.owner.ID)
	if err != nil || found.ID != set.ID {
		t.Errorf("got %+v, %v", found, err)
	}
	must(t, c.DeleteAccountSet(t.Context(), commandLine, set.ID))
	wantError(t, "deleted", c.DeleteAccountSet(t.Context(), c.actor, set.ID), service.ErrNotFound)

	// They go with their user.
	c.add("root", authz.Superadmin)
	_, err = c.DeleteUser(t.Context(), commandLine, eve.ID)
	must(t, err)
	var left int
	c.scan(&left, "SELECT (SELECT count(*) FROM account_sets) + (SELECT count(*) FROM account_set_members)")
	if left != 0 {
		t.Errorf("%d rows are left", left)
	}
}

func TestTooManyAccountSets(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	var made sync.WaitGroup
	errs := make(chan error, service.MaxAccountSets+5)
	for i := range cap(errs) {
		made.Go(func() {
			_, err := c.CreateAccountSet(t.Context(), c.actor, strings.Repeat("x", i+1), []uuid.UUID{c.c.ID})
			errs <- err
		})
	}
	made.Wait()
	close(errs)
	many := 0
	for err := range errs {
		if errors.Is(err, service.ErrTooManySets) {
			many++
		} else if err != nil {
			t.Error(err)
		}
	}
	if many != 5 {
		t.Errorf("%d were refused, want 5", many)
	}
}
