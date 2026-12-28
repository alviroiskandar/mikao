package api

import (
	"encoding/json"
	"testing"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/richtext"
	"mikao/internal/service"
)

func TestWhatOtherServersTellOfNotes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 28, 19, 0, 0, 0, time.FixedZone("", 7*3600))
	voters := -1
	text := "hello"
	n := misskey.Note{
		ID: "1", Text: &text, ReplyID: "2", RenoteID: "3", Poll: &misskey.Poll{},
		Extra: &misskey.NoteExtra{
			Content: []richtext.ContentNode{{Kind: richtext.KindPre, Text: "hello"}}, EditedAt: &at, LeftOut: true,
			QuoteState: misskey.QuotePending, Renoted: true, Filters: []string{"No"}, VotesHidden: true, Voters: &voters,
		},
	}
	got := NewNote(n)
	// Of notes that were not sent, nobody knows whether they are deleted.
	if got.Reply.Deleted || got.Renote.Deleted {
		t.Errorf("got %+v, %+v", got.Reply, got.Renote)
	}
	data, err := json.Marshal([]any{got.Content, got.EditedAt, got.QuoteState, got.Renoted, got.Filtered, got.Poll})
	if err != nil {
		t.Fatal(err)
	}
	if want := `[[{"kind":"pre","text":"hello"}],"2026-12-28T12:00:00Z","pending",true,{"by":["No"],"hidden":false},` +
		`{"multiple":false,"expiresAt":null,"choices":[],"votesHidden":true,"voters":0}]`; string(data) != want {
		t.Errorf("got  %s\nwant %s", data, want)
	}

	// An empty text is there, though it has no nodes.
	n.Extra = &misskey.NoteExtra{Content: []richtext.ContentNode{}, FilteredOut: true}
	data, err = json.Marshal(NewNote(n))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if content, ok := fields["content"].([]any); !ok || len(content) != 0 {
		t.Errorf("got %s", data)
	}
	if filtered, _ := fields["filtered"].(map[string]any); filtered["hidden"] != true || filtered["by"] == nil {
		t.Errorf("got %s", data)
	}
}

func TestWhatOtherServersTellOfUsers(t *testing.T) {
	t.Parallel()
	at := time.Now()
	u := misskey.UserDetail{
		Fields: []misskey.ProfileField{{Name: "a", Value: "b"}, {Name: "c"}},
		Extra: &misskey.UserExtra{
			Description: []richtext.ContentNode{}, Address: "ali@example.com",
			Fields: []misskey.FieldExtra{{Value: []richtext.ContentNode{}, VerifiedAt: &at}},
		},
	}
	p := NewProfile(service.Profile{User: u})
	if p.Content == nil || p.Address != "ali@example.com" || p.Fields[0].Content == nil || p.Fields[0].VerifiedAt == nil || p.Fields[1].Content != nil {
		t.Errorf("got %+v", p)
	}
}
