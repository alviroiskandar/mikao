package misskeytest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // for DecodeConfig
	_ "image/png"  // for DecodeConfig
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FakePost is a note that was posted through the API of a Fake.
type FakePost struct {
	ID string `json:"id"`
	// By is the name of the account.
	By         string `json:"by"`
	Text       string `json:"text"`
	CW         string `json:"cw"`
	Visibility string `json:"visibility"`
	// VisibleUserIDs are the recipients of a direct note.
	VisibleUserIDs []string  `json:"visibleUserIds"`
	LocalOnly      bool      `json:"localOnly"`
	SearchableBy   string    `json:"searchableBy,omitempty"`
	ReplyID        string    `json:"replyId"`
	RenoteID       string    `json:"renoteId"`
	FileIDs        []string  `json:"fileIds"`
	Poll           *FakePoll `json:"poll"`
}

// FakePoll is the poll of a FakePost.
type FakePoll struct {
	Choices   []string `json:"choices"`
	Multiple  bool     `json:"multiple"`
	ExpiresAt *int64   `json:"expiresAt"`
}

// FakeFile is a file in the drive of an account.
type FakeFile struct {
	ID        string `json:"id"`
	By        string `json:"by"`
	Name      string `json:"name"`
	Comment   string `json:"comment"`
	Sensitive bool   `json:"sensitive"`
	Size      int    `json:"size"`
	Type      string `json:"type"`
}

// fakeWrites is the part of a Fake that changes something, under its lock.
type fakeWrites struct {
	posts []FakePost
	files []FakeFile
	// contents has what was uploaded, by the id of the file.
	contents map[string][]byte
	// reactions has the one of each account, by note and by name.
	reactions map[string]map[string]string
	// votes has the choices of each account, by note and by name.
	votes map[string]map[string][]int
	// emojiDetails has further fields of the emoji, as Misskey calls them.
	emojiDetails map[string]map[string]any
	limits       map[string]int
}

// Posts returns the notes that were posted through the API, the oldest
// first. Deleted ones are among them.
func (f *Fake) Posts() []FakePost {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.posts)
}

// Files returns the files that were uploaded, the oldest first.
func (f *Fake) Files() []FakeFile {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.files)
}

// ServeFile answers with a picture that was uploaded.
func (f *Fake) ServeFile(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	content, found := f.contents[r.PathValue("id")]
	f.mu.Unlock()
	if !found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(content))
	_, _ = w.Write(content)
}

// SetEmojiDetails gives an emoji further fields, as Misskey calls them.
func (f *Fake) SetEmojiDetails(name string, details map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.emojiDetails == nil {
		f.emojiDetails = map[string]map[string]any{}
	}
	f.emojiDetails[name] = details
}

// SetLimits changes the limits that the server tells, in characters and
// bytes. It enforces neither. Without a call it tells none.
func (f *Fake) SetLimits(text, file int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limits = map[string]int{"maxNoteTextLength": text, "maxFileSize": file}
}

func (f *Fake) meta() map[string]any {
	answer := map[string]any{"version": "2026.12.1", "uri": f.URL}
	for name, limit := range f.limits {
		answer[name] = limit
	}
	return answer
}

func (f *Fake) emojiList() []map[string]any {
	list := []map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(f.emojis)) {
		emoji := map[string]any{"name": name, "url": f.emojis[name]}
		maps.Copy(emoji, f.emojiDetails[name])
		list = append(list, emoji)
	}
	return list
}

// writePermissions has the endpoints that change something with a note or
// a file, and what they need.
var writePermissions = map[string]string{
	"notes/create":           "write:notes",
	"notes/delete":           "write:notes",
	"notes/reactions/create": "write:reactions",
	"notes/reactions/delete": "write:reactions",
	"notes/polls/vote":       "write:votes",
	uploadEndpoint:           "write:drive",
	"drive/files/update":     "write:drive",
}

const uploadEndpoint = "drive/files/create"

type writeParams struct {
	NoteID      string
	Reaction    string
	Choice      *int
	FileID      string
	Comment     *string
	IsSensitive bool
}

// write does what one of writePermissions is for. It returns the status
// and code of an error, or a status below 300.
func (f *Fake) write(endpoint string, r *http.Request, body []byte, key *FakeKey) (answer any, status int, code string) {
	refuse := func(code string) (any, int, string) { return nil, http.StatusBadRequest, code }
	if !slices.Contains(key.Permissions, writePermissions[endpoint]) {
		return nil, http.StatusForbidden, "PERMISSION_DENIED"
	}
	if endpoint == uploadEndpoint {
		file, content, err := readUpload(r.Header.Get("Content-Type"), body)
		if err != nil {
			f.problem("a broken upload: %v", err)
			return refuse("")
		}
		file.ID, file.By = fmt.Sprintf("f%05d", len(f.files)+1), key.Username
		f.files = append(f.files, file)
		if f.contents == nil {
			f.contents = map[string][]byte{}
		}
		f.contents[file.ID] = content
		return f.file(file), http.StatusOK, ""
	}
	if endpoint == "notes/create" {
		var post FakePost
		if json.Unmarshal(body, &post) != nil || post.Visibility == "" {
			return refuse("INVALID_PARAM")
		}
		return f.create(post, key)
	}

	var params writeParams
	if json.Unmarshal(body, &params) != nil {
		return refuse("INVALID_PARAM")
	}
	if endpoint == "drive/files/update" {
		i := slices.IndexFunc(f.files, func(file FakeFile) bool { return file.ID == params.FileID && file.By == key.Username })
		if i < 0 {
			return refuse("NO_SUCH_FILE")
		}
		f.files[i].Comment, f.files[i].Sensitive = "", params.IsSensitive
		if params.Comment != nil {
			f.files[i].Comment = *params.Comment
		}
		return f.file(f.files[i]), http.StatusOK, ""
	}
	if params.NoteID == "" {
		return refuse("INVALID_PARAM")
	}
	note, exists := f.find(params.NoteID)
	if !exists {
		return refuse("NO_SUCH_NOTE")
	}
	done := func() (any, int, string) { return nil, http.StatusNoContent, "" }
	switch endpoint {
	case "notes/delete":
		// Misskey lets moderators delete the notes of others, which the
		// fake does for everybody: mikao must not rely on a refusal.
		f.deleteNote(note.ID)
		return done()
	case "notes/reactions/create":
		if params.Reaction == "" {
			return refuse("INVALID_PARAM")
		}
		reaction := params.Reaction
		if name := strings.Trim(reaction, ":"); name != reaction {
			if reaction = ":" + strings.TrimSuffix(name, "@.") + "@.:"; f.emojis[strings.TrimSuffix(name, "@.")] == "" {
				reaction = heart
			}
		}
		if note.More["reactionAcceptance"] == "likeOnly" {
			reaction = heart
		}
		if f.reactions[note.ID][key.Username] == reaction {
			return refuse("ALREADY_REACTED")
		}
		if f.reactions == nil {
			f.reactions = map[string]map[string]string{}
		}
		if f.reactions[note.ID] == nil {
			f.reactions[note.ID] = map[string]string{}
		}
		f.reactions[note.ID][key.Username] = reaction
		f.streamChange(note.ID, "reacted", key)
		return done()
	case "notes/reactions/delete":
		if f.reactions[note.ID][key.Username] == "" {
			return refuse("NOT_REACTED")
		}
		delete(f.reactions[note.ID], key.Username)
		f.streamChange(note.ID, "unreacted", key)
		return done()
	default: // notes/polls/vote
		return f.vote(note, params.Choice, key)
	}
}

const heart = "\u2764"

func (f *Fake) vote(note FakeNote, choice *int, key *FakeKey) (answer any, status int, code string) {
	poll, _ := note.More["poll"].(map[string]any)
	switch votes := f.votes[note.ID][key.Username]; {
	case choice == nil:
		return nil, http.StatusBadRequest, "INVALID_PARAM"
	case poll == nil:
		return nil, http.StatusBadRequest, "NO_POLL"
	case slices.Contains(votes, *choice), len(votes) > 0 && poll["multiple"] != true:
		return nil, http.StatusBadRequest, "ALREADY_VOTED"
	}
	if f.votes == nil {
		f.votes = map[string]map[string][]int{}
	}
	if f.votes[note.ID] == nil {
		f.votes[note.ID] = map[string][]int{}
	}
	f.votes[note.ID][key.Username] = append(f.votes[note.ID][key.Username], *choice)
	f.streamChange(note.ID, "pollVoted", key)
	return nil, http.StatusNoContent, ""
}

// create makes a note as Misskey does, but for what it changes in the
// visibility.
func (f *Fake) create(post FakePost, key *FakeKey) (answer any, status int, code string) {
	for _, id := range []string{post.ReplyID, post.RenoteID} {
		if _, exists := f.find(id); id != "" && !exists {
			return nil, http.StatusBadRequest, map[bool]string{true: "NO_SUCH_REPLY_TARGET", false: "NO_SUCH_RENOTE_TARGET"}[id == post.ReplyID]
		}
	}
	more := map[string]any{"visibility": post.Visibility, "localOnly": post.LocalOnly && !slices.Contains(f.ignoring, "localOnly")}
	if post.Visibility == "specified" {
		more["visibleUserIds"] = post.VisibleUserIDs
	}
	if len(post.FileIDs) > 0 {
		files := []any{}
		for _, id := range post.FileIDs {
			i := slices.IndexFunc(f.files, func(file FakeFile) bool { return file.ID == id && file.By == key.Username })
			if i < 0 {
				return nil, http.StatusBadRequest, "NO_SUCH_FILE"
			}
			files = append(files, f.file(f.files[i]))
		}
		more["files"], more["fileIds"] = files, post.FileIDs
	}
	if post.Poll != nil {
		choices := []any{}
		for _, text := range post.Poll.Choices {
			choices = append(choices, map[string]any{"text": text, "votes": 0, "isVoted": false})
		}
		poll := map[string]any{"choices": choices, "multiple": post.Poll.Multiple}
		if post.Poll.ExpiresAt != nil {
			poll["expiresAt"] = time.UnixMilli(*post.Poll.ExpiresAt).UTC()
		}
		more["poll"], more["hasPoll"] = poll, true
	}
	maps.Copy(more, f.making)
	note := FakeNote{By: key.Username, Text: post.Text, CW: post.CW, ReplyID: post.ReplyID, RenoteID: post.RenoteID, More: more, posted: true}
	note.ID = f.addNote(note)
	post.ID, post.By = note.ID, key.Username
	f.posts = append(f.posts, post)
	return map[string]any{"createdNote": f.note(note, key, 0)}, http.StatusOK, ""
}

// addWrites adds to a note what accounts did with it.
func (f *Fake) addWrites(answer map[string]any, n FakeNote, key *FakeKey) {
	if of := f.reactions[n.ID]; len(of) > 0 {
		counts := maps.Clone(n.Reactions)
		if counts == nil {
			counts = map[string]int{}
		}
		for _, reaction := range of {
			counts[reaction]++
		}
		answer["reactions"] = counts
		if mine := of[key.Username]; mine != "" {
			answer["myReaction"] = mine
		}
	}
	poll, _ := answer["poll"].(map[string]any)
	votes := f.votes[n.ID]
	if poll == nil || len(votes) == 0 {
		return
	}
	// Copies: these are the values of the note itself. Notes from tests
	// have other types than those that were posted.
	encoded, _ := json.Marshal(poll)
	poll = map[string]any{}
	_ = json.Unmarshal(encoded, &poll)
	choices, _ := poll["choices"].([]any)
	for name, chosen := range votes {
		for _, i := range chosen {
			if i < 0 || i >= len(choices) {
				continue
			}
			choice, _ := choices[i].(map[string]any)
			count, _ := choice["votes"].(float64)
			choice["votes"] = count + 1
			if name == key.Username {
				choice["isVoted"] = true
			}
		}
	}
	answer["poll"] = poll
}

func (f *Fake) file(file FakeFile) map[string]any {
	url := f.URL + "/media/avatar.svg"
	if _, _, err := image.DecodeConfig(bytes.NewReader(f.contents[file.ID])); err == nil {
		url = f.URL + "/media/files/" + file.ID
	}
	answer := map[string]any{
		"id": file.ID, "name": file.Name, "type": file.Type, "size": file.Size, "isSensitive": file.Sensitive,
		"url": url, "thumbnailUrl": url, "comment": nil,
	}
	if file.Comment != "" {
		answer["comment"] = file.Comment
	}
	return answer
}

func readUpload(contentType string, body []byte) (file FakeFile, uploaded []byte, err error) {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return file, nil, err
	}
	form := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			return file, uploaded, nil
		}
		if err != nil {
			return file, nil, err
		}
		content, err := io.ReadAll(part)
		if err != nil {
			return file, nil, err
		}
		switch part.FormName() {
		case "name":
			file.Name = string(content)
		case "comment":
			file.Comment = string(content)
		case "isSensitive":
			file.Sensitive, _ = strconv.ParseBool(string(content))
		case "file":
			file.Size, file.Type = len(content), http.DetectContentType(content)
			uploaded = content
		}
	}
}
