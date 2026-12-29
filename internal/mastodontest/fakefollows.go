package mastodontest

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FakeNotification is a notification for whoever uses a Fake.
type FakeNotification struct {
	Type string `json:"type"` // as Mastodon calls it
	// By is who caused it, as in "acct".
	By string `json:"by"`
	// Status is the id of the post that it is about.
	Status string `json:"status"`
	// More has further fields, as Mastodon calls them.
	More object `json:"more"`
	id   int
}

// fakeFollows is what a Fake knows of notifications and of following.
type fakeFollows struct {
	notifications  []FakeNotification // the oldest first
	markers        map[string]int     // by the name of the account
	users, held    int                // what is held back
	holdsOthers    bool               // and of other kinds, by strangers
	requests       []string           // who asks to follow, the latest first
	limit, limited bool               // no more follows, or none today
}

// firstNotification is the id of the first one. The ids of Mastodon count all
// notifications of a server, and do not have the same length.
const firstNotification = 8

// Notify adds notifications and returns their ids.
func (f *Fake) Notify(list ...FakeNotification) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for _, n := range list {
		n.id = firstNotification + len(f.follows.notifications)
		f.follows.notifications = append(f.follows.notifications, n)
		ids = append(ids, strconv.Itoa(n.id))
	}
	return ids
}

// Marker returns the id of the last notification that an account has read, or
// 0. SetMarker is what another program does.
func (f *Fake) Marker(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.follows.markers[name]
}

// SetMarker changes what Marker returns.
func (f *Fake) SetMarker(name string, id int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.follows.markers[name] = id
}

// HoldBack says how many notifications of how many users are held back.
func (f *Fake) HoldBack(users, notifications int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.follows.users, f.follows.held = users, notifications
}

// HoldBackOthers has the settings of the account hold back whatever strangers
// cause.
func (f *Fake) HoldBackOthers() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.follows.holdsOthers = true
}

// AskToFollow has users ask to follow the account.
func (f *Fake) AskToFollow(names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range names {
		f.relate(name, object{"requested_by": true})
		f.follows.requests = append([]string{name}, f.follows.requests...)
	}
}

// Relate changes how the account and a user stand, as Mastodon calls it.
func (f *Fake) Relate(name string, relation map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.relate(name, relation)
}

func (f *Fake) relate(name string, relation object) {
	u := f.reads.users[name]
	if u == nil {
		u = &FakeUser{Acct: name}
		f.reads.users[name] = u
	}
	changed := object{}
	maps.Copy(changed, u.Relation)
	maps.Copy(changed, relation)
	u.Relation = changed
}

// LimitFollows makes the account one that may not follow more users, or that
// has followed too many today.
func (f *Fake) LimitFollows(inAll, today bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.follows.limit, f.follows.limited = inAll, today
}

// Narrow makes a token, and the application that got it, one for these scopes
// only, as if mikao had asked for no more.
func (f *Fake) Narrow(token string, scopes ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens[token].scopes, f.tokens[token].app.scopes = scopes, scopes
}

// scopeOf returns the scope that a call takes.
func scopeOf(r *http.Request) string {
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/api/v2/")
	part, rest, _ := strings.Cut(path, "/")
	changes := r.Method != http.MethodGet
	switch {
	case strings.HasSuffix(rest, "/favourite"), strings.HasSuffix(rest, "/unfavourite"):
		return "write:favourites"
	case part == "media":
		return "write:media" // for reading, too
	case part == "statuses" && changes, part == "polls" && changes:
		return "write:statuses"
	case part == "notifications":
		return "read:notifications"
	case part == "markers" && changes:
		return "write:statuses" // and not that for notifications
	case part == "markers", part == "statuses", part == "timelines", part == "accounts" && strings.HasSuffix(rest, "/statuses"):
		return "read:statuses"
	case changes:
		return "write:follows"
	case part == "follow_requests", rest == "relationships":
		return "read:follows"
	case part == "search":
		return "read:search"
	}
	return "read:accounts"
}

// follow answers about notifications and following. Its status is 0 for a call
// that is about something else.
func (f *Fake) follow(w http.ResponseWriter, r *http.Request, name string) (int, any) {
	q, s := r.URL.Query(), &f.follows
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	switch {
	case r.URL.Path == "/api/v1/notifications":
		return http.StatusOK, f.notificationPage(w, r)
	case r.URL.Path == "/api/v1/notifications/unread_count":
		unread := 0
		for _, n := range s.notifications {
			if n.id > s.markers[name] {
				unread++
			}
		}
		return http.StatusOK, object{"count": min(unread, 100)}
	case r.URL.Path == "/api/v2/notifications/policy":
		strangers := "accept"
		if s.holdsOthers {
			strangers = "filter"
		}
		return http.StatusOK, object{
			"for_not_following": strangers, "for_limited_accounts": "filter",
			"summary": object{"pending_requests_count": s.users, "pending_notifications_count": s.held},
		}
	case r.URL.Path == "/api/v1/markers":
		if r.Method == http.MethodPost {
			s.markers[name], _ = strconv.Atoi(r.PostFormValue("notifications[last_read_id]"))
		} else if !slices.Contains(q["timeline[]"], "notifications") {
			return http.StatusOK, object{}
		}
		if s.markers[name] == 0 {
			return http.StatusOK, object{}
		}
		return http.StatusOK, object{"notifications": object{"last_read_id": strconv.Itoa(s.markers[name]), "version": 1}}
	case r.URL.Path == "/api/v1/follow_requests":
		return http.StatusOK, f.followers(w, r, s.requests)
	case r.Method == http.MethodPost && len(parts) == 3:
		return f.changeRelation(w, parts[0], parts[1], parts[2], name)
	}
	return 0, nil
}

func (f *Fake) notificationPage(w http.ResponseWriter, r *http.Request) []object {
	q, found := r.URL.Query(), []object{}
	limit := limitOf(q, 80)
	before, _ := strconv.Atoi(q.Get("max_id"))
	after, _ := strconv.Atoi(q.Get("min_id"))
	all := slices.DeleteFunc(slices.Clone(f.follows.notifications), func(n FakeNotification) bool {
		return before != 0 && n.id >= before || n.id <= after
	})
	if after != 0 {
		all = all[:min(len(all), limit)]
	}
	all = all[max(len(all)-limit, 0):]
	for _, n := range slices.Backward(all) {
		found = append(found, f.notificationObject(n))
	}
	if len(all) > 0 { // also on the last page
		w.Header().Set("Link", `<https://elsewhere.example/x?max_id=`+strconv.Itoa(all[0].id)+`>; rel="next"`)
	}
	return found
}

func (f *Fake) notificationObject(n FakeNotification) object {
	o := object{
		"id": strconv.Itoa(n.id), "type": n.Type, "created_at": time.Date(2026, 12, 28, 9, 0, n.id, 0, time.UTC),
		"group_key": "ungrouped", "account": f.userObject(n.By),
	}
	if s := f.status(n.Status); s != nil {
		o["status"] = f.statusObject(*s)
	}
	maps.Copy(o, n.More)
	return o
}

// changeRelation follows, unfollows and answers requests. mine is the name of
// the account.
func (f *Fake) changeRelation(w http.ResponseWriter, part, id, what, mine string) (int, any) {
	names := f.knownNames()
	i := slices.IndexFunc(names, func(name string) bool { return f.userID(name) == id })
	if i < 0 {
		return http.StatusNotFound, object{"error": "Record not found"}
	}
	name, answer := names[i], object{"id": id}
	f.relate(name, nil)
	u := f.reads.users[name]
	is := func(what string) bool { yes, _ := u.Relation[what].(bool); return yes }
	refuse := func(status int) (int, any) { return status, object{"error": "Nein."} } // in any language
	if part == "follow_requests" {
		if !is("requested_by") {
			return refuse(http.StatusNotFound)
		}
		f.follows.requests = slices.DeleteFunc(f.follows.requests, func(other string) bool { return other == name })
		f.relate(name, object{"requested_by": false, "followed_by": what == "authorize"})
		return http.StatusOK, answer
	}
	switch {
	case what == "unfollow":
		f.relate(name, object{"following": false, "requested": false})
	case what != "follow":
		return 0, nil
	case name == mine, is("blocking"), is("blocked_by"), is("domain_blocking"), u.More["moved"] != nil:
		return refuse(http.StatusForbidden)
	case is("following"), is("requested"):
	case f.follows.limited:
		w.Header().Set("X-RateLimit-Reset", time.Now().Add(5*time.Hour).Format(time.RFC3339Nano))
		return refuse(http.StatusTooManyRequests)
	case f.follows.limit:
		return refuse(http.StatusUnprocessableEntity)
	default:
		asks := u.More["locked"] == true || strings.Contains(name, "@")
		f.relate(name, object{"following": !asks, "requested": asks})
		if u.More["locked"] != true {
			answer["following"], answer["requested"] = true, false // though the other server has not said so
			return http.StatusOK, answer
		}
	}
	maps.Copy(answer, f.reads.users[name].Relation)
	return http.StatusOK, answer
}
