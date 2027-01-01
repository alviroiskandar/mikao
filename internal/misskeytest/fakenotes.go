package misskeytest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FakeNote is a note on a Fake. Its timelines have every note that is no
// reply, the newest first.
type FakeNote struct {
	// ID is made up if it is empty, greater than all before.
	ID string `json:"id"`
	// By is the name of the author, and Host their server if it is
	// another one.
	By   string `json:"by"`
	Host string `json:"host"`
	Text string `json:"text"`
	CW   string `json:"cw"`
	// OnlyFor is the name of the only user who sees the note in the home
	// timeline and may read it. All do if it is empty.
	OnlyFor   string         `json:"onlyFor"`
	ReplyID   string         `json:"replyId"`
	RenoteID  string         `json:"renoteId"`
	Reactions map[string]int `json:"reactions"`
	// ReactedBy are users who have reacted, the latest first. Reactions has to
	// count them too; whom it counts besides, the server does not name.
	ReactedBy []FakeReaction `json:"reactedBy"`
	// More has further fields, as Misskey calls them.
	More map[string]any `json:"more"`

	// posted means that By has posted it with a key.
	posted bool
}

// FakeReaction is the reaction of a user, as a note names it.
type FakeReaction struct {
	By       string `json:"by"`
	Host     string `json:"host"`
	Reaction string `json:"reaction"`
}

// reactionsTo answers notes/reactions, for everybody who has the id like older
// servers.
func (f *Fake) reactionsTo(body []byte) (list []any, code string) {
	var params struct {
		NoteID, Type, UntilID string
		Limit                 int
	}
	if json.Unmarshal(body, &params) != nil || params.Limit < 0 || params.Limit > 100 {
		return nil, "INVALID_PARAM"
	}
	note, exists := f.find(params.NoteID)
	if !exists {
		return nil, "NO_SUCH_NOTE"
	}
	var all []FakeReaction
	for _, name := range slices.Sorted(maps.Keys(f.reactions[note.ID])) {
		all = append(all, FakeReaction{By: name, Reaction: f.reactions[note.ID][name]})
	}
	all = append(all, note.ReactedBy...)
	list = []any{}
	for i, r := range all {
		id := fmt.Sprintf("r%05d", len(all)-i)
		if params.Type != "" && r.Reaction != params.Type || params.UntilID != "" && id >= params.UntilID || len(list) == cmp.Or(params.Limit, 10) {
			continue
		}
		user := f.user(r.By)
		if r.Host != "" {
			user["host"], user["emojis"] = r.Host, map[string]string{}
		}
		list = append(list, map[string]any{"id": id, "createdAt": time.Now().UTC(), "user": user, "type": r.Reaction})
	}
	return list, ""
}

// FakeFailure is how an endpoint fails.
type FakeFailure struct {
	Status int
	Code   string
	// After is whether the endpoint first does what it was asked to. Only
	// those that change something can.
	After bool
	// RetryAfter is in seconds, or 0 to say nothing.
	RetryAfter int
}

// fakeNotes is the part of a Fake that has the notes, under its lock.
type fakeNotes struct {
	notes    []FakeNote // in the order of their ids
	made     int
	failures map[string]FakeFailure
	noSince  bool
}

// AddNotes makes notes and returns their ids.
func (f *Fake) AddNotes(notes ...FakeNote) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for _, n := range notes {
		ids = append(ids, f.addNote(n))
	}
	return ids
}

func (f *Fake) addNote(n FakeNote) string {
	if n.ID == "" {
		f.made++
		n.ID = fmt.Sprintf("n%05d", f.made)
	}
	f.notes = append(f.notes, n)
	slices.SortFunc(f.notes, func(a, b FakeNote) int { return strings.Compare(a.ID, b.ID) })
	f.streamNote(n)
	return n.ID
}

// DeleteNote makes a note go away. Others may still refer to it.
func (f *Fake) DeleteNote(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteNote(id)
}

func (f *Fake) deleteNote(id string) {
	f.notes = slices.DeleteFunc(f.notes, func(n FakeNote) bool { return n.ID == id })
	f.streamChange(id, "deleted", nil)
}

// ForgetNotes removes all notes without a word, so that timelines have only
// what a test adds.
func (f *Fake) ForgetNotes() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notes = nil
}

// inTimeline reports whether a timeline has a note, as an account sees it.
func inTimeline(n FakeNote, endpoint string, key *FakeKey) bool {
	home := endpoint == "notes/timeline"
	// Nobody follows anybody. The notes of a test's account would show up in
	// the other tests that share the server.
	if home && n.posted && n.By != key.Username {
		return false
	}
	return n.ReplyID == "" && (n.OnlyFor == "" || n.OnlyFor == key.Username && home)
}

// Fail makes an endpoint fail, or work again after a zero failure.
func (f *Fake) Fail(endpoint string, failure FakeFailure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failures == nil {
		f.failures = map[string]FakeFailure{}
	}
	f.failures[endpoint] = failure
}

// SetNoSince makes the timelines answer nothing when they are asked what
// follows a note, as on servers that do not read them from the database.
func (f *Fake) SetNoSince(no bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.noSince = no
}

func (f *Fake) failure(w http.ResponseWriter, endpoint string) (failure FakeFailure, fails bool) {
	failure = f.failures[endpoint]
	if failure.RetryAfter != 0 {
		w.Header().Set("Retry-After", strconv.Itoa(failure.RetryAfter))
	}
	return failure, failure.Status != 0
}

var timelineEndpoints = []string{"notes/timeline", "notes/local-timeline", "notes/hybrid-timeline", "notes/global-timeline"}

// answerNotes answers the endpoints that read notes. It returns a code
// for an error, and false if the endpoint is another one.
func (f *Fake) answerNotes(endpoint string, body []byte, key *FakeKey) (answer any, code string, ok bool) {
	var params struct {
		NoteID  string
		SinceID string
		UntilID string
		Limit   int
		Offset  int
		// Of users/notes.
		UserID      string
		WithReplies bool
		// Of notes/search-by-tag.
		Tag string
	}
	if json.Unmarshal(body, &params) != nil || params.Limit < 0 || params.Limit > 100 || len(params.Tag) > 128 {
		return nil, "INVALID_PARAM", true
	}
	if params.Limit == 0 {
		params.Limit = 10
	}
	list := func(belongs func(FakeNote) bool) []any {
		var found []FakeNote
		for _, n := range f.notes {
			if belongs(n) && n.ID > params.SinceID && (params.UntilID == "" || n.ID < params.UntilID) {
				found = append(found, n)
			}
		}
		if params.SinceID == "" || params.UntilID != "" {
			slices.Reverse(found)
		}
		answer := []any{}
		for _, n := range found[:min(len(found), params.Limit)] {
			answer = append(answer, f.note(n, key, 0))
		}
		return answer
	}
	switch {
	case slices.Contains(timelineEndpoints, endpoint):
		if f.noSince && params.SinceID != "" {
			return []any{}, "", true
		}
		return list(func(n FakeNote) bool { return inTimeline(n, endpoint, key) }), "", true
	case endpoint == "users/notes":
		return list(func(n FakeNote) bool {
			// Misskey leaves out replies to others in the newest part only.
			return "id"+n.By == params.UserID && (n.OnlyFor == "" || n.OnlyFor == key.Username) &&
				(n.ReplyID == "" || params.WithReplies || params.SinceID != "" || params.UntilID != "")
		}), "", true
	case endpoint == "notes/search-by-tag":
		return list(func(n FakeNote) bool {
			return (n.OnlyFor == "" || n.OnlyFor == key.Username) && hasHashtag(n.Text, params.Tag)
		}), "", true
	case endpoint == "notes/children":
		return list(func(n FakeNote) bool {
			return n.ReplyID == params.NoteID || n.RenoteID == params.NoteID && n.Text != ""
		}), "", true
	case endpoint == "notes/show" || endpoint == "notes/conversation":
		n, exists := f.find(params.NoteID)
		if !exists {
			return nil, "NO_SUCH_NOTE", true
		}
		if endpoint == "notes/show" {
			return f.note(n, key, 0), "", true
		}
		conversation := []any{}
		for n, exists = f.find(n.ReplyID); exists && len(conversation) < params.Limit; n, exists = f.find(n.ReplyID) {
			if params.Offset--; params.Offset < 0 {
				conversation = append(conversation, f.note(n, key, 0))
			}
		}
		return conversation, "", true
	}
	return nil, "", false
}

// hasHashtag reports whether a text has a hashtag, which spaces surround.
func hasHashtag(text, name string) bool {
	return slices.ContainsFunc(strings.Fields(text), func(word string) bool { return strings.EqualFold(word, "#"+name) })
}

func (f *Fake) find(id string) (FakeNote, bool) {
	i := slices.IndexFunc(f.notes, func(n FakeNote) bool { return n.ID == id })
	if i < 0 {
		return FakeNote{}, false
	}
	return f.notes[i], true
}

// user returns what Misskey sends about a user of this server along with
// something else.
func (f *Fake) user(name string) map[string]any {
	return map[string]any{
		"id": "id" + name, "username": name, "name": "The " + name, "host": nil, "avatarUrl": f.URL + "/media/avatar.svg",
	}
}

// note returns what Misskey sends to the account of a key. depth counts
// the renotes around the note; a reply inside another note has no details.
func (f *Fake) note(n FakeNote, key *FakeKey, depth int) map[string]any {
	const noDetails = 3
	index := slices.IndexFunc(f.notes, func(other FakeNote) bool { return other.ID == n.ID })
	replies, renotes := 0, 0
	for _, other := range f.notes {
		if other.ReplyID == n.ID {
			replies++
		}
		if other.RenoteID == n.ID {
			renotes++
		}
	}
	user := f.user(n.By)
	answer := map[string]any{
		"id": n.ID, "createdAt": time.Now().Add(time.Duration(index-len(f.notes)) * time.Minute).UTC(),
		"user": user, "text": nil, "cw": nil, "visibility": "public", "fileIds": []string{}, "files": []any{},
		"replyId": nil, "renoteId": nil, "repliesCount": replies, "renoteCount": renotes,
		"reactions": n.Reactions, "reactionEmojis": map[string]string{},
	}
	if n.Host != "" {
		user["host"], user["emojis"] = n.Host, map[string]string{}
		answer["uri"] = "https://" + n.Host + "/notes/" + n.ID
		answer["emojis"] = map[string]string{}
	}
	if n.OnlyFor != "" {
		answer["visibility"] = "specified"
	}
	if n.OnlyFor != "" && n.OnlyFor != key.Username && n.By != key.Username {
		answer["isHidden"] = true
	} else {
		if n.Text != "" {
			answer["text"] = n.Text
		}
		if n.CW != "" {
			answer["cw"] = n.CW
		}
		maps.Copy(answer, n.More)
	}
	f.addWrites(answer, n, key)
	refer := func(name, id string, depth int) {
		if id == "" {
			return
		}
		answer[name+"Id"] = id
		if inner, exists := f.find(id); exists && depth <= noDetails {
			answer[name] = f.note(inner, key, depth)
		}
	}
	if depth < noDetails {
		refer("reply", n.ReplyID, noDetails)
	} else {
		refer("reply", n.ReplyID, depth+1)
	}
	refer("renote", n.RenoteID, depth+1)
	return answer
}
