// Package cache keeps answers of Misskey for a short time. It has two
// parts, so that an answer cannot get into the wrong one:
//
//   - Connections has what was read with a connection's key. Everything
//     in it belongs to one connection and one key. It is in Redis.
//   - Servers has what a server tells everybody. It is given the way to
//     load that when it is made, and passes it nothing but the server. It
//     is in memory.
//
// Neither decides whether somebody may see an answer. The caller does,
// before it asks.
package cache

import (
	"context"
	"time"

	"golang.org/x/sync/singleflight"
)

// fetchLimit ends a call to Misskey that nobody else ends. It is longer
// than the client's own limits, whose errors say more.
const fetchLimit = 90 * time.Second

// once runs fetch, unless it runs already for the same key, and returns
// the result to all who wait for it. The call goes on when a caller gives
// up, for the others and for the cache.
func once[T any](ctx context.Context, flights *singleflight.Group, key string, fetch func(context.Context) (T, error)) (T, error) {
	result := flights.DoChan(key, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchLimit)
		defer cancel()
		return fetch(ctx)
	})
	var none T
	select {
	case <-ctx.Done():
		return none, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return none, r.Err
		}
		return r.Val.(T), nil
	}
}
