package service_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/secret"
	"mikao/internal/service"
)

func TestRotateEncryptionKeys(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	var connections []service.Connection
	for _, name := range []string{"one", "two", "three"} {
		connection, _ := f.connect(alice, f.server, name)
		connections = append(connections, connection)
	}
	keys, err := f.ListEncryptionKeys(t.Context(), commandLine)
	must(t, err)
	old := keys[0].ID
	if len(keys) != 1 || !keys[0].Current || !keys[0].InFile || keys[0].Connections != 3 {
		t.Fatalf("got %+v", keys)
	}
	current, err := secret.AddKey(f.keyFile)
	must(t, err)
	keys, err = f.RotateEncryptionKeys(t.Context(), commandLine)
	must(t, err)
	want := []service.EncryptionKey{
		{ID: current, Current: true, InFile: true, Connections: 3, Usable: 3},
		{ID: old, InFile: true},
	}
	if !slices.Equal(keys, want) {
		t.Errorf("got %+v, want %+v", keys, want)
	}
	for _, connection := range connections {
		must(t, f.use(owner, connection))
	}

	// The old key can be deleted now.
	must(t, removeKey(f.keyFile, old))
	f.restart(f.guard, f.keyFile)
	must(t, f.CheckEncryptionKeys(t.Context()))
	must(t, f.use(owner, connections[0]))

	entries := f.countAudit()
	_, err = f.RotateEncryptionKeys(t.Context(), commandLine)
	must(t, err)
	if f.countAudit() != entries {
		t.Error("a rotation without a change was recorded")
	}
	for _, actor := range []service.Actor{owner, service.AsUser(f.add("root", authz.Superadmin).ID)} {
		_, err := f.RotateEncryptionKeys(t.Context(), actor)
		_, listErr := f.ListEncryptionKeys(t.Context(), actor)
		_, abandonErr := f.AbandonEncryptionKey(t.Context(), actor, old)
		for _, err := range []error{err, listErr, abandonErr} {
			wantError(t, "in the web interface", err, service.ErrNotAllowed)
		}
	}
}

// removeKey deletes the line of a key, as an administrator would.
func removeKey(path, id string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var kept strings.Builder
	for line := range strings.Lines(string(content)) {
		if !strings.HasPrefix(line, id) {
			kept.WriteString(line)
		}
	}
	return os.WriteFile(path, []byte(kept.String()), 0o600)
}

// A key that is replaced while another process rotates is not lost, and
// removing a connection revokes the right key.
func TestRotationDuringOtherOperations(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	rotate := func() {
		_, err := secret.AddKey(f.keyFile)
		_, rotateErr := f.RotateEncryptionKeys(context.Background(), commandLine)
		if err := errors.Join(err, rotateErr); err != nil {
			t.Error(err)
		}
	}
	connection, key := f.connect(alice, f.server, "ali")
	f.server.Before("i", rotate)
	got, err := f.ReplaceKey(t.Context(), owner, connection.ID, config.NewSecret(f.server.AddKey("ali")))
	if err != nil || got.Err != nil || f.server.Works(key) {
		t.Errorf("got %+v, %v", got, err)
	}
	must(t, f.use(owner, connection))

	f.server.Before("i/revoke-token", rotate)
	got, err = f.RemoveConnection(t.Context(), owner, connection.ID)
	if err != nil || got.Err != nil || f.lastDetail("revoked") != "yes" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestLostEncryptionKey(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, _ := f.connect(alice, f.server, "ali")
	keys, err := f.ListEncryptionKeys(t.Context(), commandLine)
	must(t, err)
	lost := keys[0].ID
	_, err = f.AbandonEncryptionKey(t.Context(), commandLine, lost)
	wantError(t, "a key that is there", err, service.ErrKeyInFile)

	must(t, os.Remove(f.keyFile))
	f.restart(f.guard, f.keyFile)
	if err := f.CheckEncryptionKeys(t.Context()); err == nil {
		t.Error("the missing file was not noticed")
	}
	_, err = secret.CreateFile(f.keyFile)
	must(t, err)
	var missing *service.MissingKeyError
	if err := f.CheckEncryptionKeys(t.Context()); !errors.As(err, &missing) || !strings.Contains(err.Error(), lost) {
		t.Errorf("got %v", err)
	}
	var unknown *secret.UnknownKeyError
	if err := f.use(owner, connection); !errors.As(err, &unknown) {
		t.Errorf("got %v", err)
	}
	// The right file may come back.
	f.wantState(connection.ID, "active")
	if keys, err = f.RotateEncryptionKeys(t.Context(), commandLine); err != nil || keys[1].ID != lost || keys[1].Usable != 1 || keys[1].InFile {
		t.Errorf("got %+v, %v", keys, err)
	}

	_, err = f.AbandonEncryptionKey(t.Context(), commandLine, "nonsense")
	wantError(t, "an unknown key", err, service.ErrNotFound)
	n, err := f.AbandonEncryptionKey(t.Context(), commandLine, lost)
	if err != nil || n != 1 {
		t.Errorf("got %d, %v", n, err)
	}
	must(t, f.CheckEncryptionKeys(t.Context()))
	f.wantState(connection.ID, "invalid")
	got, err := f.ReplaceKey(t.Context(), owner, connection.ID, config.NewSecret(f.server.AddKey("ali")))
	must(t, err)
	if !errors.As(got.Err, &unknown) {
		t.Errorf("nobody is told that the old key is still valid: %v", got.Err)
	}
	must(t, f.use(owner, connection))
}
