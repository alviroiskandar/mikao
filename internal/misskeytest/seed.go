package misskeytest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"
)

const adminName = "admin"

var userNames = []string{"alice", "bob"}

// Misskey allows one attempt to sign in a second and ten an hour for each
// client address.
var signInPause = 1100 * time.Millisecond

// Seed gives the instance an administrator, two users with access tokens
// and sample notes. It makes only what is missing, so it can run again
// after a failure or on a seeded instance. It calls save whenever in
// has changed.
func (in *Instance) Seed(ctx context.Context, save func() error) error {
	var meta struct {
		Version      string `json:"version"`
		RequireSetup bool   `json:"requireSetup"`
	}
	if err := in.Call(ctx, "", "meta", nil, &meta); err != nil {
		return err
	}
	if in.Version != meta.Version {
		in.Version = meta.Version
		if err := save(); err != nil {
			return err
		}
	}

	if !meta.RequireSetup && in.Admin.Password == "" {
		return errors.New("the instance has an administrator whose password is not in the credentials file")
	}
	if err := in.ensureAccount(ctx, &in.Admin, adminName, meta.RequireSetup, save); err != nil {
		return err
	}
	if len(in.Users) == 0 {
		// An instance for tests has no business with other servers. Those
		// that were seeded before stay as they are.
		params := map[string]string{"federation": "none"}
		if err := in.Call(ctx, in.Admin.NativeToken, "admin/update-meta", params, nil); err != nil {
			return err
		}
	}
	if in.Unlimited == "" {
		limited, err := in.limitsEverything(ctx)
		if err != nil {
			return err
		}
		if limited {
			if in.Unlimited, err = in.createUnlimited(ctx); err != nil {
				return err
			}
			if err := save(); err != nil {
				return err
			}
		}
	}
	for i, name := range userNames {
		if len(in.Users) == i {
			in.Users = append(in.Users, Account{})
		}
		user := &in.Users[i]
		if err := in.ensureAccount(ctx, user, name, false, save); err != nil {
			return err
		}
		if err := in.ensureToken(ctx, user, save); err != nil {
			return err
		}
	}
	return in.ensureNotes(ctx, in.Users[0], in.Users[1])
}

func (in *Instance) ensureAccount(ctx context.Context, a *Account, name string, first bool, save func() error) error {
	if a.Password == "" || first {
		// The password is saved before the account exists. If this
		// program dies in between, the next run can still sign in.
		*a = Account{Username: name, Password: rand.Text()}
		if err := save(); err != nil {
			return err
		}
	}
	if a.NativeToken != "" {
		err := in.Call(ctx, a.NativeToken, "i", nil, nil)
		if err == nil || ErrorCode(err) != "AUTHENTICATION_FAILED" {
			return err
		}
	}

	exists := false
	if !first {
		err := in.Call(ctx, in.Admin.NativeToken, "users/show", map[string]string{"username": name}, nil)
		if err != nil && ErrorCode(err) != "NO_SUCH_USER" {
			return err
		}
		exists = err == nil
	}
	if exists {
		id, token, err := in.signIn(ctx, name, a.Password)
		if err != nil {
			return fmt.Errorf("signing in as %s: %w", name, err)
		}
		a.ID, a.NativeToken = id, token
		return save()
	}

	created, err := in.createAccount(ctx, in.Admin.NativeToken, name, a.Password)
	if err != nil {
		return err
	}
	*a = created
	return save()
}

func (in *Instance) signIn(ctx context.Context, name, password string) (id, token string, err error) {
	select {
	case <-ctx.Done():
		return "", "", ctx.Err()
	case <-time.After(signInPause):
	}
	var answer struct {
		ID    string `json:"id"`
		Token string `json:"i"`
	}
	params := map[string]string{"username": name, "password": password}
	if err := in.Call(ctx, "", "signin-flow", params, &answer); err != nil {
		return "", "", err
	}
	if answer.Token == "" {
		return "", "", errors.New("the password alone is not enough")
	}
	return answer.ID, answer.Token, nil
}

func (in *Instance) ensureToken(ctx context.Context, a *Account, save func() error) error {
	if a.Token != "" {
		err := in.Call(ctx, a.Token, "i", nil, nil)
		if err != nil && ErrorCode(err) != "AUTHENTICATION_FAILED" {
			return err
		}
		if err == nil {
			if slices.Equal(a.Permissions, Permissions) {
				return nil
			}
			params := map[string]string{"token": a.Token}
			if err := in.Call(ctx, a.NativeToken, "i/revoke-token", params, nil); err != nil {
				return err
			}
		}
	}
	token, err := in.createToken(ctx, a.NativeToken, Permissions)
	if err != nil {
		return err
	}
	a.Token, a.Permissions = token, Permissions
	return save()
}

type note struct {
	ID         string  `json:"id"`
	Text       string  `json:"text"`
	MyReaction *string `json:"myReaction"`
}

// ensureNotes makes the sample notes. It recognises them by their text.
func (in *Instance) ensureNotes(ctx context.Context, alice, bob Account) error {
	notes := map[string]note{}
	for _, a := range []Account{alice, bob} {
		var list []note
		params := map[string]any{"userId": a.ID, "limit": 100, "withReplies": true}
		if err := in.Call(ctx, a.Token, "users/notes", params, &list); err != nil {
			return err
		}
		for _, n := range list {
			notes[a.ID+n.Text] = n
		}
	}
	ensure := func(a Account, text string, params map[string]any) (string, error) {
		if n, ok := notes[a.ID+text]; ok {
			return n.ID, nil
		}
		if params == nil {
			params = map[string]any{}
		}
		params["text"] = text
		var created struct {
			CreatedNote note `json:"createdNote"`
		}
		err := in.Call(ctx, a.Token, "notes/create", params, &created)
		return created.CreatedNote.ID, err
	}

	// Following first, so that the home timelines get the notes too.
	for _, pair := range [][2]Account{{alice, bob}, {bob, alice}} {
		params := map[string]string{"userId": pair[1].ID}
		err := in.Call(ctx, pair[0].Token, "following/create", params, nil)
		if err != nil && ErrorCode(err) != "ALREADY_FOLLOWING" {
			return err
		}
	}

	hello, err := ensure(alice, "Hello from **alice**! #mikao", nil)
	if err != nil {
		return err
	}
	for _, n := range []struct {
		by     Account
		text   string
		params map[string]any
	}{
		{alice, "The text behind a content warning.", map[string]any{"cw": "Sample warning"}},
		{alice, "Only followers can read this.", map[string]any{"visibility": "followers"}},
		{alice, "Which one?", map[string]any{"poll": map[string]any{"choices": []string{"This one", "That one"}}}},
		{bob, "A reply to alice.", map[string]any{"replyId": hello}},
		{bob, "A quote of alice's note.", map[string]any{"renoteId": hello}},
		{bob, "Only alice can read this.", map[string]any{"visibility": "specified", "visibleUserIds": []string{alice.ID}}},
	} {
		if _, err := ensure(n.by, n.text, n.params); err != nil {
			return err
		}
	}

	params := map[string]string{"noteId": hello, "reaction": "👍"}
	err = in.Call(ctx, bob.Token, "notes/reactions/create", params, nil)
	if err != nil && ErrorCode(err) != "ALREADY_REACTED" {
		return err
	}
	return nil
}
