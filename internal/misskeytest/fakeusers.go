package misskeytest

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// FakeUser is a user of a Fake. A user whom nobody has added exists too,
// with nothing special about them. The id of each is "id" and the name.
type FakeUser struct {
	Username string `json:"username"`
	// Host is their server if it is another one. Such a user approves
	// followers later, as Misskey has to ask the other server.
	Host string `json:"host"`
	// Locked users approve their followers.
	Locked bool `json:"locked"`
	// Missing makes a user unknown.
	Missing bool `json:"missing"`
	// More has further fields of the profile, as Misskey calls them.
	More map[string]any `json:"more"`
}

// fakeRelation says that one user follows another, or asks to.
type fakeRelation struct{ id, from, to string }

// fakeUsers is the part of a Fake that has the users, under its lock.
type fakeUsers struct {
	users    []FakeUser
	follows  []fakeRelation // in the order of their ids
	requests []fakeRelation
	related  int
}

// AddUsers makes users, in place of those with the same names.
func (f *Fake) AddUsers(users ...FakeUser) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range users {
		f.users = slices.DeleteFunc(f.users, func(old FakeUser) bool { return old.Username == u.Username })
		f.users = append(f.users, u)
	}
}

// AddFollow has a user follow another one. Both are given by name.
func (f *Fake) AddFollow(from, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.relate(&f.follows, "id"+from, "id"+to)
}

// AddFollowRequest has a user ask to follow another one.
func (f *Fake) AddFollowRequest(from, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.relate(&f.requests, "id"+from, "id"+to)
	f.streamAccount("id" + to)
}

func (f *Fake) relate(list *[]fakeRelation, from, to string) {
	f.related++
	*list = append(*list, fakeRelation{fmt.Sprintf("f%05d", f.related), from, to})
}

func related(list []fakeRelation, from, to string) bool {
	return slices.ContainsFunc(list, func(r fakeRelation) bool { return r.from == from && r.to == to })
}

// unrelate removes a relation and reports whether there was one.
func unrelate(list *[]fakeRelation, from, to string) bool {
	before := len(*list)
	*list = slices.DeleteFunc(*list, func(r fakeRelation) bool { return r.from == from && r.to == to })
	return len(*list) < before
}

// userEndpoints has the endpoints that answerUsers answers, with the
// permissions they need.
var userEndpoints = map[string]string{
	"users/show":                        "",
	"users/search-by-username-and-host": "",
	"users/followers":                   "",
	"users/following":                   "",
	"following/create":                  "write:following",
	"following/delete":                  "write:following",
	"following/requests/list":           "read:following",
	"following/requests/accept":         "write:following",
	"following/requests/reject":         "write:following",
	"following/requests/cancel":         "write:following",
}

func answersUsers(endpoint string) bool {
	_, ok := userEndpoints[endpoint]
	return ok
}

// answerUsers answers userEndpoints. It returns a code for an error. No
// answer and no code mean that Misskey sends no content.
func (f *Fake) answerUsers(endpoint string, body []byte, key *FakeKey) (answer any, code string) {
	var params struct {
		UserID, Username, Host string
		UntilID                string
		Limit                  *int
	}
	if json.Unmarshal(body, &params) != nil || params.Limit != nil && (*params.Limit < 1 || *params.Limit > 100) {
		return nil, "INVALID_PARAM"
	}
	limit := 10
	if params.Limit != nil {
		limit = *params.Limit
	}
	// list has the newest first.
	list := func(relations []fakeRelation, present func(fakeRelation) map[string]any) []any {
		answer := []any{}
		for _, r := range slices.Backward(relations) {
			if item := present(r); item != nil && len(answer) < limit && (params.UntilID == "" || r.id < params.UntilID) {
				item["id"] = r.id
				answer = append(answer, item)
			}
		}
		return answer
	}
	if endpoint == "following/requests/list" {
		return list(f.requests, func(r fakeRelation) map[string]any {
			if r.to != key.ID {
				return nil
			}
			return map[string]any{"follower": f.profile(f.userByID(r.from), key)}
		}), ""
	}

	if endpoint == "users/search-by-username-and-host" {
		found := []map[string]any{}
		for _, u := range f.users {
			fits := u.Host == "" && params.Host == "." || params.Host != "." && strings.HasPrefix(u.Host, params.Host)
			if fits && !u.Missing && strings.HasPrefix(strings.ToLower(u.Username), strings.ToLower(params.Username)) {
				found = append(found, f.profile(u, key))
			}
		}
		return found[:min(len(found), limit)], ""
	}
	if params.UserID == "" && (params.Username == "" || endpoint != "users/show") {
		return nil, "INVALID_PARAM"
	}
	user := f.userByID(params.UserID)
	if params.UserID == "" {
		user = f.userByName(params.Username, params.Host)
	}
	id := "id" + user.Username
	if user.Missing {
		if params.Host != "" {
			return nil, "FAILED_TO_RESOLVE_REMOTE_USER"
		}
		return nil, "NO_SUCH_USER"
	}
	switch endpoint {
	case "users/show":
		return f.profile(user, key), ""
	case "users/followers", "users/following":
		kind := strings.TrimPrefix(endpoint, "users/")
		if f.hides(user, kind, key) {
			return nil, "FORBIDDEN"
		}
		return list(f.follows, func(r fakeRelation) map[string]any {
			switch {
			case kind == "followers" && r.to == id:
				return map[string]any{"follower": f.profile(f.userByID(r.from), key)}
			case kind == "following" && r.from == id:
				return map[string]any{"followee": f.profile(f.userByID(r.to), key)}
			}
			return nil
		}), ""
	case "following/create":
		switch {
		case id == key.ID:
			return nil, "FOLLOWEE_IS_YOURSELF"
		case user.More["isBlocked"] == true:
			return nil, "BLOCKED"
		case user.More["isBlocking"] == true:
			return nil, "BLOCKING"
		case related(f.follows, key.ID, id):
			return nil, "ALREADY_FOLLOWING"
		}
		if user.Locked || user.Host != "" {
			unrelate(&f.requests, key.ID, id)
			f.relate(&f.requests, key.ID, id)
			f.streamAccount(id)
		} else {
			f.relate(&f.follows, key.ID, id)
		}
		return f.profile(user, key), ""
	case "following/delete":
		if !unrelate(&f.follows, key.ID, id) {
			return nil, "NOT_FOLLOWING"
		}
		return f.profile(user, key), ""
	case "following/requests/cancel":
		if !unrelate(&f.requests, key.ID, id) {
			return nil, "FOLLOW_REQUEST_NOT_FOUND"
		}
		return f.profile(user, key), ""
	case "following/requests/accept":
		if !unrelate(&f.requests, id, key.ID) {
			return nil, "NO_FOLLOW_REQUEST"
		}
		f.streamAccount(key.ID)
		f.relate(&f.follows, id, key.ID)
	case "following/requests/reject":
		unrelate(&f.requests, id, key.ID) // Misskey does not say if there was none.
		// Nor does it tell the streams.
	}
	return nil, ""
}

// isAsked reports whether somebody asks to follow a user.
func (f *Fake) isAsked(id string) bool {
	return slices.ContainsFunc(f.requests, func(r fakeRelation) bool { return r.to == id })
}

func (f *Fake) userByID(id string) FakeUser {
	name := strings.TrimPrefix(id, "id")
	for _, u := range f.users {
		if u.Username == name {
			return u
		}
	}
	return FakeUser{Username: name}
}

// userByName ignores case, like Misskey.
func (f *Fake) userByName(name, host string) FakeUser {
	for _, u := range f.users {
		if strings.EqualFold(u.Username, name) && u.Host == host {
			return u
		}
	}
	return FakeUser{Username: name, Host: host}
}

func (f *Fake) isFollowing(key *FakeKey, id string) bool {
	return slices.Contains(key.Follows, id) || related(f.follows, key.ID, id)
}

// hides reports whether a user does not let an account see their
// "followers" or whom they are "following".
func (f *Fake) hides(u FakeUser, kind string, key *FakeKey) bool {
	id := "id" + u.Username
	switch u.More[kind+"Visibility"] {
	case "private":
		return id != key.ID
	case "followers":
		return id != key.ID && !f.isFollowing(key, id)
	}
	return false
}

// profile returns what Misskey tells the account of a key about a user.
// It says who asked, by the name and the relation.
func (f *Fake) profile(u FakeUser, key *FakeKey) map[string]any {
	id := "id" + u.Username
	count := func(kind string, belongs func(fakeRelation) bool) (n int) {
		if f.hides(u, kind, key) {
			return 0
		}
		for _, r := range f.follows {
			if belongs(r) {
				n++
			}
		}
		return n
	}
	answer := map[string]any{
		"id": id, "username": u.Username, "host": nil,
		"name":        "seen by " + key.Username,
		"description": key.Name,
		"isLocked":    u.Locked,
		"createdAt":   "2026-12-01T08:00:00.000Z",

		"followersVisibility": "public", "followingVisibility": "public",
		"followersCount": count("followers", func(r fakeRelation) bool { return r.to == id }),
		"followingCount": count("following", func(r fakeRelation) bool { return r.from == id }),
	}
	if u.Host != "" {
		answer["host"], answer["emojis"] = u.Host, map[string]string{}
		answer["uri"] = "https://" + u.Host + "/users/" + u.Username
	}
	if id == key.ID {
		answer["hasPendingReceivedFollowRequest"] = f.isAsked(id)
	} else {
		answer["isFollowing"] = f.isFollowing(key, id)
		answer["isFollowed"] = related(f.follows, id, key.ID)
		answer["hasPendingFollowRequestFromYou"] = related(f.requests, key.ID, id)
		answer["hasPendingFollowRequestToYou"] = related(f.requests, id, key.ID)
	}
	maps.Copy(answer, u.More)
	return answer
}
