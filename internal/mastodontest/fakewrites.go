package mastodontest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// fakeWrites is what a Fake knows of posting.
type fakeWrites struct {
	posted      []FakePost
	keys        map[string]string // the id of the post, by the key
	files       map[string]*FakeFile
	favourites  map[string]bool // by "name id"
	preferences object
	limits      object
	emojis      []object
	// What the server does otherwise than asked.
	visibility  string
	namesFreely bool
	forgetsKeys bool
	slowFiles   bool
	uploadAge   time.Duration
}

// FakePost is a post, or a boost, that a Fake was asked to make.
type FakePost struct {
	ID string
	// By is who has posted it, and Key the header Idempotency-Key.
	By, Key string
	// Params is all that the request had.
	Params map[string]any
}

// FakeFile is a file that somebody has uploaded.
type FakeFile struct {
	By, Name, Type, Description string
	Size                        int
	// Ready is false as long as the server works on it, and Failed means that
	// it could not.
	Ready, Failed bool
	// Status is the id of the post that has it, or empty.
	Status string
}

func defaultLimits() object {
	return object{
		"statuses": object{"max_characters": 500, "max_media_attachments": 4, "characters_reserved_per_url": 23},
		"polls":    object{"max_options": 4, "max_characters_per_option": 50, "min_expiration": 300, "max_expiration": 2629746},
		"media_attachments": object{
			"description_limit": 1500, "image_size_limit": 16 << 20, "video_size_limit": 99 << 20, "supported_mime_types": []string{"image/png", "video/mp4"},
		},
	}
}

func (f *Fake) configuration() object {
	all := maps.Clone(f.writes.limits)
	all["timelines_access"] = object{"live_feeds": f.reads.feeds, "hashtag_feeds": f.reads.tagFeeds}
	all["urls"] = object{"streaming": cmp.Or(f.streams.address, "ws://"+f.Host)}
	return all
}

// SetLimits replaces what the server says that a post may have, in one of the
// parts "statuses", "polls" and "media_attachments".
func (f *Fake) SetLimits(part string, limits map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.limits[part] = limits
}

// SetPreferences changes the settings of the account for new posts.
func (f *Fake) SetPreferences(visibility string, sensitive bool, language string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.preferences = object{
		"posting:default:visibility": visibility, "posting:default:sensitive": sensitive, "posting:default:language": language,
	}
}

// SetEmojis changes the custom emoji of the server.
func (f *Fake) SetEmojis(names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.emojis = []object{}
	for _, name := range names {
		f.writes.emojis = append(f.writes.emojis, object{
			"shortcode": name, "url": f.URL + "/media/" + name + ".png", "category": "Blobs", "visible_in_picker": name != "hidden",
		})
	}
}

// PostAs makes the server give every post this visibility, whatever it was
// asked for, or the right one if it is empty.
func (f *Fake) PostAs(visibility string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.visibility = visibility
}

// IgnoreAllowedMentions makes the server one that does not know this, and
// posts to whomever a text names.
func (f *Fake) IgnoreAllowedMentions() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.namesFreely = true
}

// ForgetKeys makes the server lose each Idempotency-Key at once.
func (f *Fake) ForgetKeys() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.forgetsKeys = true
}

// SetSlowFiles makes the server work on each new file until FinishFiles.
func (f *Fake) SetSlowFiles(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.slowFiles = on
}

// FinishFiles ends the work on all files, which can fail.
func (f *Fake) FinishFiles(ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, file := range f.writes.files {
		if !file.Ready {
			file.Ready, file.Failed = ok, !ok
		}
	}
}

// UploadedBefore makes the ids of new files those of files that are so old.
func (f *Fake) UploadedBefore(age time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes.uploadAge = age
}

// ForgetFiles deletes all files that no post has, as Mastodon does after a day.
func (f *Fake) ForgetFiles() {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.DeleteFunc(f.writes.files, func(_ string, file *FakeFile) bool { return file.Status == "" })
}

// Files returns the files by their ids.
func (f *Fake) Files() map[string]FakeFile {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := map[string]FakeFile{}
	for id, file := range f.writes.files {
		all[id] = *file
	}
	return all
}

// Posted returns the posts and boosts that were made, the first one first.
func (f *Fake) Posted() []FakePost {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.writes.posted)
}

// Exists reports whether there is a post with an id.
func (f *Fake) Exists(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status(id) != nil
}

// DeleteStatus deletes a post.
func (f *Fake) DeleteStatus(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteStatus(id)
}

func (f *Fake) deleteStatus(id string) {
	f.reads.statuses = slices.DeleteFunc(f.reads.statuses, func(s FakeStatus) bool { return s.ID == id || s.Boosts == id })
}

// addWritten adds what the account has done with a post.
func (f *Fake) addWritten(o object, s FakeStatus) {
	count := func(what string, n int) {
		before, _ := o[what].(int)
		o[what] = before + n
	}
	for key := range f.writes.favourites {
		if name, id, _ := strings.Cut(key, " "); id == s.ID {
			count("favourites_count", 1)
			o["favourited"] = o["favourited"] == true || name == f.viewer
		}
	}
	if poll, ok := o["poll"].(object); ok && s.By == f.viewer {
		poll = maps.Clone(poll)
		poll["voted"] = true
		o["poll"] = poll
	}
	for _, p := range f.writes.posted {
		if p.Params["reblog"] == s.ID && f.status(p.ID) != nil {
			count("reblogs_count", 1)
			o["reblogged"] = o["reblogged"] == true || p.By == f.viewer
		}
	}
}

func (f *Fake) fileObject(id string) object {
	file := f.writes.files[id]
	o := object{"id": id, "type": file.Type, "description": file.Description, "url": nil, "preview_url": nil, "meta": object{}}
	if file.Ready {
		o["url"] = f.URL + "/media/" + id + "-" + file.Name
	}
	return o
}

var fakeMention = regexp.MustCompile(`(^|[^=/\w])@(\w+(?:@[\w.-]*\w)?)`)

// write answers what changes posts and files. Its status is 0 for a call that
// is about something else.
func (f *Fake) write(r *http.Request, name string) (int, any) {
	f.viewer = name
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/api/v2/")
	parts := strings.Split(path, "/")
	refuse := func(status int) (int, any) { return status, object{"error": "Nein."} } // in any language
	switch {
	case path == "preferences":
		return http.StatusOK, f.writes.preferences
	case parts[0] == "media":
		return f.media(r, parts, name)
	case r.Method == http.MethodPost && path == "statuses":
		return f.post(r, name)
	case r.Method == http.MethodPost && parts[0] == "polls" && len(parts) == 3:
		return f.vote(r, parts[1], name)
	case parts[0] != "statuses" || r.Method == http.MethodGet || len(parts) < 2:
		return 0, nil
	}
	s := f.status(parts[1])
	if s == nil || s.OnlyFor != "" && s.OnlyFor != name && s.By != name {
		return refuse(http.StatusNotFound)
	}
	if r.Method == http.MethodDelete {
		if s.By != name {
			return refuse(http.StatusNotFound)
		}
		o := f.statusObject(*s)
		f.deleteStatus(s.ID)
		return http.StatusOK, o
	}
	mark := name + " " + s.ID
	switch parts[2] {
	case "favourite":
		f.writes.favourites[mark] = true
	case "unfavourite":
		delete(f.writes.favourites, mark)
	case "reblog":
		for _, other := range f.reads.statuses {
			if other.By == name && other.Boosts == s.ID {
				return http.StatusOK, f.statusObject(other)
			}
		}
		return http.StatusOK, f.make(FakeStatus{By: name, Boosts: s.ID}, FakePost{
			By: name, Params: object{"visibility": r.PostFormValue("visibility"), "reblog": s.ID},
		})
	case "unreblog":
		f.reads.statuses = slices.DeleteFunc(f.reads.statuses, func(other FakeStatus) bool { return other.By == name && other.Boosts == parts[1] })
		s = f.status(parts[1])
	default:
		return 0, nil
	}
	return http.StatusOK, f.statusObject(*s)
}

// make adds a post that was asked for.
func (f *Fake) make(s FakeStatus, p FakePost) object {
	f.reads.lastID++
	s.ID = strconv.Itoa(117_000_000_000_000_000 + f.reads.lastID)
	if s.More == nil {
		s.More = object{}
	}
	s.More["visibility"] = p.Params["visibility"]
	if f.writes.visibility != "" {
		s.More["visibility"] = f.writes.visibility
	}
	f.reads.statuses = append(f.reads.statuses, s)
	p.ID = s.ID
	f.writes.posted = append(f.writes.posted, p)
	return f.statusObject(s)
}

func (f *Fake) post(r *http.Request, name string) (int, any) {
	refuse := func(status int, why string) (int, any) { return status, object{"error": why} }
	var params object
	data, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(data, &params) != nil {
		return refuse(http.StatusBadRequest, "no JSON")
	}
	key := r.Header.Get("Idempotency-Key")
	if id := f.writes.keys[name+" "+key]; key != "" && id != "" {
		if s := f.status(id); s != nil {
			return http.StatusOK, f.statusObject(*s)
		}
		return refuse(http.StatusNotFound, "gone")
	}
	text, _ := params["status"].(string)
	texts := func(name string) (list []string) {
		all, _ := params[name].([]any)
		for _, one := range all {
			list = append(list, fmt.Sprint(one))
		}
		return list
	}
	text1 := func(name string) string { text, _ := params[name].(string); return text }
	files := texts("media_ids")
	limits, _ := f.writes.limits["statuses"].(object)
	most, _ := limits["max_characters"].(int)
	if utf8.RuneCountInString(text) > most+200 || text == "" && len(files) == 0 && text1("quoted_status_id") == "" {
		return refuse(http.StatusUnprocessableEntity, "the text")
	}
	for _, id := range files {
		if file := f.writes.files[id]; file == nil || file.By != name || file.Status != "" || !file.Ready {
			return refuse(http.StatusUnprocessableEntity, "a file")
		}
	}
	for _, field := range []string{"in_reply_to_id", "quoted_status_id"} {
		if id := text1(field); id != "" && f.status(id) == nil {
			return refuse(http.StatusNotFound, "another post")
		}
	}

	mentions, unexpected := []object{}, []object{}
	allowed, isLimited := params["allowed_mentions"]
	known := f.knownNames()
	for _, found := range fakeMention.FindAllStringSubmatch(text, -1) {
		i := slices.IndexFunc(known, func(name string) bool { return strings.EqualFold(name, found[2]) })
		if i < 0 {
			continue
		}
		user := f.userObject(known[i])
		if slices.ContainsFunc(mentions, func(m object) bool { return m["id"] == user["id"] }) {
			continue
		}
		mentions = append(mentions, user)
		if list, _ := allowed.([]any); isLimited && !slices.Contains(list, user["id"]) {
			unexpected = append(unexpected, user)
		}
	}
	if len(unexpected) > 0 && !f.writes.namesFreely {
		return http.StatusUnprocessableEntity, object{"error": "Nein.", "unexpected_accounts": unexpected}
	}

	s := FakeStatus{
		By: name, HTML: "<p>" + html.EscapeString(text) + "</p>", ReplyTo: text1("in_reply_to_id"), Quotes: text1("quoted_status_id"),
		More: object{"mentions": mentions, "spoiler_text": params["spoiler_text"], "sensitive": params["sensitive"], "language": params["language"]},
	}
	attached := []object{}
	for _, id := range files {
		attached = append(attached, f.fileObject(id))
	}
	s.More["media_attachments"] = attached
	if poll, ok := params["poll"].(map[string]any); ok {
		options := []any{}
		all, _ := poll["options"].([]any)
		for _, title := range all {
			options = append(options, object{"title": title, "votes_count": 0})
		}
		seconds, _ := poll["expires_in"].(float64)
		s.More["poll"] = object{
			"id": strconv.Itoa(700 + len(f.writes.posted)), "multiple": poll["multiple"], "options": options,
			"expires_at": time.Now().Add(time.Duration(seconds) * time.Second),
		}
	}
	made := f.make(s, FakePost{By: name, Key: key, Params: params})
	id, _ := made["id"].(string)
	for _, file := range files {
		f.writes.files[file].Status = id
	}
	if key != "" && !f.writes.forgetsKeys {
		f.writes.keys[name+" "+key] = id
	}
	return http.StatusOK, made
}

func (f *Fake) media(r *http.Request, parts []string, name string) (int, any) {
	if r.Method == http.MethodPost {
		upload, header, err := r.FormFile("file")
		if err != nil {
			return http.StatusUnprocessableEntity, object{"error": "no file"}
		}
		data, _ := io.ReadAll(upload)
		sort := map[string]string{"mp4": "video", "wav": "audio", "txt": ""}
		kind, known := sort[header.Filename[strings.LastIndex(header.Filename, ".")+1:]]
		if !known {
			kind = "image"
		} else if kind == "" {
			return http.StatusUnprocessableEntity, object{"error": "this type"}
		}
		at := time.Now().Add(-f.writes.uploadAge).UnixMilli()
		id := strconv.FormatInt(at<<16+int64(len(f.writes.files)), 10)
		f.writes.files[id] = &FakeFile{
			By: name, Name: header.Filename, Type: kind, Description: r.FormValue("description"), Size: len(data), Ready: !f.writes.slowFiles,
		}
		if f.writes.slowFiles {
			return http.StatusAccepted, f.fileObject(id)
		}
		return http.StatusOK, f.fileObject(id)
	}
	file := f.writes.files[parts[len(parts)-1]]
	switch {
	case file == nil || file.Status != "" || file.By != name:
		return http.StatusNotFound, object{"error": "Record not found"}
	case file.Failed:
		return http.StatusUnprocessableEntity, object{"error": "failed"}
	case r.Method == http.MethodPut:
		file.Description = r.PostFormValue("description")
	}
	if !file.Ready {
		return http.StatusPartialContent, f.fileObject(parts[1])
	}
	return http.StatusOK, f.fileObject(parts[1])
}

func (f *Fake) vote(r *http.Request, id, name string) (int, any) {
	var params struct {
		Choices []int `json:"choices"`
	}
	refused := object{"error": "Nein."}
	if json.NewDecoder(r.Body).Decode(&params) != nil {
		return http.StatusBadRequest, refused
	}
	for i := range f.reads.statuses {
		s := &f.reads.statuses[i]
		poll, _ := s.More["poll"].(object)
		if poll["id"] != id {
			continue
		}
		options, _ := poll["options"].([]any)
		voted, _ := poll["own_votes"].([]int)
		beyond := func(choice int) bool { return choice >= len(options) }
		if s.By == name || slices.ContainsFunc(params.Choices, beyond) || len(voted) > 0 && poll["multiple"] != true ||
			slices.ContainsFunc(params.Choices, func(choice int) bool { return slices.Contains(voted, choice) }) {
			return http.StatusUnprocessableEntity, refused
		}
		changed := maps.Clone(poll)
		changed["own_votes"], changed["voted"] = append(slices.Clone(voted), params.Choices...), true
		s.More["poll"] = changed
		return http.StatusOK, changed
	}
	return http.StatusNotFound, refused
}
