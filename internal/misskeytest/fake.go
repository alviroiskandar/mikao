package misskeytest

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"mikao/internal/netguard"
)

// Fake is a server that answers like Misskey what connecting an account
// needs, what mikao caches, what reads and writes notes, what reads
// notifications, and what concerns users and following them. Its errors
// repeat the key it was sent, which no real server does, so that a test
// notices if they are passed on.
type Fake struct {
	// URL is what the server calls itself.
	URL  string
	Host string

	// problem tells of a call that no test expects.
	problem func(format string, args ...any)

	mu       sync.Mutex
	before   func(endpoint string)
	down     bool
	keys     map[string]*FakeKey
	sessions map[string]string // from an approved MiAuth session to its key
	calls    []string
	emojis   map[string]string
	keysStay bool
	lacking  []string
	ignoring []string
	untold   bool
	taking   []string
	making   map[string]any
	hashtags []FakeHashtag
	fakeNotes
	fakeUsers
	fakeNotifications
	fakeWrites
	fakeStreams
}

// FakeKey is a key of the server, and the account it belongs to.
type FakeKey struct {
	ID          string
	Username    string
	Name        string
	AvatarURL   string
	Permissions []string
	// Follows has the ids of users.
	Follows []string
	// SearchableBy is a setting that only some servers have.
	SearchableBy string
	// FollowRequests is whether somebody asks to follow the account.
	FollowRequests bool
}

// NewFake starts a server that runs until the test ends.
func NewFake(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{}
	server := httptest.NewUnstartedServer(f)
	f.init(server.Listener.Addr().String(), t.Errorf)
	server.Start()
	t.Cleanup(func() {
		f.SetStreaming(false)
		f.waitForStreams()
		server.Close()
	})
	return f
}

// NewFakeAt returns a Fake that somebody else serves at a host and port.
func NewFakeAt(host string, problem func(format string, args ...any)) *Fake {
	f := &Fake{}
	f.init(host, problem)
	return f
}

func (f *Fake) init(host string, problem func(format string, args ...any)) {
	f.URL, f.Host, f.problem = "http://"+host, host, problem
	f.keys, f.sessions = map[string]*FakeKey{}, map[string]string{}
}

// Guard returns a guard that allows these servers.
func Guard(t testing.TB, servers ...*Fake) *netguard.Guard {
	t.Helper()
	var hosts []string
	for _, f := range servers {
		hosts = append(hosts, f.Host)
	}
	guard, err := netguard.New(strings.Join(hosts, ","))
	if err != nil {
		t.Fatal(err)
	}
	return guard
}

// AddKey makes a key with all of mikao's permissions for the user of this
// name, whose id is derived from it.
func (f *Fake) AddKey(username string) string {
	return f.Add(FakeKey{ID: "id" + username, Username: username, Permissions: Permissions})
}

// Add makes a key.
func (f *Fake) Add(k FakeKey) string {
	token := rand.Text() + rand.Text()
	token = token[:32]
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys[token] = &k
	return token
}

// Set changes the account of a key, and makes the key valid.
func (f *Fake) Set(token string, k FakeKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys[token] = &k
}

// Revoke makes a key invalid.
func (f *Fake) Revoke(token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.keys, token)
}

// Works reports whether a key is valid.
func (f *Fake) Works(token string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.keys[token] != nil
}

// Approve does what Misskey's page does when the user approves a MiAuth
// session: the program can collect the key.
func (f *Fake) Approve(session, token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions[session] = token
}

// Before has call run once, before the next answer from the endpoint.
func (f *Fake) Before(endpoint string, call func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = func(called string) {
		if called != endpoint {
			return
		}
		f.mu.Lock()
		f.before = nil
		f.mu.Unlock()
		call()
	}
}

// SetDown makes the server answer every call with 503, or stop to.
func (f *Fake) SetDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

// SetKeysStay makes a server where access tokens cannot revoke themselves,
// or one where they can.
func (f *Fake) SetKeysStay(stay bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keysStay = stay
}

// FakeHashtag is a popular hashtag, with how many have used it.
type FakeHashtag struct {
	Tag        string `json:"tag"`
	UsersCount int    `json:"usersCount"`
}

// SetHashtags sets the popular hashtags, in their order.
func (f *Fake) SetHashtags(tags ...FakeHashtag) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hashtags = tags
}

// SetLacking takes endpoints off the server's list.
func (f *Fake) SetLacking(endpoints ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lacking = endpoints
}

// SetIgnoring makes a server that does not know these parameters of
// notes/create, and ignores them. Posts has them all the same.
func (f *Fake) SetIgnoring(parameters ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ignoring = parameters
}

// SetTaking makes a server that knows further parameters of notes/create.
func (f *Fake) SetTaking(parameters ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.taking = parameters
}

// SetUntold has the server not say which parameters it knows, or say it.
func (f *Fake) SetUntold(untold bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.untold = untold
}

// SetMaking has the server give new notes these fields, as Misskey calls
// them, whatever it is asked for.
func (f *Fake) SetMaking(fields map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.making = fields
}

// parameters answers what an endpoint takes, of which it knows only one.
func (f *Fake) parameters(body []byte) any {
	var params struct{ Endpoint string }
	if f.untold || json.Unmarshal(body, &params) != nil || params.Endpoint != "notes/create" {
		return nil
	}
	list := []map[string]string{}
	for _, name := range []string{"visibility", "visibleUserIds", "cw", "localOnly", "replyId", "renoteId", "text", "fileIds", "poll"} {
		if !slices.Contains(f.ignoring, name) {
			list = append(list, map[string]string{"name": name, "type": "String"})
		}
	}
	for _, name := range f.taking {
		list = append(list, map[string]string{"name": name, "type": "String"})
	}
	return map[string]any{"params": list}
}

// endpoints is the server's list of what it has.
func (f *Fake) endpoints() []string {
	list := []string{
		"endpoint", "endpoints", "meta", "emojis", "i", "i/revoke-token", "users/notes", "notes/timeline", "notes/local-timeline", "notes/hybrid-timeline",
		"notes/global-timeline", "notes/show", "notes/reactions", "hashtags/trend", "notes/search-by-tag", "notes/children", "notes/conversation",
	}
	for _, more := range []map[string]string{probed, userEndpoints, notificationEndpoints, writePermissions} {
		list = slices.AppendSeq(list, maps.Keys(more))
	}
	return slices.DeleteFunc(list, func(name string) bool { return slices.Contains(f.lacking, name) })
}

// SetEmojis changes the server's custom emoji, URLs by name.
func (f *Fake) SetEmojis(urls map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.emojis = urls
}

// Calls returns the endpoints called since the last time.
func (f *Fake) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

// probed has the permission of each endpoint that is only called to find
// out whether a key has it.
var probed = map[string]string{
	"following/requests/list":   "read:following",
	"i/notifications-grouped":   "read:notifications",
	"drive/files/delete":        "write:drive",
	"following/requests/accept": "write:following",
	"notes/delete":              "write:notes",
	"notifications/create":      "write:notifications",
	"notes/reactions/create":    "write:reactions",
	"notes/polls/vote":          "write:votes",
}

// ServeHTTP implements http.Handler.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == streamPath {
		f.serveStream(w, r)
		return
	}
	endpoint := strings.TrimPrefix(r.URL.Path, "/api/")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		if endpoint == uploadEndpoint {
			return // Misskey stores nothing of a file that was cut short.
		}
		f.problem("read a request: %v", err)
	}
	session, isMiAuth := strings.CutSuffix(strings.TrimPrefix(endpoint, "miauth/"), "/check")
	if isMiAuth {
		endpoint = "miauth/check"
	}
	f.mu.Lock()
	before := f.before
	f.calls = append(f.calls, endpoint)
	f.mu.Unlock()
	if before != nil {
		before(endpoint)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	answer := func(value any) { _ = json.NewEncoder(w).Encode(value) }
	fail := func(status int, code string) {
		w.WriteHeader(status)
		answer(map[string]any{"error": map[string]string{
			"code": code, "message": "The key " + token + " is no good.", "id": "x",
		}})
	}
	key := f.keys[token]
	failure, fails := f.failure(w, endpoint)
	switch {
	case f.down:
		w.WriteHeader(http.StatusServiceUnavailable)
	case fails && !failure.After:
		fail(failure.Status, failure.Code)
	case (endpoint == "meta" || endpoint == "emojis" || endpoint == "endpoint") && token != "":
		f.problem("%s was called with a key", endpoint)
		fail(http.StatusForbidden, "PERMISSION_DENIED")
	case endpoint == "emojis":
		answer(map[string]any{"emojis": f.emojiList()})
	case endpoint == "meta":
		answer(f.meta())
	case endpoint == "endpoint":
		answer(f.parameters(body))
	case endpoint == "endpoints":
		answer(f.endpoints())
	case endpoint == "i/revoke-token" && (token == "" || f.keysStay):
		// Misskey looks whether an access token may do this before it looks
		// at the token and the parameters.
		if f.keysStay {
			fail(http.StatusBadRequest, "ACCESS_DENIED")
			return
		}
		fail(http.StatusBadRequest, "INVALID_PARAM")
	case isMiAuth:
		collected, ok := f.sessions[session]
		if !ok {
			answer(map[string]bool{"ok": false})
			return
		}
		delete(f.sessions, session)
		answer(map[string]any{"ok": true, "token": collected, "user": map[string]string{"id": "x", "username": "x"}})
	case key == nil:
		fail(http.StatusUnauthorized, "AUTHENTICATION_FAILED")
	case endpoint == "i/revoke-token":
		var params struct{ Token string }
		if json.Unmarshal(body, &params) != nil || params.Token != token {
			fail(http.StatusForbidden, "PERMISSION_DENIED")
			return
		}
		delete(f.keys, token)
		w.WriteHeader(http.StatusNoContent)
	case endpoint == "i":
		if !slices.Contains(key.Permissions, "read:account") {
			fail(http.StatusForbidden, "PERMISSION_DENIED")
			return
		}
		answer(map[string]any{
			"id": key.ID, "username": key.Username, "name": key.Name, "avatarUrl": key.AvatarURL,
			"searchableBy":                    key.SearchableBy,
			"unreadNotificationsCount":        f.unread(key.Username),
			"hasPendingReceivedFollowRequest": key.FollowRequests || f.isAsked(key.ID),
		})
	case endpoint == "hashtags/trend":
		answer(append([]FakeHashtag{}, f.hashtags...))
	case endpoint == "notes/reactions":
		reactions, code := f.reactionsTo(body)
		if code != "" {
			fail(http.StatusBadRequest, code)
			return
		}
		answer(reactions)
	case endpoint == "users/notes":
		notes, code, _ := f.answerNotes(endpoint, body, key)
		if code != "" {
			fail(http.StatusBadRequest, code)
			return
		}
		answer(notes)
	case answersUsers(endpoint):
		if needed := userEndpoints[endpoint]; needed != "" && !slices.Contains(key.Permissions, needed) {
			fail(http.StatusForbidden, "PERMISSION_DENIED")
			return
		}
		switch result, code := f.answerUsers(endpoint, body, key); {
		case code != "":
			fail(http.StatusBadRequest, code)
		case result == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			answer(result)
		}
	case notificationEndpoints[endpoint] != "":
		if !slices.Contains(key.Permissions, notificationEndpoints[endpoint]) {
			fail(http.StatusForbidden, "PERMISSION_DENIED")
			return
		}
		notifications, ok := f.answerNotifications(endpoint, body, key)
		switch {
		case !ok:
			fail(http.StatusBadRequest, "INVALID_PARAM")
		case notifications == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			answer(notifications)
		}
	case writePermissions[endpoint] != "":
		result, status, code := f.write(endpoint, r, body, key)
		switch {
		case fails:
			fail(failure.Status, failure.Code)
		case code != "" || status >= 300:
			fail(status, code)
		case result == nil:
			w.WriteHeader(status)
		default:
			answer(result)
		}
	case strings.HasPrefix(endpoint, "notes/") && probed[endpoint] == "":
		notes, code, known := f.answerNotes(endpoint, body, key)
		switch {
		case !known:
			f.problem("unexpected call of %s", endpoint)
			fail(http.StatusNotFound, "UNKNOWN_API_ENDPOINT")
		case code != "":
			fail(http.StatusBadRequest, code)
		default:
			answer(notes)
		}
	case probed[endpoint] == "":
		f.problem("unexpected call of %s", endpoint)
		fail(http.StatusNotFound, "UNKNOWN_API_ENDPOINT")
	case !slices.Contains(key.Permissions, probed[endpoint]):
		fail(http.StatusForbidden, "PERMISSION_DENIED")
	default:
		fail(http.StatusBadRequest, "INVALID_PARAM")
	}
}
