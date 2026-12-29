package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"uuid"

	"mikao/internal/misskey"
)

const (
	// maxSuggestions is how many users SuggestUsers returns.
	maxSuggestions = 8
	// maxNameBegun is the longest beginning of a name.
	maxNameBegun = 400
)

// nameBegun is what somebody may have typed of a name, without the first "@".
// The host can be in any script.
var nameBegun = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*)(?:@([\p{L}\p{M}\p{N}.:-]*))?$`)

// SuggestUsers returns users whose names begin with a text, such as "bo" or
// "bob@miss", in the order of the account's server. It is for whoever is typing
// a name: no server but that one is asked, and users that it does not know are
// missing.
func (s *Service) SuggestUsers(ctx context.Context, actor Actor, id uuid.UUID, text string) ([]misskey.User, error) {
	parts := nameBegun.FindStringSubmatch(strings.TrimPrefix(text, "@"))
	if parts == nil || len(text) > maxNameBegun {
		return nil, &InputError{"name", "must be the beginning of a name, like @user or @user@host"}
	}
	username, host := parts[1], strings.ToLower(parts[2])
	found := []misskey.User{}
	err := s.useConnection(ctx, actor, id, ActionConnectionReadProfile, func(ctx context.Context, a *activeAccount) error {
		if err := a.mayWrite(); err != nil {
			return err
		}
		// Servers write their own users without a host.
		hosts := []string{host}
		if own := a.connection.Host; host != "" && host == own {
			hosts = []string{"."}
		} else if host != "" && strings.HasPrefix(own, host) {
			hosts = []string{".", host}
		}
		users, errs := make([][]misskey.User, len(hosts)), make([]error, len(hosts))
		var asking sync.WaitGroup
		for i, host := range hosts {
			asking.Go(func() { users[i], errs[i] = a.SearchUsers(ctx, username, host, maxSuggestions) })
		}
		asking.Wait()
		for i := range hosts {
			if errs[i] != nil {
				return errs[i]
			}
			for _, user := range users[i] {
				isIn := slices.ContainsFunc(found, func(other misskey.User) bool { return other.ID == user.ID })
				if len(found) < maxSuggestions && !isIn && remoteIDPattern.MatchString(user.ID) {
					found = append(found, user)
				}
			}
		}
		if err := a.checkAnswer(found); err != nil {
			return fmt.Errorf("suggest users: %w", err)
		}
		var c completion
		for i := range found {
			c.user(&found[i])
		}
		c.finish(ctx, a)
		return nil
	})
	return found, err
}
