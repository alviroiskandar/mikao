package api_test

import (
	"testing"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// Scripts rely on this text.
func TestPostedJSON(t *testing.T) {
	t.Parallel()
	c := service.Connection{Username: "ali", Host: "misskey.example"}
	if got, want := asJSON(t, api.NewPosted(c, service.Posted{ID: "a"})), `{"account":"ali@misskey.example","id":"a","note":null,"warning":""}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got, want := asJSON(t, api.NewChangedNote(c, nil)), `{"account":"ali@misskey.example","note":null}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	n := misskeyNote("a")
	if got := api.NewPosted(c, service.Posted{ID: "a", Note: &n}); got.Note == nil || got.Note.Text != "text of a" {
		t.Errorf("got %+v", got)
	}
}

func TestComposerJSON(t *testing.T) {
	t.Parallel()
	if got, want := asJSON(t, api.NewComposer(service.Composer{PostRules: service.PostRules{Limits: service.Limits{
		TextLimit: 1, CWLimit: 2, FileLimit: 3, MaxFiles: 4, DescriptionLimit: 5, MaxChoices: 6, ChoiceLimit: 7,
		ImageLimit: 8, URLLength: 9, PollsEnd: true, MinOpenFor: 10, MaxOpenFor: 11,
	}, LocalNotes: service.LocalNotesKept, Defaults: service.PostDefaults{Visibility: "public", Sensitive: true, Language: "en"}}, Visibility: "home"})),
		`{"textLimit":1,"cwLimit":2,"fileLimit":3,"imageLimit":8,"urlLength":9,"maxFiles":4,"descriptionLimit":5,"maxChoices":6,"choiceLimit":7,`+
			`"pollsEnd":true,"minOpenFor":10,"maxOpenFor":11,"localNotes":"kept","visibility":"home","sensitive":true,"language":"en","target":null}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	composer := api.NewComposer(service.Composer{Target: &service.Target{
		Note: misskeyNote("a"), Visibilities: []misskey.Visibility{misskey.VisibilitySpecified}, Omitted: 1,
	}})
	if got := composer.Target; got.Note.ID != "a" || len(got.Visibilities) != 1 || got.Recipients == nil || got.Omitted != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestEmojiListJSON(t *testing.T) {
	t.Parallel()
	got := asJSON(t, api.NewEmojiList([]service.Emoji{
		{Name: "a", URL: "u"}, {Name: "b", URL: "u", Category: "c", Aliases: []string{"d"}, Sensitive: true, LocalOnly: true, Restricted: true},
	}))
	want := `{"items":[{"name":"a","url":"u"},` +
		`{"name":"b","url":"u","category":"c","aliases":["d"],"sensitive":true,"localOnly":true,"restricted":true}]}`
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := asJSON(t, api.NewEmojiList(nil)); got != `{"items":[]}` {
		t.Errorf("got %s", got)
	}
}
