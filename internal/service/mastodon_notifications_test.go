package service_test

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/mastodon"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

type notification = mastodontest.FakeNotification

func (f *reading) notifications(r service.NotificationsRequest) api.NotificationPage {
	f.t.Helper()
	page, err := f.ReadNotifications(f.t.Context(), f.owner, f.c.ID, r)
	must(f.t, err)
	return api.NewNotificationPage(page)
}

const (
	callNotifications = "/api/v1/notifications"
	callUnread        = "/api/v1/notifications/unread_count"
	callHeld          = "/api/v2/notifications/policy"
	callMe            = "/api/v1/accounts/verify_credentials"
	callMarker        = "/api/v1/markers"
	callSetMarker     = "POST /api/v1/markers"
	callStatuses      = "/api/v1/statuses"
)

func TestMastodonNotifications(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	quoted := f.mastodon.AddStatuses(status{By: "bob", HTML: "<p>quoted</p>"})[0]
	own := f.mastodon.AddStatuses(status{By: "ali", HTML: "<p>mine</p>", Quotes: quoted})[0]
	toMe := map[string]any{"in_reply_to_account_id": "1"}
	reply := f.mastodon.AddStatuses(status{By: "eve@far.example", HTML: "<p>an <script>x</script><b>answer</b></p>", ReplyTo: own, More: toMe})[0]
	mention := f.mastodon.AddStatuses(status{By: "bob", HTML: "<p>hi</p>", More: map[string]any{"visibility": "direct"}})[0]
	warning := map[string]any{"moderation_warning": map[string]any{"id": "12", "action": "silence", "text": "Stop <b>it</b>"}}
	f.mastodon.Notify(
		notification{Type: "login", By: "bob"}, // which Misskey has, too
		notification{Type: "brand_new", By: "bob", More: map[string]any{"fallback": map[string]any{"title": `<a href="javascript:x">Bob</a> waved`}}},
		notification{Type: "collection_update", By: "bob", More: map[string]any{"collection": map[string]any{"name": "C", "url": "javascript:x"}}},
		notification{Type: "added_to_collection", By: "bob", More: map[string]any{"collection": map[string]any{"name": "C", "url": "https://x.example/c"}}},
		notification{Type: "admin.report", By: "bob", More: map[string]any{"report": map[string]any{
			"id": "5", "comment": "spam", "target_account": map[string]any{"id": "9", "username": "x", "acct": "x@far.example"}}}},
		notification{Type: "admin.sign_up", By: "bob"},
		notification{Type: "annual_report", By: "ali"},
		notification{Type: "moderation_warning", By: "ali", More: warning},
		notification{Type: "severed_relationships", By: "ali", More: map[string]any{"event": map[string]any{"target_name": "bad.example"}}},
		notification{Type: "quoted_update", By: "bob", Status: quoted},
		notification{Type: "update", By: "bob", Status: quoted},
		notification{Type: "poll", By: "bob", Status: quoted},
		notification{Type: "follow_request", By: "bob"},
		notification{Type: "follow", By: "../x"}, // a name that is none
		notification{Type: "follow", By: "bob"},
		notification{Type: "status", By: "bob", Status: mention},
		notification{Type: "quote", By: "bob", Status: mention},
		notification{Type: "mention", By: "bob", Status: mention},
		notification{Type: "mention", By: "eve@far.example", Status: reply},
		notification{Type: "reblog", By: "bob", Status: own},
		notification{Type: "reblog", By: "eve@far.example", Status: own},
		notification{Type: "favourite", By: "bob", Status: own},
		notification{Type: "favourite", By: "eve@far.example", Status: own},
		notification{Type: "mention", By: "bob"}, // the post is gone
	)
	f.mastodon.HoldBack(2, 5)
	f.mastodon.AskToFollow("bob")
	page := f.notifications(service.NotificationsRequest{Limit: 50})
	f.wantCalls("the first part", callNotifications, callUnread, callHeld, callMe, callStatuses)

	var got []string
	for _, n := range page.Items {
		var by []string
		for _, u := range n.By {
			by = append(by, u.User.Username+u.Reaction)
		}
		line := string(n.Type) + "/" + n.MisskeyType + " " + strings.Join(by, ",")
		if n.Note != nil {
			line += " " + n.Note.Text
		}
		got = append(got, strings.Join(slices.DeleteFunc([]string{line, n.Subject, n.Text, strings.TrimPrefix(n.URL, f.mastodon.URL)}, func(s string) bool { return s == "" }), " | "))
	}
	want := []string{
		"mention/mention bob",
		"reaction/favourite eve\u2764,bob\u2764 mine",
		"renote/reblog eve,bob mine",
		"reply/mention eve an answer",
		"mention/mention bob hi",
		"quote/quote bob hi",
		"note/status bob hi",
		"follow/follow bob",
		"follow/follow ",
		"receiveFollowRequest/follow_request bob",
		"pollEnded/poll  quoted",
		"edited/update bob quoted",
		"quotedEdited/quoted_update bob quoted",
		"followsLost/severed_relationships  | bad.example | /severed_relationships",
		"moderationWarning/moderation_warning  | silence | Stop <b>it</b> | /disputes/strikes/12",
		"yearInReview/annual_report ",
		"userSignedUp/admin.sign_up bob",
		"userReported/admin.report bob | @x@far.example | spam | /admin/reports/5",
		"collected/added_to_collection bob | C | https://x.example/c",
		"collectionEdited/collection_update bob | C",
		"other/brand_new bob | Bob waved",
		"other/login bob",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if r := page.Items[3].Note; r.Reply == nil || r.Reply.Note == nil || r.Reply.Note.Text != "mine" {
		t.Errorf("the reply does not show what it replies to: %s", asText(r))
	}
	if n := page.Items[2].Note; n.ID != own || n.Renote == nil || n.Renote.Note == nil || n.Renote.Note.Text != "quoted" {
		t.Errorf("a boosted post that quotes another one: got %s", asText(n))
	}
	if page.Next != nil || page.Unread == nil || *page.Unread != 24 || page.FollowRequests == nil || !*page.FollowRequests {
		t.Errorf("got %s", asText(page))
	}
	if h := page.HeldBack; h == nil || *h.Users != 2 || *h.Notifications != 5 || h.URL != f.mastodon.URL+"/notifications/requests" {
		t.Errorf("got %s", asText(h))
	}
}

func TestMastodonNotificationsThatFiltersHide(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	filtered := func(action string, contexts ...string) string {
		return f.mastodon.AddStatuses(status{
			By: "bob", HTML: "<p>secret words</p>", More: map[string]any{"filtered": mastodontest.Filtered("My filter", action, contexts...)},
		})[0]
	}
	all := f.mastodon.Notify(
		notification{Type: "mention", By: "bob", Status: filtered("hide", "home")},
		notification{Type: "mention", By: "bob", Status: filtered("warn", "notifications")},
		notification{Type: "mention", By: "bob", Status: filtered("hide", "notifications")},
	)
	page := f.notifications(service.NotificationsRequest{})
	if len(page.Items) != 3 || *page.Newest != all[2] {
		t.Fatalf("got %s", asText(page))
	}
	hidden, covered, shown := page.Items[0], page.Items[1], page.Items[2]
	if !hidden.Note.Filtered.Hidden || strings.Contains(asText(hidden), "secret") || len(hidden.By) != 1 || !strings.Contains(asText(hidden), "My filter") {
		t.Errorf("hidden: got %s", asText(hidden))
	}
	if covered.Note.Filtered.Hidden || !strings.Contains(asText(covered.Note), "My filter") {
		t.Errorf("covered: got %s", asText(covered))
	}
	if strings.Contains(asText(shown), "My filter") {
		t.Errorf("a filter for another place: got %s", asText(shown))
	}
}

func TestMastodonNotificationParts(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	var all []notification
	for range 100 { // The ids get longer twice.
		all = append(all, notification{Type: "follow", By: "bob"})
	}
	ids := f.mastodon.Notify(all...)
	slices.Reverse(ids)

	var got []string
	for r := (service.NotificationsRequest{Limit: 40}); ; {
		page := f.notifications(r)
		for _, n := range page.Items {
			got = append(got, n.ID)
		}
		if r.Until != "" {
			f.wantCalls("an older part", callNotifications)
			if page.Unread != nil || page.HeldBack != nil {
				t.Errorf("an older part has %s", asText(page))
			}
		} else {
			f.wantCalls("the newest part", callNotifications, callUnread, callHeld, callMe)
		}
		if page.Next == nil {
			break
		}
		r.Until = *page.Next
	}
	if !slices.Equal(got, ids) {
		t.Errorf("got %v", got)
	}
	// Mastodon gives 80 at once, those that directly follow.
	after := f.notifications(service.NotificationsRequest{Since: ids[99]})
	if len(after.Items) != 80 || after.Items[79].ID != ids[98] || *after.Newest != after.Items[0].ID {
		t.Errorf("got %d from %s on, newest %s", len(after.Items), after.Items[len(after.Items)-1].ID, *after.Newest)
	}
}

func TestMastodonHeldBackUnknown(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	if h := f.notifications(service.NotificationsRequest{}).HeldBack; h == nil || *h.Users != 0 || h.Others {
		t.Errorf("nothing: got %s", asText(h))
	}
	f.mastodon.HoldBackOthers()
	if h := f.notifications(service.NotificationsRequest{}).HeldBack; *h.Users != 0 || !h.Others {
		t.Errorf("others: got %s", asText(h))
	}
	f.mastodon.Fail(callHeld, 500)
	f.mastodon.Fail(callUnread, 500)
	page := f.notifications(service.NotificationsRequest{})
	if page.Unread != nil || page.HeldBack == nil || page.HeldBack.Users != nil || page.HeldBack.Notifications != nil {
		t.Errorf("got %s", asText(page))
	}
	if page.Next != nil || page.Newest != nil || len(page.Items) != 0 {
		t.Errorf("got %s", asText(page))
	}
}

func TestMastodonMarkRead(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	follow := notification{Type: "follow", By: "bob"}
	mark := func(what string, seen *string) service.ReadMark {
		t.Helper()
		got, err := f.MarkNotificationsRead(t.Context(), f.owner, f.c.ID, seen)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return got
	}
	want := func(what string, id string) {
		t.Helper()
		if n := strconv.Itoa(f.mastodon.Marker("ali")); n != id {
			t.Errorf("%s: the marker is at %s, want %s", what, n, id)
		}
	}
	none := ""
	if got := mark("without any", &none); !got.Marked {
		t.Errorf("got %+v", got)
	}
	f.wantCalls("without any", callNotifications)
	mark("without any, all", nil)
	f.wantCalls("without any, all", callNotifications)

	ids := f.mastodon.Notify(follow, follow, follow) // 8, 9, 10
	for _, seen := range []string{"", ids[1]} {
		got := mark("newer ones", &seen)
		if got.Marked || got.Newer.Newest != ids[2] {
			t.Errorf("newer than %q: got %+v", seen, got)
		}
		f.wantCalls("newer ones", callNotifications)
	}
	want("newer ones", "0")

	// One that arrives while mikao marks stays unread.
	var late []string
	f.mastodon.Before(callMarker, func() { late = f.mastodon.Notify(follow) })
	if got := mark("seen", &ids[2]); !got.Marked || got.Unchecked || len(got.Newer.Groups) > 0 {
		t.Errorf("got %+v", got)
	}
	f.wantCalls("seen", callNotifications, callNotifications, callMarker, callSetMarker)
	want("seen", ids[2])
	if page := f.notifications(service.NotificationsRequest{}); *page.Unread != 1 {
		t.Errorf("%d are unread", *page.Unread)
	}

	// Another program was there first, and has read more.
	f.mastodon.Calls()
	f.mastodon.SetMarker("ali", 500)
	mark("read elsewhere", &late[0])
	f.wantCalls("read elsewhere", callNotifications, callNotifications, callMarker)
	want("read elsewhere", "500")

	// All, whatever they are.
	f.mastodon.SetMarker("ali", 9)
	mark("all", nil)
	f.wantCalls("all", callNotifications, callMarker, callSetMarker)
	want("all", late[0])

	// Nothing that is still to come becomes read, whatever was named.
	f.mastodon.SetMarker("ali", 9)
	invented := "123456789"
	if got := mark("one that does not exist", &invented); !got.Marked {
		t.Errorf("got %+v", got)
	}
	want("one that does not exist", late[0])
}

func TestMastodonMarkReadFails(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	id := f.mastodon.Notify(notification{Type: "follow", By: "bob"})[0]
	mark := func() error {
		_, err := f.MarkNotificationsRead(t.Context(), f.owner, f.c.ID, &id)
		return err
	}
	marker := callMarker
	f.mastodon.Fail(callNotifications, 500)
	wantError(t, "nobody knows what is newer", mark(), misskey.ErrUnavailable)
	f.mastodon.Fail(callNotifications, 0)
	f.mastodon.Fail(marker, 500)
	wantError(t, "nobody knows where the marker is", mark(), misskey.ErrUnavailable)
	f.mastodon.Fail(marker, 0)
	if n := f.mastodon.Marker("ali"); n != 0 {
		t.Errorf("the marker is at %d", n)
	}
	f.mastodon.Calls()

	// The answer to the change gets lost. mikao does not repeat it.
	f.mastodon.Before(marker, func() {
		// The next answer is that to the change.
		f.mastodon.Before(marker, func() { f.mastodon.FailAfter(marker, 502) })
	})
	wantError(t, "no clear answer", mark(), misskey.ErrOutcomeUnknown)
	f.wantCalls("no clear answer", callNotifications, callNotifications, callMarker, callSetMarker)
	f.mastodon.FailAfter(marker, 0)

	// Another program moves the marker at the same moment, which Mastodon
	// answers with a conflict.
	f.mastodon.SetMarker("ali", 0)
	conflict := func(after func()) {
		f.mastodon.Calls()
		f.mastodon.Before(marker, func() {
			f.mastodon.Before(marker, func() {
				f.mastodon.Fail(marker, http.StatusConflict)
				f.mastodon.Before(marker, after)
			})
		})
	}
	conflict(func() { f.mastodon.Fail(marker, 0) })
	must(t, mark())
	f.wantCalls("one conflict", callNotifications, callNotifications, callMarker, callSetMarker, callMarker, callSetMarker)
	if n := strconv.Itoa(f.mastodon.Marker("ali")); n != id {
		t.Errorf("the marker is at %s", n)
	}
	conflict(func() { f.mastodon.Fail(marker, 0); f.mastodon.SetMarker("ali", 700) })
	f.mastodon.SetMarker("ali", 0)
	must(t, mark())
	if n := f.mastodon.Marker("ali"); n != 700 {
		t.Errorf("the marker has gone back to %d", n)
	}
}

func TestMastodonCountUnread(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.Service = f.process(service.WithCache(redistest.New(t), quiet()))
	count := func() []service.Unread {
		t.Helper()
		counts, err := f.CountUnread(t.Context(), f.owner)
		must(t, err)
		if len(counts) != 1 {
			t.Fatalf("got %+v", counts)
		}
		return counts
	}
	id := f.mastodon.Notify(notification{Type: "follow", By: "bob"})[0]
	if got := count()[0]; got.Count == nil || *got.Count != 1 || *got.FollowRequests {
		t.Errorf("got %+v", got)
	}
	f.wantCalls("the first time", callUnread, callMe)
	f.mastodon.AskToFollow("bob")
	count()
	f.wantCalls("within the minute")

	_, err := f.MarkNotificationsRead(t.Context(), f.owner, f.c.ID, &id)
	must(t, err)
	f.mastodon.Calls()
	if got := count()[0]; *got.Count != 0 || !*got.FollowRequests {
		t.Errorf("after marking: got %+v", got)
	}
	f.wantCalls("after marking", callUnread, callMe)
}

// A connection of an older mikao goes on as it was, says what it lacks, and
// asks for nothing that its token does not allow.
func TestMastodonTokensOfBefore(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.fromBefore(f.mastodon, mastodon.ReadScopes...)
	c, err := f.GetConnection(t.Context(), f.owner, f.c.ID)
	must(t, err)
	if !slices.Equal(c.Permissions.Granted, []misskey.Permission{"read:account"}) || !slices.Contains(c.Lacks(), "read:notifications") || !slices.Contains(c.Lacks(), "write:notifications") {
		t.Errorf("got %+v", c.Permissions)
	}
	f.timeline(service.TimelineHome, service.NotesRequest{})
	f.mastodon.Calls()

	_, err = f.ReadNotifications(t.Context(), f.owner, f.c.ID, service.NotificationsRequest{})
	wantError(t, "notifications", err, service.ErrApprovalNeeded)
	_, err = f.MarkNotificationsRead(t.Context(), f.owner, f.c.ID, nil)
	wantError(t, "marking", err, misskey.ErrPermissionMissing)
	bob := service.UserRef{ID: "1000"}
	for what, do := range map[string]func() error{
		"follow":   func() error { _, err := f.Follow(t.Context(), f.owner, f.c.ID, bob); return err },
		"unfollow": func() error { _, err := f.Unfollow(t.Context(), f.owner, f.c.ID, bob); return err },
		"cancel":   func() error { _, err := f.CancelFollowRequest(t.Context(), f.owner, f.c.ID, bob); return err },
		"accept":   func() error { return f.AcceptFollowRequest(t.Context(), f.owner, f.c.ID, bob) },
		"reject":   func() error { return f.RejectFollowRequest(t.Context(), f.owner, f.c.ID, bob) },
	} {
		wantError(t, what, do(), service.ErrApprovalNeeded)
	}
	if counts, err := f.CountUnread(t.Context(), f.owner); err != nil || len(counts) != 0 {
		t.Errorf("got %+v, %v", counts, err)
	}
	f.wantCalls("what the token does not allow")

	// The old token was enough to see who asks to follow the account.
	f.mastodon.AskToFollow("bob")
	requests, err := f.ReadFollowRequests(t.Context(), f.owner, f.c.ID, service.PageRequest{})
	if err != nil || len(requests.Items) != 1 {
		t.Errorf("got %+v, %v", requests, err)
	}

	// A check is no way to get more.
	checked, err := f.CheckConnection(t.Context(), f.owner, f.c.ID)
	if err != nil || checked.State != service.StateActive || !slices.Equal(checked.Lacks(), c.Lacks()) {
		t.Errorf("got %+v, %v", checked, err)
	}

	got := f.approveAgain(f.owner, f.c, f.mastodon, "ali")
	if got.Err != nil || got.Connection.ID != f.c.ID || len(got.Connection.Lacks()) != 0 {
		t.Errorf("got %+v", got)
	}
	if tokens := f.mastodon.Tokens(); len(tokens) != 1 || tokens[0] == f.token || f.count("oauth_apps") != 1 {
		t.Errorf("valid are %v", tokens)
	}
	f.notifications(service.NotificationsRequest{})
}
