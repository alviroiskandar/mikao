package service_test

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/service"
)

func column(id string, c service.Connection) service.Column {
	return service.Column{ID: id, Connection: c.ID.String(), Kind: service.ColumnHome, Share: 1}
}

func place(columns ...service.Column) service.ColumnPlace {
	return service.ColumnPlace{Width: 340, Columns: columns}
}

func layoutOf(version int64, places ...service.ColumnPlace) service.ColumnLayout {
	return service.ColumnLayout{Version: version, Places: append([]service.ColumnPlace{}, places...), Quiet: []string{}}
}

func TestColumns(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	as := service.AsUser(alice.ID)
	first, _ := f.connect(alice, f.server, "ali")
	second, _ := f.connect(alice, f.other, "ali")
	foreign, _ := f.connect(bob, f.server, "bob")
	want := func(what string, want service.ColumnLayout) {
		t.Helper()
		got, err := f.ReadColumns(t.Context(), as)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v, want %+v", what, got, err, want)
		}
	}
	change := func(layout, stored service.ColumnLayout) {
		t.Helper()
		got, err := f.ChangeColumns(t.Context(), as, layout)
		if err != nil || !reflect.DeepEqual(got, stored) {
			t.Errorf("got %+v, %v, want %+v", got, err, stored)
		}
		want("after a change", stored)
	}
	want("at first", layoutOf(0))

	full := layoutOf(0, place(column("a", first), column("b", second)), place(column("c", second)))
	full.Quiet = []string{second.ID.String()}
	profile := column("d", first)
	profile.Kind, profile.User = service.ColumnUser, "bob@misskey.example"
	full.Places = append(full.Places, place(profile))
	stored := full
	stored.Version = 1
	change(full, stored)

	// What belongs to somebody else is left out, as if it did not exist.
	other := layoutOf(1, place(column("a", foreign), column("b", first)), place(column("c", foreign)))
	other.Quiet = []string{foreign.ID.String(), uuid.New().String()}
	change(other, layoutOf(2, place(column("b", first))))
	change(layoutOf(2, place(column("b", first)), place(column("c", second))), layoutOf(3, place(column("b", first)), place(column("c", second))))

	_, err := f.RemoveConnection(t.Context(), as, second.ID)
	must(t, err)
	want("after a connection was removed", layoutOf(3, place(column("b", first))))

	got, err := f.ReadColumns(t.Context(), service.AsUser(bob.ID))
	if err != nil || len(got.Places) != 0 {
		t.Errorf("somebody else has %+v, %v", got, err)
	}
	_, err = f.ReadColumns(t.Context(), commandLine)
	wantError(t, "the command line has none", err, service.ErrNotAllowed)
	_, err = f.ChangeColumns(t.Context(), commandLine, layoutOf(0))
	wantError(t, "the command line has none", err, service.ErrNotAllowed)
}

func TestColumnsChangedMeanwhile(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	as := service.AsUser(f.add("alice", authz.User).ID)
	for version := range int64(3) {
		var together sync.WaitGroup
		errs := make([]error, 4)
		for i := range errs {
			together.Go(func() { _, errs[i] = f.ChangeColumns(t.Context(), as, layoutOf(version)) })
		}
		together.Wait()
		done := 0
		for _, err := range errs {
			if err == nil {
				done++
			} else {
				wantError(t, "of several at once", err, service.ErrColumnsChanged)
			}
		}
		if done != 1 {
			t.Errorf("version %d: %d changes were made", version, done)
		}
	}
	_, err := f.ChangeColumns(t.Context(), as, layoutOf(9))
	wantError(t, "a version that there was not", err, service.ErrColumnsChanged)
	_, err = f.ChangeColumns(t.Context(), service.AsUser(f.add("bob", authz.User).ID), layoutOf(9))
	wantError(t, "a version where there is none", err, service.ErrColumnsChanged)
}

func TestWrongColumns(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	as := service.AsUser(f.add("alice", authz.User).ID)
	good := service.Column{ID: "a", Kind: service.ColumnHome, Share: 1}
	with := func(edit func(*service.Column)) service.ColumnLayout {
		c := good
		edit(&c)
		return layoutOf(0, place(c))
	}
	wide := func(width int) service.ColumnLayout {
		return layoutOf(0, service.ColumnPlace{Width: width, Columns: []service.Column{good}})
	}
	many := layoutOf(0)
	for i := range service.MaxColumns + 1 {
		c := good
		c.ID = fmt.Sprintf("c%d", i)
		many.Places = append(many.Places, place(c))
	}
	for says, layouts := range map[string][]service.ColumnLayout{
		"width":          {wide(260), wide(820), wide(290), wide(0)},
		"without a":      {layoutOf(0, place())},
		"id of its own":  {with(func(c *service.Column) { c.ID = "" }), with(func(c *service.Column) { c.ID = "A" }), with(func(c *service.Column) { c.ID = strings.Repeat("a", 17) }), layoutOf(0, place(good), place(good))},
		"unknown kind":   {with(func(c *service.Column) { c.Kind = "x" })},
		"share":          {with(func(c *service.Column) { c.Share = 0 }), with(func(c *service.Column) { c.Share = 13 })},
		"name a user":    {with(func(c *service.Column) { c.User = "bob" }), with(func(c *service.Column) { c.Kind = service.ColumnUser })},
		"wrong name":     {with(func(c *service.Column) { c.Kind, c.User = service.ColumnUser, "@bob" }), with(func(c *service.Column) { c.Kind, c.User = service.ColumnUser, "a/b" })},
		"more than 20 c": {many},
	} {
		for _, layout := range layouts {
			_, err := f.ChangeColumns(t.Context(), as, layout)
			wantInputError(t, says, err, "layout", says)
		}
	}
}
