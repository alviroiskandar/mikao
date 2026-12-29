package mastodontest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// The sample thread is by alice, with a picture behind a content warning. Two of
// its replies match filters of alice: one covers, and one hides a post.
const (
	SampleThread = "A thread with a picture."
	CoveredText  = "This matches the sample filter that covers."
	HiddenText   = "This matches the sample filter that hides."
)

// userNames are the accounts that get a token. Tests only read with the first
// two. deploy/mastodon/accounts.rb makes more.
var userNames = []string{"alice", "bob", "carol", "dave"}

// outOfBand has the instance show the code instead of sending the browser
// somewhere.
const outOfBand = "urn:ietf:wg:oauth:2.0:oob"

// Seed gives the accounts of the instance tokens, and makes sample posts.
// It makes only what is missing, so it can run again after a failure or on
// a seeded instance. It calls save whenever in has changed.
func (in *Instance) Seed(ctx context.Context, save func() error) error {
	var about struct {
		Version string `json:"version"`
		Domain  string `json:"domain"`
	}
	if err := in.Call(ctx, "", http.MethodGet, "/api/v2/instance", nil, &about); err != nil {
		return err
	}
	in.Version, in.AccountDomain = about.Version, about.Domain
	if in.App.ClientID == "" || in.Scopes != Scopes {
		in.App, in.Scopes = App{}, Scopes
		for i := range in.Users {
			in.Users[i].Token = ""
		}
		params := map[string]string{"client_name": "mikao", "redirect_uris": outOfBand, "scopes": Scopes}
		if err := in.Call(ctx, "", http.MethodPost, "/api/v1/apps", params, &in.App); err != nil {
			return err
		}
		if err := save(); err != nil {
			return err
		}
	}
	for i, name := range userNames {
		if len(in.Users) == i {
			in.Users = append(in.Users, Account{Username: name})
		}
		user := &in.Users[i]
		if user.Token == "" {
			token, err := in.NewToken(ctx, name, Scopes)
			if err != nil {
				return fmt.Errorf("a token for %s: %w", name, err)
			}
			user.Token = token
		}
		if err := in.Call(ctx, user.Token, http.MethodGet, "/api/v1/accounts/verify_credentials", nil, user); err != nil {
			return fmt.Errorf("%w; \"make mastodon-reset\" begins anew", err)
		}
		if err := save(); err != nil {
			return err
		}
	}
	return in.ensurePosts(ctx, in.Users[0], in.Users[1])
}

// NewToken returns a token of the App for some of its scopes, which the
// account approves. It is always the same for the same scopes.
func (in *Instance) NewToken(ctx context.Context, username, scopes string) (string, error) {
	back, err := in.Approve(ctx, username, in.URL+"/oauth/authorize?"+url.Values{
		"client_id": {in.App.ClientID}, "redirect_uri": {outOfBand}, "response_type": {"code"}, "scope": {scopes},
	}.Encode())
	if err != nil {
		return "", err
	}
	var answer struct {
		Token string `json:"access_token"`
	}
	err = in.Call(ctx, "", http.MethodPost, "/oauth/token", map[string]string{
		"grant_type": "authorization_code", "code": back.Query().Get("code"), "redirect_uri": outOfBand,
		"client_id": in.App.ClientID, "client_secret": in.App.ClientSecret,
	}, &answer)
	if err == nil && answer.Token == "" {
		err = errors.New("the answer has no token")
	}
	return answer.Token, err
}

// ensurePosts makes the sample posts. It recognises them by their text.
func (in *Instance) ensurePosts(ctx context.Context, alice, bob Account) error {
	// Following first, so that the home timelines get the posts too.
	for _, pair := range [][2]Account{{alice, bob}, {bob, alice}} {
		if err := in.Call(ctx, pair[0].Token, http.MethodPost, "/api/v1/accounts/"+pair[1].ID+"/follow", nil, nil); err != nil {
			return err
		}
	}

	type post struct {
		ID      string `json:"id"`
		Content string `json:"content"`
	}
	existing := map[string][]post{}
	for _, a := range []Account{alice, bob} {
		var list []post
		if err := in.Call(ctx, a.Token, http.MethodGet, "/api/v1/accounts/"+a.ID+"/statuses?limit=40", nil, &list); err != nil {
			return err
		}
		existing[a.ID] = list
	}
	ensure := func(a Account, text string, params map[string]any) (string, error) {
		for _, p := range existing[a.ID] {
			if strings.Contains(p.Content, text) {
				return p.ID, nil
			}
		}
		if params == nil {
			params = map[string]any{}
		}
		status, _ := params["prefix"].(string)
		delete(params, "prefix")
		params["status"] = status + text
		if params["visibility"] == nil {
			params["visibility"] = "public"
		}
		var created post
		err := in.Call(ctx, a.Token, http.MethodPost, "/api/v1/statuses", params, &created)
		return created.ID, err
	}

	hello, err := ensure(alice, "Hello from alice!", nil)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		by     Account
		text   string
		params map[string]any
	}{
		{alice, "A tag and a link:", map[string]any{"prefix": "#mikao https://example.com/a/long/path/to/a/page "}},
		{alice, "The text behind a content warning.", map[string]any{"spoiler_text": "Sample warning"}},
		{alice, "Only followers can read this.", map[string]any{"visibility": "private"}},
		{alice, "Which one?", map[string]any{"poll": map[string]any{"options": []string{"This one", "That one"}, "expires_in": 2_000_000}}},
		{bob, "a reply to you.", map[string]any{"prefix": "@alice ", "in_reply_to_id": hello}},
		{bob, "A quote of what alice wrote.", map[string]any{"quoted_status_id": hello}},
		{bob, "only you can read this.", map[string]any{"prefix": "@alice ", "visibility": "direct"}},
	} {
		if _, err := ensure(p.by, p.text, p.params); err != nil {
			return err
		}
	}
	if err := in.ensureFilters(ctx, alice); err != nil {
		return err
	}
	if !slices.ContainsFunc(existing[alice.ID], func(p post) bool { return strings.Contains(p.Content, SampleThread) }) {
		picture, err := in.Upload(ctx, alice.Token, "A sample picture")
		if err != nil {
			return err
		}
		top, err := ensure(alice, SampleThread, map[string]any{"media_ids": []string{picture}, "sensitive": true, "spoiler_text": "A sample picture inside"})
		if err != nil {
			return err
		}
		for _, r := range []struct {
			by   Account
			text string
		}{{bob, "A reply in the sample thread."}, {bob, CoveredText}, {bob, HiddenText}} {
			if _, err := ensure(r.by, r.text, map[string]any{"in_reply_to_id": top}); err != nil {
				return err
			}
		}
	}
	// Doing these twice changes nothing.
	for _, action := range []string{"favourite", "reblog"} {
		if err := in.Call(ctx, bob.Token, http.MethodPost, "/api/v1/statuses/"+hello+"/"+action, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// ensureFilters makes the filters of an account that the samples match.
func (in *Instance) ensureFilters(ctx context.Context, a Account) error {
	type filter struct {
		Title string `json:"title"`
	}
	var existing []filter
	if err := in.Call(ctx, a.Token, http.MethodGet, "/api/v2/filters", nil, &existing); err != nil {
		return err
	}
	for _, f := range []struct{ title, action, keyword string }{
		{"Sample cover", "warn", "sample filter that covers"}, {"Sample hiding", "hide", "sample filter that hides"},
	} {
		if slices.ContainsFunc(existing, func(has filter) bool { return has.Title == f.title }) {
			continue
		}
		err := in.Call(ctx, a.Token, http.MethodPost, "/api/v2/filters", map[string]any{
			"title": f.title, "filter_action": f.action, "context": []string{"home", "public", "thread", "account"},
			"keywords_attributes": []map[string]any{{"keyword": f.keyword, "whole_word": false}},
		}, nil)
		if err != nil {
			return err
		}
	}
	return nil
}
