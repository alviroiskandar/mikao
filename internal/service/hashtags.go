package service

import (
	"context"
	"strings"
	"time"
	"unicode"
	"uuid"

	"mikao/internal/cache"
	"mikao/internal/misskey"
)

const (
	// maxHashtags is how many PopularHashtags returns.
	maxHashtags = 10
	// maxHashtagName is longer than servers allow, in bytes.
	maxHashtagName = 1024
)

// hashtags change slowly, and Misskey itself has an answer cached for a minute.
var hashtags = cache.NewKind[[]misskey.Hashtag]("hashtags", 5*time.Minute)

// PopularHashtags returns up to 10 hashtags that many use at the time, as the
// account's server has them, the most popular first. The answer can be 5 minutes
// old.
func (s *Service) PopularHashtags(ctx context.Context, actor Actor, id uuid.UUID) ([]misskey.Hashtag, error) {
	var found []misskey.Hashtag
	err := s.useConnection(ctx, actor, id, ActionConnectionReadTimeline, func(ctx context.Context, a *activeAccount) (err error) {
		found, err = cachedRead(ctx, a, hashtags, nil, func(ctx context.Context) ([]misskey.Hashtag, error) {
			all, err := a.PopularHashtags(ctx)
			return usableHashtags(all), err
		})
		return err
	})
	return found, err
}

// usableHashtags leaves out what is no name of a hashtag.
func usableHashtags(all []misskey.Hashtag) []misskey.Hashtag {
	list := make([]misskey.Hashtag, 0, maxHashtags)
	for _, tag := range all {
		isOdd := func(r rune) bool {
			return unicode.IsSpace(r) || !unicode.IsGraphic(r) && r != '\u200c' && r != '\u200d' || r == '#'
		}
		if tag.Name == "" || len(tag.Name) > maxHashtagName || strings.ContainsFunc(tag.Name, isOdd) || len(list) == maxHashtags {
			continue
		}
		tag.Users = max(tag.Users, 0)
		list = append(list, tag)
	}
	return list
}
