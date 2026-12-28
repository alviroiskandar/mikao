package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"

	"mikao/internal/breaker"
	"mikao/internal/config"
	"mikao/internal/service"
)

const (
	// throttleWindow is how long failed attempts count. It begins with
	// the first and never gets longer, so waiting always helps.
	throttleWindow = 15 * time.Minute
	// codeWindow is that of a second limit for codes from an app. They are
	// so short that somebody who knows the password would find one within a
	// year or two with the other limit alone.
	codeWindow = 24 * time.Hour
	// throttleTimeout limits what asking Redis may add to an attempt.
	throttleTimeout = 500 * time.Millisecond
	// maxCounters limits the memory for counters, to about 10 MB.
	maxCounters = 50_000
)

// limit says how many wrong passwords or codes one source or for one target
// may be tried within the window.
type limit struct {
	key    string
	max    int
	window time.Duration
}

// loginLimits returns the limits for an attempt to log in.
//
// The limit per name stops guesses that come from many addresses. By
// itself it would let strangers keep a user out, by using it up again
// and again. So a browser in which the user has logged in before has a
// limit of its own, and the others do not apply to it.
//
// Names are hashed, since people type passwords into the field for the
// name. Unknown ones are counted like others and thus do not show.
func loginLimits(name string, address netip.Addr, browser config.Secret, known bool) []limit {
	if known {
		return []limit{{"browser:" + digest(browser.Reveal()), 10, throttleWindow}}
	}
	return []limit{
		{"address:" + addressGroup(address), 20, throttleWindow},
		// Several times the limit above: one address alone cannot use
		// it up.
		{"name:" + digest(strings.ToLower(name)), 100, throttleWindow},
	}
}

// passwordLimits returns the limits for an attempt at the current
// password of a user who is logged in. They are not shared with logins,
// so that strangers cannot use them up.
func passwordLimits(user uuid.UUID, address netip.Addr) []limit {
	return []limit{
		{"password:" + user.String(), 10, throttleWindow},
		{"password-address:" + addressGroup(address), 20, throttleWindow},
	}
}

// codeLimits returns the limits for an attempt at the second step of a login
// by somebody who has given the right password. Those who only know the name
// never get to them, so they cannot use them up.
//
// As with passwords, a browser that the user has logged in with has limits
// of its own. Whoever knows the password cannot keep the user out of it.
func codeLimits(user uuid.UUID, browser config.Secret, known bool) []limit {
	if known {
		return codeLimitsOf("browser:" + digest(browser.Reveal()))
	}
	return codeLimitsOf("user:" + user.String())
}

// sessionCodeLimits returns the limits for an attempt at a code in a session.
// They belong to the session, so that somebody who has got hold of one does
// not keep the user from changing the password in another for a whole day.
func sessionCodeLimits(session uuid.UUID) []limit {
	return codeLimitsOf("session:" + session.String())
}

func codeLimitsOf(source string) []limit {
	return []limit{
		{"code:" + source, 10, throttleWindow},
		{"code-day:" + source, 30, codeWindow},
	}
}

// addressGroup returns what one client can be expected to have: an IPv4
// address, or a /64 of IPv6.
func addressGroup(address netip.Addr) string {
	if address.Is6() {
		network, _ := address.WithZone("").Prefix(64) // It fails for wrong lengths only.
		return network.String()
	}
	return address.String()
}

func digest(text string) string {
	hash := sha256.Sum256([]byte(text))
	return hex.EncodeToString(hash[:])
}

// throttledError refuses an attempt because of earlier ones.
type throttledError struct{ retryAfter time.Duration }

func (e *throttledError) Error() string {
	return fmt.Sprintf("too many failed attempts, wait %v", e.retryAfter)
}

// throttle limits guesses at passwords and codes. It counts in Redis, and also in
// its own memory: if Redis is lost, nothing is forgotten.
type throttle struct {
	redis   *redis.Client // nil if there is none
	prefix  string        // of the keys in Redis
	breaker breaker.Breaker
	memory  counters
	log     *slog.Logger
}

func newThrottle(client *redis.Client, log *slog.Logger) *throttle {
	return &throttle{redis: client, prefix: "mikao:throttle:", log: log}
}

// try runs attempt, which returns service.ErrWrongPassword or ErrWrongCode if
// the guess was wrong, unless one of the limits is reached.
//
// It counts the attempt before it runs and takes it back unless the
// guess was wrong. Counting afterwards would let any number of guesses
// through that are made at the same time.
func (t *throttle) try(ctx context.Context, limits []limit, attempt func() error) error {
	counts := t.add(ctx, limits)
	var refusal *throttledError
	for _, c := range counts {
		if c.n > c.max && (refusal == nil || refusal.retryAfter < c.left) {
			refusal = &throttledError{c.left}
		}
	}
	if refusal != nil {
		t.takeBack(ctx, limits)
		return refusal
	}
	err := attempt()
	// Of an attempt that was given up nobody knows how it would have
	// ended, but it has made work.
	wrong := errors.Is(err, service.ErrWrongPassword) || errors.Is(err, service.ErrWrongCode)
	if !wrong && ctx.Err() == nil {
		t.takeBack(ctx, limits)
	}
	return err
}

// count is how much of a limit is used, and for how long.
type count struct {
	n, max int
	left   time.Duration
}

// add counts an attempt and returns the new counts, each the higher of
// the two places: Redis may have been emptied, or mikao restarted.
func (t *throttle) add(ctx context.Context, limits []limit) []count {
	counts := t.memory.add(limits, time.Now())
	increments := make([]*redis.IntCmd, len(limits))
	lefts := make([]*redis.DurationCmd, len(limits))
	answered := t.ask(ctx, func(ctx context.Context, pipe redis.Pipeliner) {
		for i, l := range limits {
			increments[i] = pipe.Incr(ctx, t.prefix+l.key)
			pipe.ExpireNX(ctx, t.prefix+l.key, l.window)
			lefts[i] = pipe.PTTL(ctx, t.prefix+l.key)
		}
	})
	if answered {
		for i := range counts {
			if n := int(increments[i].Val()); n > counts[i].n {
				counts[i].n, counts[i].left = n, lefts[i].Val()
			}
		}
	}
	return counts
}

func (t *throttle) takeBack(ctx context.Context, limits []limit) {
	t.memory.takeBack(limits, time.Now())
	t.ask(ctx, func(ctx context.Context, pipe redis.Pipeliner) {
		for _, l := range limits {
			pipe.Decr(ctx, t.prefix+l.key)
			// If the counter has just expired, this made a new one.
			pipe.ExpireNX(ctx, t.prefix+l.key, l.window)
		}
	})
}

// ask runs commands in one transaction and reports whether Redis
// answered.
func (t *throttle) ask(ctx context.Context, queue func(context.Context, redis.Pipeliner)) bool {
	if t.redis == nil || !t.breaker.Allow() {
		return false
	}
	// A client that disconnects must neither keep its attempt from being
	// counted nor look like a failure of Redis.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), throttleTimeout)
	defer cancel()
	_, err := t.redis.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		queue(ctx, pipe)
		return nil
	})
	if err != nil {
		if t.breaker.Failed() {
			t.log.Warn("redis is down, failed logins are counted in memory", "error", err)
		}
		return false
	}
	if t.breaker.Succeeded() {
		t.log.Info("redis is back")
	}
	return true
}

// counters counts in memory. Its zero value is ready for use.
type counters struct {
	mu      sync.Mutex
	entries map[string]counter
}

type counter struct {
	n   int
	end time.Time
}

func (c *counters) add(limits []limit, now time.Time) []count {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]counter{}
	}
	counts := make([]count, len(limits))
	for i, l := range limits {
		entry := c.entries[l.key]
		if !now.Before(entry.end) {
			c.makeRoom(now)
			entry = counter{end: now.Add(l.window)}
		}
		entry.n++
		c.entries[l.key] = entry
		counts[i] = count{entry.n, l.max, entry.end.Sub(now)}
	}
	return counts
}

func (c *counters) takeBack(limits []limit, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range limits {
		if entry := c.entries[l.key]; entry.n > 1 && now.Before(entry.end) {
			entry.n--
			c.entries[l.key] = entry
		} else {
			delete(c.entries, l.key)
		}
	}
}

// makeRoom removes what has expired once there are too many entries, and
// if that is not enough, any of them.
func (c *counters) makeRoom(now time.Time) {
	if len(c.entries) < maxCounters {
		return
	}
	for key, entry := range c.entries {
		if !now.Before(entry.end) {
			delete(c.entries, key)
		}
	}
	for key := range c.entries {
		// Some more than one, so that this does not run every time.
		if len(c.entries) < maxCounters-maxCounters/10 {
			return
		}
		delete(c.entries, key)
	}
}
