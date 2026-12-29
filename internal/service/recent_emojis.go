package service

import (
	"context"
	"errors"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/db"
	"mikao/internal/misskey"
)

// recentEmojisKept is how many emoji a connection remembers.
const recentEmojisKept = 30

// RecentEmojis returns the emoji that were last used with an account, in
// reactions and in texts, the newest first: emoji, and :name: for custom ones.
// The server may have removed some of these since.
func (s *Service) RecentEmojis(ctx context.Context, actor Actor, id uuid.UUID) ([]string, error) {
	if _, err := s.beginUse(ctx, actor, id, ActionConnectionReadEmojis, ownedConnection.usable); err != nil {
		return nil, err
	}
	found, err := db.New(s.pool).GetRecentEmojis(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return []string{}, nil
	}
	return found, err
}

// UseEmoji remembers that an emoji was put into a text. Those of reactions
// are remembered by React.
func (s *Service) UseEmoji(ctx context.Context, actor Actor, id uuid.UUID, emoji string) error {
	emoji, _, err := parseReaction(emoji)
	if err != nil {
		return &InputError{"emoji", "must be an emoji, or :name: for one of the server"}
	}
	if _, err := s.beginUse(ctx, actor, id, ActionConnectionReadEmojis, ownedConnection.usable); err != nil {
		return err
	}
	return s.rememberEmoji(ctx, id, emoji)
}

func (s *Service) rememberEmoji(ctx context.Context, id uuid.UUID, emoji string) error {
	return db.New(s.pool).UseEmoji(ctx, db.UseEmojiParams{ConnectionID: id, Emoji: plainEmoji(emoji), Kept: recentEmojisKept})
}

// plainEmoji writes an emoji as Misskey stores it, so that each is there only
// once: without the selector that makes a sign colourful, unless it is part of
// a sequence.
func plainEmoji(emoji string) string {
	if strings.ContainsRune(emoji, '\u200d') {
		return emoji
	}
	return strings.ReplaceAll(emoji, "\ufe0f", "")
}

// rememberReaction tells nobody if it fails: the reaction is there, and a
// database that is down shows everywhere else. A like is no choice of an emoji
// if the note accepts nothing else.
func (s *Service) rememberReaction(ctx context.Context, id uuid.UUID, reaction string, now *misskey.Note) {
	if now != nil && now.ReactionAcceptance == "likeOnly" {
		return
	}
	ctx, cancel := detached(ctx)
	defer cancel()
	_ = s.rememberEmoji(ctx, id, reaction)
}
