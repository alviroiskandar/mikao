package service

import (
	"context"
	"slices"
	"unicode/utf16"

	"mikao/internal/misskey"
)

// These lists are those of the client, but for what follows a note.

func (m misskeyServer) HomeTimeline(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return following(m.Client.HomeTimeline)(ctx, p)
}

func (m misskeyServer) LocalTimeline(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return following(m.Client.LocalTimeline)(ctx, p)
}

func (m misskeyServer) SocialTimeline(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return following(m.Client.SocialTimeline)(ctx, p)
}

func (m misskeyServer) GlobalTimeline(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return following(m.Client.GlobalTimeline)(ctx, p)
}

func (m misskeyServer) UserNotes(ctx context.Context, id string, withReplies bool, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return following(func(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
		answer, err := m.Client.UserNotes(ctx, id, withReplies, p)
		if !withReplies {
			answer.Items = withoutReplies(answer.Items)
		}
		return answer, err
	})(ctx, p)
}

// HashtagNotes needs no following, as Misskey always reads them from its
// database. It refuses a name that is longer than those it knows.
func (m misskeyServer) HashtagNotes(ctx context.Context, tag string, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	if len(utf16.Encode([]rune(tag))) > misskey.MaxHashtag {
		return misskey.Page[misskey.Note]{}, nil
	}
	return m.Client.HashtagNotes(ctx, tag, p)
}

// withoutReplies leaves out replies to others than the author. Misskey
// does so only for the newest notes, which it does not read from its
// database.
func withoutReplies(notes []misskey.Note) []misskey.Note {
	kept := []misskey.Note{}
	for _, n := range notes {
		if n.ReplyID == "" || n.Reply != nil && n.Reply.User.ID == n.User.ID {
			kept = append(kept, n)
		}
	}
	return kept
}

// following makes a timeline answer what follows a note with the same
// notes that its newest part has. Misskey itself answers that from its
// database, where it leaves out replies that the newest part shows, and an
// administrator can keep timelines from being read from there at all. So
// the newest notes are asked for, and Misskey only if they do not reach
// back to the note.
func following(ask noteList) noteList {
	return func(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
		if p.SinceID == "" {
			return ask(ctx, p)
		}
		recent, err := ask(ctx, misskey.Paging{Limit: MaxNotes})
		if err != nil {
			return recent, err
		}
		// Misskey itself orders ids as text.
		if recent.Last > p.SinceID {
			answer, err := ask(ctx, p)
			if err != nil || answer.Last != "" {
				return answer, err
			}
		}
		var answer misskey.Page[misskey.Note]
		slices.Reverse(recent.Items)
		for _, n := range recent.Items {
			if n.ID > p.SinceID && len(answer.Items) < p.Limit {
				answer.Items = append(answer.Items, n)
				answer.Last = n.ID
			}
		}
		return answer, nil
	}
}
