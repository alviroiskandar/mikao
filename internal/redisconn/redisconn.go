// Package redisconn makes the client for Redis. Redis holds only what
// may be lost, so its users must do without it whenever it is down.
package redisconn

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"

	"mikao/internal/config"
)

// timeout limits each step of a command. Redis is asked while somebody
// waits for a page, so it has to answer soon or not at all.
const timeout = 300 * time.Millisecond

// New returns a client for Redis, or nil if no URL is configured. It
// connects when it is first used, so it does not matter whether Redis
// runs yet.
func New(cfg config.Redis, log *slog.Logger) (*redis.Client, error) {
	if cfg.URL == "" {
		return nil, nil
	}
	options, err := redis.ParseURL(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("MIKAO_REDIS_URL: %w", err)
	}
	options.Password = cfg.Password.Reveal()
	options.DialTimeout = timeout
	options.ReadTimeout = timeout
	options.WriteTimeout = timeout
	options.PoolTimeout = timeout
	options.ContextTimeoutEnabled = true
	// Whoever asks has a way to go on without an answer.
	options.MaxRetries = -1
	options.DialerRetries = 1
	// A feature of Redis's commercial versions.
	options.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}

	// The package logs lost connections by itself, and to one place for
	// all clients. Its users report what matters.
	redis.SetLogger(logger{log})
	return redis.NewClient(options), nil
}

type logger struct{ log *slog.Logger }

func (l logger) Printf(ctx context.Context, format string, args ...any) {
	l.log.DebugContext(ctx, "redis client", "text", fmt.Sprintf(format, args...))
}
