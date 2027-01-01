package mastodon

import (
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"mikao/internal/netguard"
)

const statusJSON = `{"id":"7","created_at":"2026-12-28T19:00:00.000Z","in_reply_to_id":null,"content":"<p>x</p>","visibility":"private",
	"reblog":null,"poll":null,"account":` + accountJSON + `}`

func TestReadRequests(t *testing.T) {
	var body string
	client, last := recorder(t, &body)
	ctx := t.Context()
	p := Paging{Before: "9", Limit: 3}
	const list, thread = `[]`, `{"ancestors":[],"descendants":[]}`
	one := func(_ any, err error) error { return err }
	for _, c := range []struct {
		target, body string
		err          func() error
	}{
		{"/api/v1/accounts/verify_credentials", accountJSON, func() error { return one(client.Me(ctx)) }},
		{"/api/v1/custom_emojis", list, func() error { return one(client.Emojis(ctx, func(Emoji) {})) }},
		{"/api/v1/timelines/home?max_id=9&limit=3", list, func() error { return one(client.HomeTimeline(ctx, p)) }},
		{"/api/v1/timelines/home?min_id=5", list, func() error { return one(client.HomeTimeline(ctx, Paging{After: "5"})) }},
		{"/api/v1/timelines/public?max_id=9&limit=3", list, func() error { return one(client.PublicTimeline(ctx, false, p)) }},
		{"/api/v1/timelines/tag/a%2F%3F%E7%8C%AB?max_id=9&limit=3", list, func() error { return one(client.TagTimeline(ctx, "a/?猫", p)) }},
		{"/api/v1/timelines/public?local=true", list, func() error { return one(client.PublicTimeline(ctx, true, Paging{})) }},
		{"/api/v1/statuses/7", statusJSON, func() error { return one(client.Status(ctx, "7")) }},
		{"/api/v1/statuses?id[]=7&id[]=8", list, func() error { return one(client.Statuses(ctx, []string{"7", "8"})) }},
		{"/api/v1/statuses/7/context", thread, func() error { return one(client.Context(ctx, "7")) }},
		{"/api/v1/accounts/7", accountJSON, func() error { return one(client.Account(ctx, "7")) }},
		{"/api/v1/accounts/lookup?acct=a%26b@c", accountJSON, func() error { return one(client.LookupAccount(ctx, "a&b@c")) }},
		{"/api/v1/accounts/relationships?id[]=7", list, func() error { return one(client.Relationships(ctx, []string{"7"})) }},
		{"/api/v1/accounts/7/statuses?max_id=9&limit=3", list, func() error { return one(client.AccountStatuses(ctx, "7", true, p)) }},
		{"/api/v1/accounts/7/statuses?exclude_replies=true", list, func() error { return one(client.AccountStatuses(ctx, "7", false, Paging{})) }},
		{"/api/v1/accounts/7/followers?max_id=9&limit=3", list, func() error { return one(client.Followers(ctx, "7", "9", 3)) }},
		{"/api/v1/follow_requests?max_id=9&limit=3", list, func() error { return one(client.FollowRequests(ctx, "9", 3)) }},
		{"/api/v1/notifications/unread_count", `{"count":0}`, func() error { return one(client.UnreadNotifications(ctx)) }},
		{"/api/v2/notifications/policy", `{"summary":{}}`, func() error { return one(client.HeldBack(ctx)) }},
		{"/api/v1/markers?timeline[]=notifications", `{}`, func() error { return one(client.NotificationMarker(ctx)) }},
		{"/api/v1/accounts/7/following", list, func() error { return one(client.Following(ctx, "7", "", 0)) }},
	} {
		body = c.body
		if err := c.err(); err != nil {
			t.Errorf("%s: %v", c.target, err)
		}
		want, err := url.Parse(c.target)
		if err != nil {
			t.Fatal(err)
		}
		if last.method != "GET" || last.path != want.EscapedPath() || !reflect.DeepEqual(last.query, want.Query()) || last.authorization != "Bearer "+secret {
			t.Errorf("got %+v, want %s", last, c.target)
		}
	}

	anonymous := *client
	anonymous.token = Secret{}
	if _, err := anonymous.PublicTimeline(ctx, true, Paging{}); err != nil || last.authorization != "" {
		t.Errorf("without a token: got Authorization %q, %v", last.authorization, err)
	}
	body = instanceJSON
	if _, err := client.Instance(ctx); err != nil || last.authorization != "" {
		t.Errorf("the server's description: got Authorization %q, %v", last.authorization, err)
	}
}

func TestNothingIsSentForWhatIsNoID(t *testing.T) {
	client, count := fakeServer(t, answers(200, `[]`))
	ctx := t.Context()
	for _, id := range []string{"", "a", "../7", "7/x", strings.Repeat("1", 21)} {
		_, status := client.Status(ctx, id)
		_, thread := client.Context(ctx, id)
		_, account := client.Account(ctx, id)
		_, posts := client.AccountStatuses(ctx, id, true, Paging{})
		_, followers := client.Followers(ctx, id, "", 0)
		changes := []error{
			client.Follow(ctx, id), client.Unfollow(ctx, id), client.AuthorizeFollowRequest(ctx, id), client.RejectFollowRequest(ctx, id),
			client.SetNotificationMarker(ctx, id),
		}
		for _, err := range append(changes, status, thread, account, posts, followers) {
			checkError(t, err, ErrNotFound)
		}
	}
	_, err := client.Statuses(ctx, make([]string, MaxStatuses+1))
	checkError(t, err, ErrRefused)
	none, err := client.Statuses(ctx, nil)
	relations, err2 := client.Relationships(ctx, nil)
	if none == nil || relations == nil || errors.Join(err, err2) != nil {
		t.Errorf("got %v, %v, %v, %v", none, err, relations, err2)
	}
	if n := count.Load(); n != 0 {
		t.Errorf("got %d requests", n)
	}
}

func TestTooLargeList(t *testing.T) {
	t.Parallel()
	for size, tooLarge := range map[int]bool{8 << 20: false, 8<<20 + 1: true} {
		client, _ := fakeServer(t, answers(200, strings.Repeat(" ", size)))
		if _, err := client.Context(t.Context(), "1"); errors.Is(err, netguard.ErrTooLarge) != tooLarge {
			t.Errorf("%d bytes: got %v", size, err)
		}
	}
}

func TestPages(t *testing.T) {
	const at = "<https://elsewhere.example/api/v1/x?limit=2&"
	for name, c := range map[string]struct {
		links        []string
		status       int
		older, newer string
		preparing    bool
	}{
		"both":           {[]string{at + `max_id=5>; rel="next", ` + at + `min_id=9>; rel="prev"`}, 200, "5", "9", false},
		"two headers":    {[]string{at + `max_id=5>; rel="next"`, at + `min_id=9>; rel="prev"`}, 200, "5", "9", false},
		"no more":        {[]string{at + `min_id=9>; rel="prev"`}, 200, "", "9", false},
		"none":           {nil, 200, "", "", false},
		"being prepared": {nil, 206, "", "", true},
		"other links":    {[]string{at + `max_id=5>; rel="last"`}, 200, "", "", false},
		"no cursors":     {[]string{at + `max_id=../5>; rel="next", ` + at + `min_id=>; rel="prev"`, `x; rel="next"`, `<%zz>; rel="next"`, `<`, ``}, 200, "", "", false},
	} {
		client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Link"] = c.links
			answers(c.status, `[`+statusJSON+`]`)(w, r)
		})
		p, err := client.HomeTimeline(t.Context(), Paging{})
		if err != nil || len(p.Items) != 1 || p.Older != c.older || p.Newer != c.newer || p.Preparing != c.preparing {
			t.Errorf("%s: got %+v, %v", name, p, err)
		}
	}
}

func TestElementsThatCannotBeUnderstoodAreLeftOut(t *testing.T) {
	other := func(from, to string) string { return strings.Replace(statusJSON, from, to, 1) }
	list := `[` + strings.Join([]string{
		statusJSON, `{}`, `7`, `null`,
		other(`"id":"7"`, `"id":"7/../8"`), other(`"in_reply_to_id":null`, `"in_reply_to_id":"x"`),
		other(`"reblog":null`, `"reblog":{"id":"8"}`), other(`"poll":null`, `"poll":7`),
		other(`"reblog":null`, `"quote":{"state":"accepted","quoted_status":{}}`), other(`"moved":null`, `"moved":{}`),
	}, ",") + `]`
	client, _ := fakeServer(t, answers(200, list))
	p, err := client.HomeTimeline(t.Context(), Paging{})
	if err != nil || len(p.Items) != 1 || p.Dropped != 9 {
		t.Errorf("got %d, dropped %d, %v", len(p.Items), p.Dropped, err)
	}
	for _, bad := range []string{`{}`, `[`, `[` + statusJSON, `[]]`, `null`, ``} {
		client, _ := fakeServer(t, answers(200, bad))
		_, err := client.HomeTimeline(t.Context(), Paging{})
		checkError(t, err, ErrNotMastodon)
	}
}

func TestContextNeedsBothParts(t *testing.T) {
	client, _ := fakeServer(t, answers(200, `{"ancestors":[`+statusJSON+`,{}],"descendants":[`+statusJSON+`,`+statusJSON+`]}`))
	c, err := client.Context(t.Context(), "7")
	if err != nil || len(c.Ancestors) != 1 || len(c.Descendants) != 2 || c.Dropped != 1 {
		t.Errorf("got %+v, %v", c, err)
	}
	client, _ = fakeServer(t, answers(200, `{"ancestors":[]}`))
	_, err = client.Context(t.Context(), "7")
	checkError(t, err, ErrNotMastodon)
}

func TestResolveAccount(t *testing.T) {
	remote := strings.Replace(accountJSON, `"acct":"alice"`, `"acct":"Alice@b.example"`, 1)
	client, _ := fakeServer(t, answers(200, `{"accounts":[`+accountJSON+`,{},`+remote+`]}`))
	a, err := client.ResolveAccount(t.Context(), "alice@b.example")
	if err != nil || a.Acct != "Alice@b.example" {
		t.Errorf("got %+v, %v", a, err)
	}
	_, err = client.ResolveAccount(t.Context(), "alice@c.example")
	checkError(t, err, ErrNotFound)

	inUnicode := strings.Replace(accountJSON, `"acct":"alice"`, `"acct":"alice@пример.example"`, 1)
	client, _ = fakeServer(t, answers(200, `{"accounts":[`+inUnicode+`]}`))
	if a, err := client.ResolveAccount(t.Context(), "alice@xn--e1afmkfd.example"); err != nil || a.Username != "alice" {
		t.Errorf("a host in Unicode: got %+v, %v", a, err)
	}
}
