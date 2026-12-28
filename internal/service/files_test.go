package service_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func TestUploadFile(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	f.server.SetLimits(3000, 1<<20)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	upload := func(file service.NewFile, content string) (misskey.DriveFile, error) {
		file.Content = strings.NewReader(content)
		if file.Size == 0 {
			file.Size = int64(len(content))
		}
		return f.UploadFile(t.Context(), actor, c.ID, file)
	}
	file, err := upload(service.NewFile{Name: "写真/../a..png", Description: "A sun", Sensitive: true}, "abc")
	must(t, err)
	want := misskeytest.FakeFile{ID: file.ID, By: "ali", Name: "写真_._a.png", Comment: "A sun", Sensitive: true, Size: 3, Type: "text/plain; charset=utf-8"}
	if got := f.server.Files()[0]; got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	file, err = f.DescribeFile(t.Context(), actor, c.ID, file.ID, "Two suns", false)
	if err != nil || file.Comment != "Two suns" || file.Sensitive {
		t.Errorf("got %+v, %v", file, err)
	}
	_, err = f.DescribeFile(t.Context(), actor, c.ID, "f9", "", false)
	wantError(t, "missing", err, service.ErrFileGone)

	_, err = upload(service.NewFile{Name: strings.Repeat("ü", 300) + ".png"}, "abc")
	must(t, err)
	if name := f.server.Files()[1].Name; len([]rune(name)) != 200 || !strings.HasSuffix(name, "ü.png") {
		t.Errorf("got the name %q", name)
	}

	f.server.Calls()
	_, err = upload(service.NewFile{}, "")
	wantInputError(t, "empty", err, "file", "empty")
	_, err = upload(service.NewFile{Size: 1<<20 + 1}, "x")
	wantInputError(t, "beyond the server's limit", err, "file", "1 MiB")
	_, err = upload(service.NewFile{Size: 1 << 40}, "x")
	wantInputError(t, "beyond mikao's limit", err, "file", "1024 MiB")
	_, err = upload(service.NewFile{Description: strings.Repeat("a", 513)}, "x")
	wantInputError(t, "description", err, "description", "512")
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
	for code, want := range map[string]error{
		"NO_FREE_SPACE": service.ErrDriveFull, "UNALLOWED_FILE_TYPE": service.ErrFileRefused, "MAX_FILE_SIZE_EXCEEDED": service.ErrFileTooLarge,
	} {
		f.server.Fail("drive/files/create", misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: code})
		_, err = upload(service.NewFile{}, "abc")
		wantError(t, code, err, want)
	}
}

// A browser that goes away in the middle leaves nothing behind.
func TestBrokenUpload(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	gone := errors.New("gone")
	_, err := f.UploadFile(t.Context(), service.AsUser(alice.ID), c.ID, service.NewFile{
		Size: 100, Content: io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(gone)),
	})
	wantError(t, "broken", err, gone)
	if errors.Is(err, misskey.ErrOutcomeUnknown) || len(f.server.Files()) != 0 {
		t.Errorf("got %v and %d files", err, len(f.server.Files()))
	}
}

// Uploads of a user wait for each other. They hold up neither others nor
// the user's other calls.
func TestUploadsTakeTurns(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	d, _ := f.connect(bob, f.server, "bo")
	begun, done := make(chan struct{}), make(chan error)
	var pipes []*io.PipeWriter
	for range service.UploadsPerUser {
		r, w := io.Pipe()
		pipes = append(pipes, w)
		go func() {
			_, err := f.UploadFile(t.Context(), service.AsUser(alice.ID), c.ID, service.NewFile{Size: 2, Content: r})
			done <- err
		}()
		go func() {
			_, _ = w.Write([]byte("a"))
			begun <- struct{}{}
		}()
	}
	for range service.UploadsPerUser {
		<-begun
	}
	one := func(ctx context.Context, owner service.User, connection service.Connection) error {
		_, err := f.UploadFile(ctx, service.AsUser(owner.ID), connection.ID, service.NewFile{Size: 1, Content: strings.NewReader("a")})
		return err
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	wantError(t, "one more", one(ctx, alice, c), context.DeadlineExceeded)
	must(t, one(t.Context(), bob, d))
	_, err := f.ReadTimeline(t.Context(), service.AsUser(alice.ID), c.ID, service.TimelineHome, service.NotesRequest{})
	must(t, err)
	for _, w := range pipes {
		go func() { _, _ = w.Write([]byte("b")); _ = w.Close() }()
	}
	for range service.UploadsPerUser {
		must(t, <-done)
	}
	must(t, one(t.Context(), alice, c))
}
