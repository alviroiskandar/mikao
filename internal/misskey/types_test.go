package misskey

import (
	"encoding/json"
	"net/http"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	userJSON = `{"id":"u1","username":"alice","host":null,"name":null,"avatarUrl":"https://example.com/a","emojis":{},"new":{"a":1}}`
	noteJSON = `{"id":"n1","createdAt":"2026-12-28T01:02:03.456Z","userId":"u1","user":` + userJSON + `,
		"text":"hello","cw":null,"visibility":"public","replyId":null,"renoteId":null,
		"reactions":{"👍":2,":a@.:":1},"reactionEmojis":{},"files":[],"fileIds":[],"channelId":null}`
)

// with returns the JSON object with some fields replaced or added.
func with(t *testing.T, object, fields string) string {
	t.Helper()
	m := map[string]json.RawMessage{}
	for _, s := range []string{object, fields} {
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func decode[T element](t *testing.T, data string) T {
	t.Helper()
	v, err := decodeOne[T]([]byte(data))
	if err != nil {
		t.Fatalf("%v in %s", err, data)
	}
	return v
}

func TestNote(t *testing.T) {
	n := decode[Note](t, noteJSON)
	if n.ID != "n1" || n.User.Username != "alice" || n.Text == nil || *n.Text != "hello" || n.CW != nil ||
		n.Reactions["👍"] != 2 || !n.CreatedAt.Equal(time.Date(2026, 12, 28, 1, 2, 3, 456e6, time.UTC)) {
		t.Errorf("got %+v", n)
	}

	n = decode[Note](t, with(t, noteJSON, `{
		"visibility":"circle", "reactionAcceptance":"new", "replyId":"gone", "reply":null, "cw":"",
		"poll":{"multiple":true,"expiresAt":null,"choices":[{"text":"a","votes":1,"isVoted":true}]},
		"files":[{"id":"f","name":"a.svg","type":"image/svg+xml","size":3,"url":"x","thumbnailUrl":null,"properties":{"width":10.5}}]}`))
	if n.Visibility != "circle" || n.ReactionAcceptance != "new" || n.ReplyID != "gone" || n.Reply != nil {
		t.Errorf("got %+v", n)
	}
	if n.CW == nil {
		t.Error("an empty content warning is one, too")
	}
	if n.Poll.ExpiresAt != nil || !n.Poll.Choices[0].IsVoted || n.Files[0].Properties.Width != 10.5 {
		t.Errorf("got %+v, %+v", n.Poll, n.Files)
	}
}

func TestNoteIsPureRenote(t *testing.T) {
	for fields, want := range map[string]bool{
		`{}`:                                    false,
		`{"text":null}`:                         false,
		`{"text":null,"renoteId":"a"}`:          true,
		`{"renoteId":"a"}`:                      false,
		`{"text":null,"renoteId":"a","cw":"x"}`: false,
		`{"text":null,"renoteId":"a","replyId":"x"}`:   false,
		`{"text":null,"renoteId":"a","hasPoll":true}`:  false,
		`{"text":null,"renoteId":"a","poll":{}}`:       false,
		`{"text":null,"renoteId":"a","fileIds":["x"]}`: false,
		`{"text":null,"renoteId":"a","isHidden":true}`: false,
	} {
		if got := decode[Note](t, with(t, noteJSON, fields)).IsPureRenote(); got != want {
			t.Errorf("%s: got %v", fields, got)
		}
	}
}

func TestNoteWarning(t *testing.T) {
	const none = "(none)"
	for fields, want := range map[string]string{
		`{}`:                              none,
		`{"cw":""}`:                       "",
		`{"cw":"own"}`:                    "own",
		`{"mandatoryCW":null}`:            none,
		`{"mandatoryCW":"note"}`:          "note",
		`{"user":{"mandatoryCW":"user"}}`: "user",
		`{"cw":"","user":{"mandatoryCW":"user"}}`:                                                             "user",
		`{"cw":"own","user":{"mandatoryCW":"user"}}`:                                                          "own, user",
		`{"cw":"own, user","user":{"mandatoryCW":"user"}}`:                                                    "own, user",
		`{"cw":"username","user":{"mandatoryCW":"user"}}`:                                                     "username, user",
		`{"user":{"instance":null}}`:                                                                          none,
		`{"user":{"instance":{"mandatoryCW":"server"}}}`:                                                      "server",
		`{"cw":"own","mandatoryCW":"note","user":{"mandatoryCW":"user","instance":{"mandatoryCW":"server"}}}`: "own, note, user, server",
		// A renote shows the original with its own warnings.
		`{"text":null,"renoteId":"a","user":{"mandatoryCW":"user"}}`: none,
	} {
		fields = strings.ReplaceAll(fields, `"user":{`, `"user":{"id":"u1","username":"a",`)
		n := decode[Note](t, with(t, noteJSON, fields))
		got := none
		if w := n.Warning(); w != nil {
			got = *w
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", fields, got, want)
		}
	}
}

// Lists of some servers do not have the votes of the reader.
func TestVotesInLists(t *testing.T) {
	const poll = `"poll":{"multiple":false,"expiresAt":null,"choices":[{"text":"a","votes":1,"isVoted":true},{"text":"b","votes":0,"isVoted":false}]}`
	user := func(more string) string { return `"user":{"id":"u","username":"a"` + more + `}` }
	for name, c := range map[string]struct {
		note string
		want bool
	}{
		"told of the poll":     {`{"hasPoll":true,` + user("") + `,` + poll + `}`, true},
		"not told of the poll": {`{` + user("") + `,` + poll + `}`, false},
		"imposes warnings":     {`{"hasPoll":true,` + user(`,"mandatoryCW":null`) + `,` + poll + `}`, false},
	} {
		inside := with(t, noteJSON, c.note)
		for place, object := range map[string]string{
			"itself": inside, "renote": with(t, noteJSON, `{"renoteId":"x","renote":`+inside+`}`), "reply": with(t, noteJSON, `{"replyId":"x","reply":`+inside+`}`),
			"notification": `{"id":"n","createdAt":"2026-12-28T00:00:00.000Z","type":"reply","note":` + inside + `}`,
		} {
			client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/notes/show" {
					answer(http.StatusOK, object)(w, r)
					return
				}
				answer(http.StatusOK, "["+object+"]")(w, r)
			})
			voted := func(n Note) bool {
				for _, at := range []*Note{n.Renote, n.Reply} {
					if at != nil {
						n = *at
					}
				}
				if len(n.Poll.Choices) != 2 || n.Poll.Choices[0].Votes != 1 || n.Poll.Choices[1].IsVoted {
					t.Errorf("%s, %s: got %+v", name, place, n.Poll)
				}
				return n.Poll.Choices[0].IsVoted
			}
			if place == "notification" {
				page, err := client.Notifications(t.Context(), Paging{})
				if err != nil {
					t.Fatal(err)
				}
				if got := voted(*page.Items[0].Note); got != c.want {
					t.Errorf("%s, %s: voted %v", name, place, got)
				}
				continue
			}
			page, err := client.HomeTimeline(t.Context(), Paging{})
			if err != nil {
				t.Fatal(err)
			}
			if got := voted(page.Items[0]); got != c.want {
				t.Errorf("%s, %s: voted %v", name, place, got)
			}
			alone, err := client.Note(t.Context(), "n1")
			if err != nil {
				t.Fatal(err)
			}
			if !voted(alone) {
				t.Errorf("%s, %s: a note alone lost the vote", name, place)
			}
		}
	}
}

func TestUserDetailRelation(t *testing.T) {
	if u := decode[UserDetail](t, userJSON); u.IsFollowing != nil {
		t.Error("made up a relation")
	}
	if u := decode[UserDetail](t, with(t, userJSON, `{"isFollowing":false}`)); u.IsFollowing == nil || *u.IsFollowing {
		t.Error("missed the relation")
	}
}

func TestNotifications(t *testing.T) {
	page, err := decodePage[Notification]([]byte(`[
		{"id":"8","createdAt":"2026-12-28T00:00:00.000Z","type":"reaction","userId":"u1","user":` + userJSON + `,"note":` + noteJSON + `,"reaction":":a:"},
		{"id":"7","createdAt":"2026-12-28T00:00:00.000Z","type":"roleAssigned","role":{"id":"r","name":"Helper"}},
		{"id":"6","createdAt":"2026-12-28T00:00:00.000Z","type":"chatRoomInvitationReceived","user":` + userJSON + `,"invitation":{"id":"i","room":{"id":"c","name":"Tea"}}},
		{"id":"5","createdAt":"2026-12-28T00:00:00.000Z","type":"followRequestAccepted","user":` + userJSON + `,"message":null},
		{"id":"4","createdAt":"2026-12-28T00:00:00.000Z","type":"app","body":"b","header":null,"icon":null},
		{"id":"3","createdAt":"2026-12-28T00:00:00.000Z","type":"inventedTomorrow","user":7,"message":["x"]},
		{"id":"2","createdAt":"2026-12-28T00:00:00.000Z","type":"login"},
		{"id":"1","createdAt":"2026-12-28T00:00:00.000Z","type":"reply","user":7}]`))
	if err != nil {
		t.Fatal(err)
	}
	n := page.Items
	if len(n) != 7 || page.Dropped != 1 || page.Last != "1" {
		t.Fatalf("got %+v", page)
	}
	if n[0].Reaction != ":a:" || n[0].User.ID != "u1" || n[1].Role.Name != "Helper" || n[2].Invitation.Room.Name != "Tea" ||
		n[4].Body != "b" || n[5].Type != "inventedTomorrow" || n[5].CreatedAt.IsZero() {
		t.Errorf("got %+v", n)
	}
}

func TestPageKeepsWhatItCanRead(t *testing.T) {
	noUser := with(t, noteJSON, `{"id":"n2","user":null}`)
	badRenote := with(t, noteJSON, `{"id":"n3","renote":{"id":7}}`)
	badTime := with(t, noteJSON, `{"id":"n4","createdAt":"yesterday"}`)
	page, err := decodePage[Note]([]byte("[" + strings.Join([]string{
		"null", "7", "{}", "[]", noUser, noteJSON, badRenote, badTime}, ",") + "]"))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "n1" || page.Dropped != 7 {
		t.Errorf("got %+v", page)
	}
	// The page after this one begins after the dropped ones.
	if page.Last != "n4" {
		t.Errorf("got Last %q, want n4", page.Last)
	}

	page, err = decodePage[Note]([]byte("[]"))
	if err != nil || page.Items == nil || len(page.Items) != 0 || page.Last != "" {
		t.Errorf("empty list: got %+v, %v", page, err)
	}
	for _, data := range []string{"null", "{}", "", "<html>", `[{"id":"a"}`, `"a"`,
		`[{"id":"a"},]`, `[{"id":"a"} {"id":"b"}]`, `[{"id":"a"}}`, "[] []", "[]x"} {
		if _, err := decodePage[Note]([]byte(data)); err == nil {
			t.Errorf("%q passed for a list", data)
		}
	}
}

func TestDecodeErrorDoesNotQuote(t *testing.T) {
	for _, data := range []string{
		with(t, noteJSON, `{"createdAt":"`+secret+`"}`),
		with(t, noteJSON, `{"text":["`+secret+`"]}`),
		with(t, noteJSON, `{"files":"`+secret+`"}`),
		secret,
	} {
		_, err := decodeOne[Note]([]byte(data))
		if err == nil {
			t.Errorf("no error for %s", data)
		} else if strings.Contains(err.Error(), secret) {
			t.Errorf("quotes the answer: %v", err)
		}
	}
}

// Answers are cached as JSON.
func TestTypesSurviveMarshalling(t *testing.T) {
	renote := with(t, noteJSON, `{"text":null,"renoteId":"n1","renote":`+noteJSON+`}`)
	want := decode[Note](t, renote)
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if got := decode[Note](t, string(data)); !reflect.DeepEqual(got, want) || !got.IsPureRenote() {
		t.Errorf("got %+v, want %+v", got, want)
	}
	me := decode[Me](t, with(t, userJSON, `{"isFollowing":false,"policies":{"ltlAvailable":true}}`))
	data, err = json.Marshal(me)
	if err != nil {
		t.Fatal(err)
	}
	if got := decode[Me](t, string(data)); !reflect.DeepEqual(got, me) || !got.Policies.LocalTimeline {
		t.Errorf("got %+v, want %+v", got, me)
	}
}

// weighed is a large element that keeps track of the memory in use. None
// is valid.
type weighed struct{ _ [1 << 10]byte }

var weighedCalls, weighedMost uint64

func (weighed) valid() bool {
	if weighedCalls++; weighedCalls%10_000 == 0 {
		runtime.GC()
		var now runtime.MemStats
		runtime.ReadMemStats(&now)
		weighedMost = max(weighedMost, now.HeapAlloc)
	}
	return false
}

// Users can choose servers that send lists of nothing.
func TestListOfNothingTakesNoMemory(t *testing.T) {
	const elements = 100_000
	data := []byte("[" + strings.Repeat("{},", elements-1) + "{}]")
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	page, err := decodePage[weighed](data)
	if err != nil || page.Dropped != elements || weighedCalls != elements {
		t.Errorf("got %+v, %v", page, err)
	}
	if weighedMost > before.HeapAlloc+1<<20 {
		t.Errorf("it took %d bytes for an answer of %d", weighedMost-before.HeapAlloc, len(data))
	}
}
