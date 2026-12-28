//go:build misskey

package service_test

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/service"
)

// What the scheduler makes of the answers of real servers.
func TestMisskeyScheduled(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		p := &planned{m.connected, m.owner, m.actor, c, m.account.Token}
		target := m.mustPost(c, public("a question")).ID
		width := 0
		upload := func() misskey.DriveFile {
			t.Helper()
			// Some servers take the same picture for the same file.
			width++
			var picture bytes.Buffer
			must(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, width, 2))))
			file, err := m.UploadFile(t.Context(), m.actor, c.ID, service.NewFile{Name: "a.png", Size: int64(picture.Len()), Content: &picture})
			must(t, err)
			return file
		}
		schedule := func(text string, change func(*service.ScheduledContent)) service.ScheduledPost {
			t.Helper()
			content := contentOf(public(text))
			change(&content)
			made, err := m.Schedule(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), inAnHour(), content)
			must(t, err)
			return made
		}
		attach := func(c *service.ScheduledContent, file misskey.DriveFile) {
			c.Post.FileIDs = append(c.Post.FileIDs, file.ID)
			c.Files = append(c.Files, service.ScheduledFileOf(file))
		}

		reply := schedule("an answer", func(c *service.ScheduledContent) {
			c.Post.ReplyID = target
			c.Post.Poll = &service.PostPoll{Choices: []string{"a", "b"}, OpenFor: 3600}
			attach(c, upload())
		})
		gone := upload()
		withoutFile := schedule("a file that is gone", func(c *service.ScheduledContent) { attach(c, gone) })
		bob := m.in.NewAccount(t)
		var theirs struct {
			CreatedNote struct{ ID string }
		}
		must(t, m.in.Call(t.Context(), bob.Token, "notes/create", map[string]string{"text": "deleted soon"}, &theirs))
		deleted := theirs.CreatedNote.ID
		withoutTarget := schedule("to a note that is gone", func(c *service.ScheduledContent) { c.Post.QuoteID = deleted })
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "drive/files/delete", map[string]string{"fileId": gone.ID}, nil))
		must(t, m.in.Call(t.Context(), bob.Token, "notes/delete", map[string]string{"noteId": deleted}, nil))

		m.exec("UPDATE scheduled_posts SET due_at = now(), next_try_at = now()")
		p.run()
		p.wait("the reply", reply, service.ScheduledPosted)
		got, err := m.ReadThread(t.Context(), m.actor, c.ID, p.now(reply).NoteID, "")
		must(t, err)
		if n := got.Note; n.ReplyID != target || *n.Text != "an answer" || len(n.Files) != 1 || n.Poll == nil {
			t.Errorf("got %+v", n)
		}
		p.wait("without the file", withoutFile, service.ScheduledFailed)
		p.want("without the file", withoutFile, service.ScheduledFailed, "file_gone")
		p.wait("without the note", withoutTarget, service.ScheduledFailed)
		p.want("without the note", withoutTarget, service.ScheduledFailed, "note_gone")

		// The key is revoked, as in the settings of Misskey.
		held := schedule("held", func(*service.ScheduledContent) {})
		m.in.Revoke(t, m.account, m.account.Token)
		p.moveTo(held, time.Second)
		p.until("the key is refused", func() bool { return p.now(held).Problem == service.ProblemUnusable })
		p.want("without a key", held, service.ScheduledPending, service.ProblemUnusable)
		m.wantState(c.ID, "invalid")
	})
}
