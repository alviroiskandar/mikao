package mastodon

import (
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"testing"
)

func TestNotifications(t *testing.T) {
	body := `[
		{"id":"10","type":"mention","created_at":"2026-12-28T19:00:00.000Z","account":` + accountJSON + `,"status":` + statusJSON + `},
		{"id":"9","type":"mention","created_at":"2026-12-28T19:00:00.000Z","account":{"id":7},"status":{"id":"x"}},
		{"id":"8","type":"severed_relationships","created_at":"2026-12-28T19:00:00.000Z","account":` + accountJSON + `,
			"event":{"id":"1","type":"domain_block","target_name":"bad.example","followers_count":3}},
		{"id":"7","type":"moderation_warning","created_at":"2026-12-28T19:00:00.000Z","moderation_warning":{"id":"4","action":"silence","text":"Stop."}},
		{"id":"6","type":"admin.report","created_at":"2026-12-28T19:00:00.000Z","report":{"id":"5","comment":"Spam","target_account":{"id":"x"}}},
		{"id":"5","type":"added_to_collection","created_at":"2026-12-28T19:00:00.000Z","collection":{"name":"C","url":"https://x.example/c"}},
		{"id":"4","type":"brand_new","created_at":"2026-12-28T19:00:00.000Z","status":null,"event":[],"fallback":{"title":"<b>New</b>"}},
		{"id":"x","type":"mention","created_at":"2026-12-28T19:00:00.000Z"},
		{"id":"3","created_at":"2026-12-28T19:00:00.000Z"}
	]`
	client, last := recorder(t, &body)
	page, err := client.Notifications(t.Context(), Paging{After: "3", Limit: 80})
	if err != nil {
		t.Fatal(err)
	}
	if last.path != "/api/v1/notifications" || last.query.Get("min_id") != "3" || last.query.Get("limit") != "80" ||
		!slices.Equal(last.query["supported_types[]"], knownTypes) {
		t.Errorf("asked for %+v", last)
	}
	if len(page.Items) != 7 || page.Dropped != 2 {
		t.Fatalf("got %+v", page)
	}
	all := page.Items
	if all[0].Account == nil || all[0].Status == nil || all[0].Status.ID != "7" || all[0].CreatedAt.IsZero() {
		t.Errorf("got %+v", all[0])
	}
	if all[1].Account != nil || all[1].Status != nil || all[1].Type != "mention" {
		t.Errorf("with a user and a post that are none: got %+v", all[1])
	}
	if e := all[2].Event; e == nil || e.TargetName != "bad.example" || e.Type != "domain_block" {
		t.Errorf("got %+v", e)
	}
	if w := all[3].Warning; w == nil || *w != (ModerationWarning{"4", "silence", "Stop."}) {
		t.Errorf("got %+v", w)
	}
	if r := all[4].Report; r == nil || r.Comment != "Spam" || r.TargetAccount != nil {
		t.Errorf("got %+v", r)
	}
	if c := all[5].Collection; c == nil || *c != (Collection{"C", "https://x.example/c"}) {
		t.Errorf("got %+v", c)
	}
	if n := all[6]; n.Fallback == nil || n.Fallback.TitleHTML != "<b>New</b>" || n.Status != nil || n.Event != nil {
		t.Errorf("got %+v", n)
	}
}

func TestMarker(t *testing.T) {
	var body string
	client, last := recorder(t, &body)
	for answer, want := range map[string]string{
		`{}`: "", `{"notifications":{"last_read_id":"0"}}`: "0", `{"notifications":{"last_read_id":"12","version":3}}`: "12",
	} {
		body = answer
		if got, err := client.NotificationMarker(t.Context()); err != nil || got != want {
			t.Errorf("%s: got %q, %v", answer, got, err)
		}
	}
	body = `{"notifications":{"last_read_id":"x"}}`
	_, err := client.NotificationMarker(t.Context())
	checkError(t, err, ErrNotMastodon)

	body = `{"notifications":{"last_read_id":"12"}}`
	if err := client.SetNotificationMarker(t.Context(), "12"); err != nil {
		t.Error(err)
	}
	if want := (url.Values{"notifications[last_read_id]": {"12"}}); last.method != http.MethodPost || last.path != "/api/v1/markers" ||
		!reflect.DeepEqual(last.form, want) || last.authorization != "Bearer "+secret {
		t.Errorf("got %+v", last)
	}
	body = `{}`
	checkError(t, client.SetNotificationMarker(t.Context(), "12"), ErrOutcomeUnknown)
}

func TestCounts(t *testing.T) {
	body := `{"count":7}`
	client, _ := recorder(t, &body)
	if n, err := client.UnreadNotifications(t.Context()); err != nil || n != 7 {
		t.Errorf("got %d, %v", n, err)
	}
	body = `{"for_bots":"accept","summary":{"pending_requests_count":2,"pending_notifications_count":5}}`
	if held, err := client.HeldBack(t.Context()); err != nil || held != (HeldBack{Users: 2, Notifications: 5}) {
		t.Errorf("got %+v, %v", held, err)
	}
	body = `{"for_not_following":"filter","for_limited_accounts":"filter","summary":{}}`
	if held, err := client.HeldBack(t.Context()); err != nil || held != (HeldBack{Others: true}) {
		t.Errorf("got %+v, %v", held, err)
	}
	body = `{"for_not_following":"drop","for_private_mentions":"filter","for_limited_accounts":"filter","summary":{}}`
	if held, err := client.HeldBack(t.Context()); err != nil || held != (HeldBack{}) {
		t.Errorf("got %+v, %v", held, err)
	}
	// What says nothing must not pass for none.
	body = `{}`
	_, unread := client.UnreadNotifications(t.Context())
	_, held := client.HeldBack(t.Context())
	checkError(t, unread, ErrNotMastodon)
	checkError(t, held, ErrNotMastodon)
}

func TestChangingRelations(t *testing.T) {
	var body string
	client, last := recorder(t, &body)
	ctx := t.Context()
	for path, change := range map[string]func() error{
		"/api/v1/accounts/7/follow":           func() error { return client.Follow(ctx, "7") },
		"/api/v1/accounts/7/unfollow":         func() error { return client.Unfollow(ctx, "7") },
		"/api/v1/follow_requests/7/authorize": func() error { return client.AuthorizeFollowRequest(ctx, "7") },
		"/api/v1/follow_requests/7/reject":    func() error { return client.RejectFollowRequest(ctx, "7") },
	} {
		body = `{"id":"7"}`
		if err := change(); err != nil || last.method != http.MethodPost || last.path != path || len(last.form) != 0 {
			t.Errorf("%s: got %+v, %v", path, last, err)
		}
		// Something else may have answered.
		body = `{}`
		if err := change(); !errors.Is(err, ErrOutcomeUnknown) {
			t.Errorf("%s: got %v", path, err)
		}
	}
}
