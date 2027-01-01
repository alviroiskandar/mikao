package service

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

var errHashtag = &InputError{"hashtag", "is not the name of a hashtag"}

// ReadHashtag returns a part of the notes with a hashtag, as an account sees
// them. The name can begin with "#". The error is ErrTimelineOff if the server
// shows nobody the notes of hashtags.
func (s *Service) ReadHashtag(ctx context.Context, actor Actor, id uuid.UUID, name string, r NotesRequest) (NotePage, error) {
	// Before the use is recorded.
	name = strings.TrimPrefix(name, "#")
	if !isHashtag(name) {
		return NotePage{}, errHashtag
	}
	if _, err := r.paging(); err != nil {
		return NotePage{}, err
	}
	var page NotePage
	err := s.useConnection(ctx, actor, id, ActionConnectionReadTimeline, func(ctx context.Context, a *activeAccount) (err error) {
		page, err = a.notes(ctx, r, func(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
			return a.HashtagNotes(ctx, name, p)
		})
		return err
	})
	if err != nil {
		return NotePage{}, timelineError(err)
	}
	return page, nil
}

// isHashtag reports whether a text can be the name of a hashtag.
func isHashtag(name string) bool {
	isOdd := func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsGraphic(r) && r != '\u200c' && r != '\u200d' || r == '#'
	}
	return name != "" && len(name) <= maxHashtagName && utf8.ValidString(name) && !strings.ContainsFunc(name, isOdd)
}

// usableHashtags leaves out what is no name of a hashtag.
func usableHashtags(all []misskey.Hashtag) []misskey.Hashtag {
	list := make([]misskey.Hashtag, 0, maxHashtags)
	for _, tag := range all {
		if !isHashtag(tag.Name) || len(list) == maxHashtags {
			continue
		}
		tag.Users = max(tag.Users, 0)
		list = append(list, tag)
	}
	return list
}
