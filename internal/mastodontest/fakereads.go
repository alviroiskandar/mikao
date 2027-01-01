package mastodontest

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type object = map[string]any

// FakeStatus is a post that a Fake has.
type FakeStatus struct {
	// ID is made up if it is empty, greater than all before.
	ID string `json:"id"`
	// By is the author as in "acct", who is made up if nobody has the name.
	By   string `json:"by"`
	HTML string `json:"html"`
	// ReplyTo, Boosts and Quotes are the ids of others.
	ReplyTo string `json:"replyTo"`
	Boosts  string `json:"boosts"`
	Quotes  string `json:"quotes"`
	// QuoteState is "accepted" if it is empty. The post comes along whatever
	// it is, which a client must not rely on being right.
	QuoteState string `json:"quoteState"`
	// FavouritedBy are users besides those who do so through the API, who come
	// before them: the latest first.
	FavouritedBy []string `json:"favouritedBy"`
	// OnlyFor is the name of the only user who may read it, or empty.
	OnlyFor string `json:"onlyFor"`
	// More has further fields, as Mastodon calls them.
	More object `json:"more"`
}

// FakeUser is a user that a Fake knows. Without one, a name that posts gets a
// plain user.
type FakeUser struct {
	Acct string `json:"acct"`
	// Unknown users are found only by a search that asks their server.
	Unknown bool `json:"unknown"`
	// ASCII is the name with the host as "xn--", for users whose host has
	// other letters. They are found by it, too.
	ASCII string `json:"ascii"`
	// More has further fields of the user, and Relation of how the account
	// that asks stands to them.
	More     object `json:"more"`
	Relation object `json:"relation"`
	// Followers are the names of those who follow the user.
	Followers []string `json:"followers"`
	// EmptyLists are answered in place of the followers, as if hidden.
	EmptyLists bool `json:"emptyLists"`
}

// FakeTag is a popular hashtag, with how many have used it on each day, today
// first.
type FakeTag struct {
	Name     string
	Accounts []string
}

// SetTags sets the popular hashtags, in their order.
func (f *Fake) SetTags(tags ...FakeTag) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads.tags = tags
}

func (f *Fake) popularTags() []object {
	list := []object{}
	for _, tag := range f.reads.tags {
		days := []object{}
		for i, n := range tag.Accounts {
			days = append(days, object{"day": strconv.Itoa(1_800_000_000 - i*86400), "accounts": n, "uses": n})
		}
		list = append(list, object{"name": tag.Name, "url": f.URL + "/tags/" + tag.Name, "history": days})
	}
	return list
}

type fakeReads struct {
	statuses  []FakeStatus // the oldest first
	users     map[string]*FakeUser
	ids       map[string]string // by acct
	lastID    int
	feeds     object
	tagFeeds  object
	preparing bool
	tooLong   bool
	tags      []FakeTag
}

// AddStatuses adds posts and returns their ids.
func (f *Fake) AddStatuses(list ...FakeStatus) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for _, s := range list {
		if s.ID == "" {
			f.reads.lastID++
			s.ID = strconv.Itoa(116_000_000_000_000_000 + f.reads.lastID)
		}
		f.reads.statuses = append(f.reads.statuses, s)
		ids = append(ids, s.ID)
	}
	slices.SortStableFunc(f.reads.statuses, func(a, b FakeStatus) int { return compareIDs(a.ID, b.ID) })
	return ids
}

func compareIDs(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) }

// AddUsers adds users, or changes them.
func (f *Fake) AddUsers(users ...FakeUser) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range users {
		f.reads.users[u.Acct] = &u
	}
}

// SetFeeds says who may read the public timelines: "public", "authenticated"
// or "disabled".
func (f *Fake) SetFeeds(local, remote string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads.feeds = object{"local": local, "remote": remote}
}

// SetTagFeeds is SetFeeds for the timelines of hashtags.
func (f *Fake) SetTagFeeds(local, remote string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads.tagFeeds = object{"local": local, "remote": remote}
}

// SetPreparing makes the home timeline one that is still being made.
func (f *Fake) SetPreparing(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads.preparing = on
}

// SetTooLong makes every thread longer than a client can read.
func (f *Fake) SetTooLong(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads.tooLong = on
}

// Filtered returns what a post says under "filtered" of one filter.
func Filtered(title, action string, contexts ...string) []map[string]any {
	return []map[string]any{{"filter": object{"id": "1", "title": title, "context": contexts, "filter_action": action}}}
}

// userID returns the id of a user, who gets one with the first use.
func (f *Fake) userID(acct string) string {
	if a, ok := f.accounts[acct]; ok {
		return a.ID
	}
	if f.reads.ids[acct] == "" {
		f.reads.ids[acct] = strconv.Itoa(1000 + len(f.reads.ids))
	}
	return f.reads.ids[acct]
}

func (f *Fake) userObject(acct string) object {
	username, _, _ := strings.Cut(acct, "@")
	o := object{
		"id": f.userID(acct), "username": username, "acct": acct, "display_name": "", "url": f.URL + "/@" + acct, "uri": f.URL + "/users/" + acct,
		"avatar": f.URL + "/media/avatar.svg", "header": "", "created_at": "2026-01-02T00:00:00.000Z", "note": "", "fields": []any{}, "emojis": []any{},
	}
	if u := f.reads.users[acct]; u != nil {
		maps.Copy(o, u.More)
	}
	return o
}

func (f *Fake) status(id string) *FakeStatus {
	for i := range f.reads.statuses {
		if f.reads.statuses[i].ID == id {
			return &f.reads.statuses[i]
		}
	}
	return nil
}

func (f *Fake) statusObject(s FakeStatus) object {
	number, _ := strconv.Atoi(s.ID)
	replies := 0
	for _, other := range f.reads.statuses {
		if other.ReplyTo == s.ID {
			replies++
		}
	}
	o := object{
		"id": s.ID, "created_at": time.Date(2026, 12, 28, 8, 0, number%3600, 0, time.UTC), "account": f.userObject(s.By),
		"url": f.URL + "/@" + s.By + "/" + s.ID, "uri": f.URL + "/users/" + s.By + "/statuses/" + s.ID, "in_reply_to_id": nil,
		"visibility": "public", "content": s.HTML, "spoiler_text": "", "sensitive": false, "media_attachments": []any{},
		"mentions": []any{}, "tags": []any{}, "emojis": []any{}, "poll": nil, "reblog": nil, "quote": nil, "filtered": []any{},
		"replies_count": replies, "reblogs_count": 0, "favourites_count": len(s.FavouritedBy), "favourited": false, "reblogged": false,
	}
	if s.ReplyTo != "" {
		o["in_reply_to_id"] = s.ReplyTo
	}
	if original := f.status(s.Boosts); original != nil {
		o["reblog"], o["content"] = f.statusObject(*original), ""
	}
	if s.Quotes != "" {
		quote := object{"state": cmp.Or(s.QuoteState, "accepted"), "quoted_status": nil}
		if quoted := f.status(s.Quotes); quoted != nil {
			quote["quoted_status"] = f.statusObject(*quoted)
		}
		o["quote"] = quote
	}
	maps.Copy(o, s.More)
	f.addWritten(o, s)
	return o
}

func isRead(path string) bool {
	return path == "/api/v2/search" || path == "/api/v2/notifications/policy" || path == "/api/v2/media" ||
		slices.ContainsFunc([]string{"timelines", "statuses", "accounts", "notifications", "markers", "follow_requests", "polls", "media", "preferences", "trends"}, func(part string) bool {
			return strings.HasPrefix(path, "/api/v1/"+part)
		})
}

// read answers whatever takes a token. It returns a status, and an object or a
// list.
func (f *Fake) read(w http.ResponseWriter, r *http.Request) (int, any) {
	grant := f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if grant == nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="Doorkeeper", error="invalid_token"`)
		return http.StatusUnauthorized, object{"error": "x"}
	}
	if !slices.Contains(grant.scopes, scopeOf(r)) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="Doorkeeper", error="insufficient_scope"`)
		return http.StatusForbidden, object{"error": "x"}
	}
	if status, found := f.write(r, grant.name); status != 0 {
		return status, found
	}
	if status, found := f.follow(w, r, grant.name); status != 0 {
		return status, found
	}
	q := r.URL.Query()
	sees := func(s FakeStatus) bool { return s.OnlyFor == "" || s.OnlyFor == grant.name || s.By == grant.name }
	all := slices.DeleteFunc(slices.Clone(f.reads.statuses), func(s FakeStatus) bool { return !sees(s) })
	notFound := object{"error": "Record not found"}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	last := parts[len(parts)-1]

	switch {
	case r.URL.Path == "/api/v1/timelines/home":
		status := http.StatusOK
		if f.reads.preparing {
			status = http.StatusPartialContent
		}
		return status, f.statusPage(w, r, all)
	case r.URL.Path == "/api/v1/timelines/public":
		local := q.Get("local") == "true"
		disabled := func(feed string) bool { return f.reads.feeds[feed] == "disabled" }
		return http.StatusOK, f.statusPage(w, r, slices.DeleteFunc(all, func(s FakeStatus) bool {
			fromHere := !strings.Contains(s.By, "@")
			return s.ReplyTo != "" || s.Boosts != "" || s.OnlyFor != "" || local && !fromHere ||
				fromHere && disabled("local") || !fromHere && disabled("remote")
		}))
	case strings.HasPrefix(r.URL.Path, "/api/v1/timelines/tag/"):
		return http.StatusOK, f.statusPage(w, r, slices.DeleteFunc(all, func(s FakeStatus) bool {
			fromHere := !strings.Contains(s.By, "@")
			return s.Boosts != "" || !strings.Contains(s.HTML, "#"+last+"<") ||
				fromHere && f.reads.tagFeeds["local"] == "disabled" || !fromHere && f.reads.tagFeeds["remote"] == "disabled"
		}))
	case r.URL.Path == "/api/v1/trends/tags":
		return http.StatusOK, f.popularTags()
	case r.URL.Path == "/api/v1/statuses":
		found := []object{}
		for _, s := range all {
			if slices.Contains(q["id[]"], s.ID) {
				found = append(found, f.statusObject(s))
			}
		}
		return http.StatusOK, found
	case parts[0] == "statuses":
		s := f.status(parts[1])
		if s == nil || !sees(*s) {
			return http.StatusNotFound, notFound
		}
		if last == "favourited_by" {
			names := []string{}
			for _, name := range slices.Sorted(maps.Keys(f.writes.favourites)) {
				if by, id, _ := strings.Cut(name, " "); id == s.ID {
					names = append(names, by)
				}
			}
			return http.StatusOK, f.followers(w, r, append(names, s.FavouritedBy...))
		}
		if last == "context" {
			return http.StatusOK, f.thread(*s, all)
		}
		return http.StatusOK, f.statusObject(*s)
	case r.URL.Path == "/api/v1/accounts":
		found := []object{}
		for _, name := range f.knownNames() {
			if slices.Contains(q["id[]"], f.userID(name)) {
				found = append(found, f.userObject(name))
			}
		}
		return http.StatusOK, found
	case r.URL.Path == "/api/v1/accounts/relationships":
		found := []object{}
		for _, id := range q["id[]"] {
			relation := object{"id": id}
			for acct, u := range f.reads.users {
				if f.userID(acct) == id {
					maps.Copy(relation, u.Relation)
				}
			}
			found = append(found, relation)
		}
		return http.StatusOK, found
	case r.URL.Path == "/api/v1/accounts/search":
		found := []object{}
		for _, name := range f.knownNames() {
			if u := f.reads.users[name]; strings.HasPrefix("@"+strings.ToLower(name), strings.ToLower(q.Get("q"))) && (u == nil || !u.Unknown) {
				found = append(found, f.userObject(name))
			}
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		return http.StatusOK, found[:min(len(found), limit)]
	case r.URL.Path == "/api/v1/accounts/lookup", r.URL.Path == "/api/v2/search":
		acct, searches := q.Get("acct"), strings.TrimPrefix(q.Get("q"), "@")
		found := []object{}
		for _, known := range f.knownNames() {
			u := f.reads.users[known]
			if (strings.EqualFold(known, cmp.Or(searches, acct)) || u != nil && u.ASCII != "" && u.ASCII == cmp.Or(searches, acct)) && (searches != "" || u == nil || !u.Unknown) {
				found = append(found, f.userObject(known))
			}
		}
		if searches != "" {
			return http.StatusOK, object{"accounts": found}
		}
		if len(found) == 0 {
			return http.StatusNotFound, notFound
		}
		return http.StatusOK, found[0]
	case parts[0] == "accounts" && len(parts) > 1:
		names := f.knownNames()
		i := slices.IndexFunc(names, func(name string) bool { return f.userID(name) == parts[1] })
		if i < 0 {
			return http.StatusNotFound, notFound
		}
		acct, u := names[i], f.reads.users[names[i]]
		switch last {
		case "statuses":
			return http.StatusOK, f.statusPage(w, r, slices.DeleteFunc(all, func(s FakeStatus) bool {
				to := f.status(s.ReplyTo)
				return s.By != acct || q.Get("exclude_replies") == "true" && to != nil && to.By != acct
			}))
		case "followers", "following":
			found := []object{}
			if u != nil && !u.EmptyLists {
				found = f.followers(w, r, u.Followers)
			}
			return http.StatusOK, found
		}
		return http.StatusOK, f.userObject(acct)
	}
	return 0, nil
}

func (f *Fake) knownNames() []string {
	names := map[string]bool{}
	for name := range f.accounts {
		names[name] = true
	}
	for name := range f.reads.users {
		names[name] = true
	}
	for name := range f.reads.ids {
		names[name] = true
	}
	for _, s := range f.reads.statuses {
		names[s.By] = true
	}
	return slices.Sorted(maps.Keys(names))
}

func limitOf(q url.Values, most int) int {
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit == 0 {
		limit = 20
	}
	return min(limit, most)
}

// statusPage pages like Mastodon: the newest first, whatever is asked for.
func (f *Fake) statusPage(w http.ResponseWriter, r *http.Request, all []FakeStatus) []object {
	q := r.URL.Query()
	limit := limitOf(q, 40)
	if before := q.Get("max_id"); before != "" {
		all = slices.DeleteFunc(all, func(s FakeStatus) bool { return compareIDs(s.ID, before) >= 0 })
	}
	if after := q.Get("min_id"); after != "" {
		all = slices.DeleteFunc(all, func(s FakeStatus) bool { return compareIDs(s.ID, after) <= 0 })
		all = all[:min(len(all), limit)]
	}
	all = all[max(len(all)-limit, 0):]
	found := []object{}
	for _, s := range slices.Backward(all) {
		found = append(found, f.statusObject(s))
	}
	if len(all) > 0 {
		// The host is another one, which no client may believe.
		w.Header().Set("Link", fmt.Sprintf(`<https://elsewhere.example/x?max_id=%s>; rel="next", <https://elsewhere.example/x?min_id=%s>; rel="prev"`, all[0].ID, all[len(all)-1].ID))
	}
	return found
}

// followers pages by cursors that are no ids of users.
func (f *Fake) followers(w http.ResponseWriter, r *http.Request, names []string) []object {
	const first = 5000
	q := r.URL.Query()
	from := 0
	if cursor, err := strconv.Atoi(q.Get("max_id")); err == nil {
		from = first - cursor
	}
	limit := limitOf(q, 80)
	found := []object{}
	for _, name := range names[min(from, len(names)):min(from+limit, len(names))] {
		found = append(found, f.userObject(name))
	}
	if from+limit < len(names) {
		w.Header().Set("Link", fmt.Sprintf(`<%s/x?max_id=%d>; rel="next"`, f.URL, first-from-limit))
	}
	return found
}

// thread has what is around a post, the replies each followed by those to it.
func (f *Fake) thread(s FakeStatus, all []FakeStatus) object {
	ancestors, descendants := []object{}, []object{}
	for up := s; up.ReplyTo != ""; {
		i := slices.IndexFunc(all, func(other FakeStatus) bool { return other.ID == up.ReplyTo })
		if i < 0 {
			break
		}
		up = all[i]
		ancestors = append([]object{f.statusObject(up)}, ancestors...)
	}
	// Those that the account may not see are missing, but not the replies to
	// them.
	var below func(id string)
	below = func(id string) {
		for _, other := range f.reads.statuses {
			if other.ReplyTo != id {
				continue
			}
			if slices.ContainsFunc(all, func(seen FakeStatus) bool { return seen.ID == other.ID }) {
				descendants = append(descendants, f.statusObject(other))
			}
			below(other.ID)
		}
	}
	below(s.ID)
	answer := object{"ancestors": ancestors, "descendants": descendants}
	if f.reads.tooLong {
		answer["padding"] = strings.Repeat("x", 9<<20)
	}
	return answer
}
