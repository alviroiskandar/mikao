package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"

	"mikao/internal/config"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

func testRedis(t *testing.T) *redis.Client { return redistest.New(t) }

func redisAt(t *testing.T, url string) *redis.Client { return redistest.At(t, url) }

func testThrottle(client *redis.Client) *throttle {
	t := newThrottle(client, slog.New(slog.DiscardHandler))
	t.prefix = "test:" + uuid.New().String() + ":"
	return t
}

func wrong() error { return service.ErrWrongPassword }
func right() error { return nil }

// checkThrottled wants the limits to be reached.
func checkThrottled(t *testing.T, th *throttle, limits []limit) {
	t.Helper()
	err := th.try(t.Context(), limits, func() error {
		t.Error("the attempt was made")
		return nil
	})
	var throttled *throttledError
	if !errors.As(err, &throttled) || throttled.retryAfter <= 0 || throttled.retryAfter > throttleWindow {
		t.Errorf("got %v", err)
	}
}

func TestThrottle(t *testing.T) {
	for name, client := range map[string]*redis.Client{
		"with Redis":          testRedis(t),
		"without Redis":       nil,
		"Redis not running":   redisAt(t, "redis://127.0.0.1:1"),
		"Redis not answering": redisAt(t, redistest.Silent(t)),
	} {
		t.Run(name, func(t *testing.T) {
			th := testThrottle(client)
			start := time.Now()
			limits := []limit{{"a", 3, throttleWindow}, {"b", 5, throttleWindow}}
			for range 20 {
				if err := th.try(t.Context(), limits, right); err != nil {
					t.Fatalf("a right password counted: %v", err)
				}
			}
			other := errors.New("database down")
			for range 5 {
				if err := th.try(t.Context(), limits, func() error { return other }); !errors.Is(err, other) {
					t.Fatalf("another error counted: %v", err)
				}
			}
			for range 3 {
				if err := th.try(t.Context(), limits, wrong); !errors.Is(err, service.ErrWrongPassword) {
					t.Fatal(err)
				}
			}
			for range 10 {
				checkThrottled(t, th, limits)
			}
			// What was refused did not count, so b has two left.
			for range 2 {
				if err := th.try(t.Context(), []limit{{"c", 5, throttleWindow}, {"b", 5, throttleWindow}}, wrong); !errors.Is(err, service.ErrWrongPassword) {
					t.Fatal(err)
				}
			}
			checkThrottled(t, th, []limit{{"c", 5, throttleWindow}, {"b", 5, throttleWindow}})
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

// Guesses made at the same time must not all pass before the first one
// is counted.
func TestThrottleAtOnce(t *testing.T) {
	for name, client := range map[string]*redis.Client{"with Redis": testRedis(t), "without": nil} {
		t.Run(name, func(t *testing.T) {
			th := testThrottle(client)
			var made atomic.Int32
			var wg sync.WaitGroup
			release := make(chan struct{})
			for range 30 {
				wg.Go(func() {
					_ = th.try(t.Context(), []limit{{"a", 5, throttleWindow}}, func() error {
						made.Add(1)
						<-release
						return service.ErrWrongPassword
					})
				})
			}
			time.Sleep(200 * time.Millisecond)
			close(release)
			wg.Wait()
			// It can be fewer: the two places may count them in
			// different orders, and then each refuses others. Those
			// can be tried again.
			if n := made.Load(); n > 5 {
				t.Errorf("%d attempts were made", n)
			}
			for range 5 - made.Load() {
				if err := th.try(t.Context(), []limit{{"a", 5, throttleWindow}}, wrong); !errors.Is(err, service.ErrWrongPassword) {
					t.Errorf("an attempt that was refused has counted: %v", err)
				}
			}
			checkThrottled(t, th, []limit{{"a", 5, throttleWindow}})
		})
	}
}

// Whoever hangs up before the answer has used an attempt all the same.
func TestThrottleCountsAbandonedAttempts(t *testing.T) {
	th := testThrottle(testRedis(t))
	limits := []limit{{"a", 1, throttleWindow}}
	ctx, cancel := context.WithCancel(t.Context())
	err := th.try(ctx, limits, func() error {
		cancel()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	checkThrottled(t, th, limits)
}

func TestThrottleSurvivesARestart(t *testing.T) {
	first := testThrottle(testRedis(t))
	limits := []limit{{"a", 1, throttleWindow}}
	_ = first.try(t.Context(), limits, wrong)
	second := testThrottle(first.redis)
	second.prefix = first.prefix
	checkThrottled(t, second, limits)

	left := first.redis.PTTL(t.Context(), first.prefix+"a").Val()
	if left <= 0 || left > throttleWindow {
		t.Errorf("the counter lasts %v", left)
	}
	// And that Redis is emptied does not help either.
	if err := first.redis.Del(t.Context(), first.prefix+"a").Err(); err != nil {
		t.Fatal(err)
	}
	checkThrottled(t, first, limits)
}

func TestThrottleReportsAnOutageOnce(t *testing.T) {
	var log bytes.Buffer
	th := newThrottle(redisAt(t, "redis://127.0.0.1:1"), slog.New(slog.NewTextHandler(&log, nil)))
	for range 20 {
		_ = th.try(t.Context(), []limit{{"a", 100, throttleWindow}}, wrong)
	}
	if n := strings.Count(log.String(), "redis is down"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, log.String())
	}
}

func TestCountersExpire(t *testing.T) {
	var c counters
	now := time.Now()
	limits := []limit{{"a", 0, throttleWindow}}
	c.add(limits, now)
	if got := c.add(limits, now.Add(throttleWindow-time.Second))[0]; got.n != 2 || got.left != time.Second {
		t.Errorf("got %+v: the window must not move", got)
	}
	if got := c.add(limits, now.Add(throttleWindow))[0]; got.n != 1 || got.left != throttleWindow {
		t.Errorf("got %+v after the window", got)
	}
	c.takeBack(limits, now.Add(3*throttleWindow))
	if len(c.entries) != 0 {
		t.Error("an expired counter was kept")
	}
}

// Limits with different windows count together but end apart.
func TestWindows(t *testing.T) {
	for name, client := range map[string]*redis.Client{"with Redis": testRedis(t), "without": nil} {
		t.Run(name, func(t *testing.T) {
			th := testThrottle(client)
			limits := []limit{{"short", 9, throttleWindow}, {"long", 1, codeWindow}}
			if err := th.try(t.Context(), limits, func() error { return service.ErrWrongCode }); !errors.Is(err, service.ErrWrongCode) {
				t.Fatal(err)
			}
			err := th.try(t.Context(), limits, right)
			var throttled *throttledError
			if !errors.As(err, &throttled) || throttled.retryAfter <= codeWindow-time.Minute || throttled.retryAfter > codeWindow {
				t.Errorf("got %v", err)
			}
			if client == nil {
				return
			}
			for _, l := range limits {
				if left := client.PTTL(t.Context(), th.prefix+l.key).Val(); left <= l.window-time.Minute || left > l.window {
					t.Errorf("%s lasts %v in Redis", l.key, left)
				}
			}
		})
	}
	var c counters
	now := time.Now()
	limits := []limit{{"short", 0, throttleWindow}, {"long", 0, codeWindow}}
	c.add(limits, now)
	if got := c.add(limits, now.Add(time.Hour)); got[0].n != 1 || got[1].n != 2 || got[1].left != codeWindow-time.Hour {
		t.Errorf("got %+v", got)
	}
}

func TestCountersAreBounded(t *testing.T) {
	var c counters
	now := time.Now()
	for i := range 2 * maxCounters {
		c.add([]limit{{fmt.Sprint(i), 0, throttleWindow}}, now)
	}
	if n := len(c.entries); n > maxCounters {
		t.Errorf("%d counters", n)
	}
}

func TestLimits(t *testing.T) {
	keys := func(name, address string) string {
		return fmt.Sprint(loginLimits(name, netip.MustParseAddr(address), config.Secret{}, false))
	}
	same := keys("alice", "2001:db8:1:2::1")
	if keys("ALICE", "2001:db8:1:2:ffff::9") != same {
		t.Error("the case of the name or the interface part of the address matters")
	}
	if keys("alice", "2001:db8:1:3::1") == same || keys("alice", "192.0.2.1") == keys("alice", "192.0.2.2") {
		t.Error("different networks are counted together")
	}
	if strings.Contains(strings.ToLower(same), "alice") {
		t.Error("the name is readable")
	}
	address := netip.MustParseAddr("192.0.2.1")
	limits := loginLimits("alice", address, config.Secret{}, false)
	if limits[1].max < 5*limits[0].max {
		t.Error("too few addresses can use up the limit of a name")
	}
	// Neither a known browser nor somebody who is logged in shares
	// anything with strangers.
	own := append(loginLimits("alice", address, config.NewSecret("token"), true),
		passwordLimits(uuid.New(), address)...)
	for _, l := range own {
		if l.key == limits[0].key || l.key == limits[1].key || strings.Contains(l.key, "token") {
			t.Errorf("got the limit %+v", l)
		}
	}
}
