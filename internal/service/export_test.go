package service

import (
	"context"
	"time"
	"uuid"

	"mikao/internal/db"
	"mikao/internal/misskey"
)

// What follows is for the tests. Only operations in this package use it.

var UseConnection = (*Service).useConnection

type ActiveAccount = activeAccount

const (
	EmojiWait          = emojiWait
	DetailsWait        = detailsWait
	UploadsPerUser     = uploadsPerUser
	ServerCallsPerUser = serverCallsPerUser
	CallsPerUser       = callsPerUser
	CountsPerUser      = countsPerUser
	CountWait          = countWait
	StreamsPerUser     = streamsPerUser
)

// WatchAccess is access.watch.
func (s *Service) WatchAccess(user uuid.UUID) (<-chan struct{}, func()) { return s.access.watch(user) }

func (a *activeAccount) Profile(ctx context.Context, id string) (misskey.UserDetail, error) {
	return a.profile(ctx, id)
}

func (a *activeAccount) ProfileByName(ctx context.Context, username, host string) (misskey.UserDetail, error) {
	return a.profileByName(ctx, username, host)
}

func (a *activeAccount) Changed(ctx context.Context) { a.changed(ctx) }

func (a *activeAccount) Server(ctx context.Context) (misskey.Meta, error) {
	return a.remoteServer.(misskeyServer).details(ctx)
}

func (a *activeAccount) EmojiURLs(ctx context.Context, names ...string) map[string]string {
	urls := map[string]string{}
	for name, emoji := range a.emojisNamed(ctx, names) {
		urls[name] = emoji.URL
	}
	return urls
}

// EarlierSchedule asks through queries whether a request to schedule something was
// made before.
func EarlierSchedule(ctx context.Context, queries *db.Queries, id uuid.UUID, key string, at time.Time, content ScheduledContent) (bool, error) {
	encoded, err := content.check()
	if err != nil {
		return false, err
	}
	_, found, err := newScheduleRequest(id, key, at.Truncate(time.Microsecond), encoded).earlier(ctx, queries)
	return found, err
}
