package misskeytest

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"
)

// FakeNotification is a notification on a Fake.
type FakeNotification struct {
	// For is the name of the user who gets it.
	For string `json:"for"`
	// Type is Misskey's name for what it is about.
	Type string `json:"type"`
	// By is the name of the user who caused it, or empty.
	By       string `json:"by"`
	NoteID   string `json:"noteId"`
	Reaction string `json:"reaction"`
	// Hidden ones count, but Misskey leaves them out of its answers, like
	// a follow request that was answered.
	Hidden bool `json:"hidden"`
	// More has further fields, as Misskey calls them.
	More map[string]any `json:"more"`
}

// fakeNotifications is the part of a Fake that has the notifications,
// under its lock.
type fakeNotifications struct {
	notifications []FakeNotification
	// read is how many of notifications a user has read, by name.
	read map[string]int
}

// Notify makes notifications and returns their ids.
func (f *Fake) Notify(notifications ...FakeNotification) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for _, n := range notifications {
		f.notifications = append(f.notifications, n)
		index := len(f.notifications) - 1
		ids = append(ids, notificationID(index))
		if !n.Hidden {
			f.ofUser(n.For, func(s *fakeStream) { s.toMain("notification", f.notification(index, n, s.key)) })
		}
	}
	return ids
}

func notificationID(index int) string { return fmt.Sprintf("m%05d", index+1) }

// Unread returns how many notifications a user has not read.
func (f *Fake) Unread(username string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unread(username)
}

func (f *Fake) unread(username string) (count int) {
	for _, n := range f.notifications[f.read[username]:] {
		if n.For == username {
			count++
		}
	}
	return count
}

func (f *Fake) markRead(username string) {
	if f.read == nil {
		f.read = map[string]int{}
	}
	f.read[username] = len(f.notifications)
	f.ofUser(username, func(s *fakeStream) { s.toMain("readAllNotifications", nil) })
}

// notificationEndpoints has the permission that each of them needs.
var notificationEndpoints = map[string]string{
	"i/notifications":                "read:notifications",
	"notifications/mark-all-as-read": "write:notifications",
}

// answerNotifications answers one of notificationEndpoints: with nil if
// there is nothing to say, and false if the parameters are wrong.
func (f *Fake) answerNotifications(endpoint string, body []byte, key *FakeKey) (answer []any, ok bool) {
	if endpoint == "notifications/mark-all-as-read" {
		f.markRead(key.Username)
		return nil, true
	}
	params := struct {
		SinceID    string
		UntilID    string
		Limit      int
		MarkAsRead bool
	}{Limit: 10, MarkAsRead: true}
	if json.Unmarshal(body, &params) != nil || params.Limit < 1 || params.Limit > 100 {
		return nil, false
	}
	var found []int
	for i, n := range f.notifications {
		id := notificationID(i)
		if n.For == key.Username && id > params.SinceID && (params.UntilID == "" || id < params.UntilID) {
			found = append(found, i)
		}
	}
	if params.SinceID == "" || params.UntilID != "" {
		slices.Reverse(found)
	}
	list := []any{}
	// Misskey leaves out hidden ones after it has counted.
	for _, i := range found[:min(len(found), params.Limit)] {
		if n := f.notifications[i]; !n.Hidden {
			list = append(list, f.notification(i, n, key))
		}
	}
	if params.MarkAsRead && len(found) > 0 {
		f.markRead(key.Username)
	}
	return list, true
}

func (f *Fake) notification(index int, n FakeNotification, key *FakeKey) map[string]any {
	answer := map[string]any{
		"id": notificationID(index), "type": n.Type,
		"createdAt": time.Now().Add(time.Duration(index-len(f.notifications)) * time.Minute).UTC(),
	}
	if n.By != "" {
		answer["userId"], answer["user"] = "id"+n.By, f.user(n.By)
	}
	if note, exists := f.find(n.NoteID); exists {
		answer["note"] = f.note(note, key, 0)
	}
	if n.Reaction != "" {
		answer["reaction"] = n.Reaction
	}
	maps.Copy(answer, n.More)
	return answer
}
