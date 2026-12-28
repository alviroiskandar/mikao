package cache

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"mikao/internal/breaker"
)

const (
	// redisTimeout limits what asking Redis may add to a request.
	redisTimeout = 500 * time.Millisecond
	// maxLifetime is the longest that an entry may be kept.
	maxLifetime = 5 * time.Minute
	// stampLifetime is longer than any entry can last that was fetched
	// before the stamp was written.
	stampLifetime = maxLifetime + fetchLimit + time.Minute
	// slots is how many entries of a kind a connection may have, and
	// maxEntry the size of each in bytes. Redis also counts failed
	// logins, and drops what it likes when it is full.
	slots    = 64
	maxEntry = 32 << 10
)

// Connection says whose entries are meant. The zero value is nobody.
type Connection struct{ name string }

// ForConnection names the entries of a connection. The generation counts
// its keys: what was read with one is not found with the next.
func ForConnection(id uuid.UUID, keyGeneration int64) Connection {
	return Connection{fmt.Sprintf("%s:%d", id, keyGeneration)}
}

// Kind is a sort of answer, such as profiles.
type Kind[T any] struct {
	name     string
	lifetime time.Duration
	format   string
}

// NewKind returns the Kind with a name that no other has. T is stored as
// JSON.
func NewKind[T any](name string, lifetime time.Duration) Kind[T] {
	if lifetime <= 0 || lifetime > maxLifetime {
		panic("cache: bad lifetime of " + name)
	}
	return Kind[T]{name, lifetime, format(reflect.TypeFor[T]())}
}

// format identifies how a type looks as JSON, so that another version of
// mikao does not misread an entry. Nobody has to remember to count up a
// number.
func format(t reflect.Type) string {
	var text strings.Builder
	seen := map[reflect.Type]bool{}
	var describe func(reflect.Type)
	describe = func(t reflect.Type) {
		fmt.Fprintf(&text, "%s %s;", t, t.Kind())
		if seen[t] {
			return
		}
		seen[t] = true
		switch t.Kind() {
		case reflect.Map:
			describe(t.Key())
			describe(t.Elem())
		case reflect.Pointer, reflect.Slice, reflect.Array:
			describe(t.Elem())
		case reflect.Struct:
			for field := range t.Fields() {
				if field.IsExported() || field.Anonymous {
					fmt.Fprintf(&text, "%s %q ", field.Name, field.Tag)
					describe(field.Type)
				}
			}
		}
	}
	describe(t)
	hash := sha256.Sum256([]byte(text.String()))
	return hex.EncodeToString(hash[:8])
}

// Connections caches what was read with the keys of connections. Without
// Redis it keeps nothing, but calls at the same time are still made once.
type Connections struct {
	redis   *redis.Client // nil if there is none
	breaker breaker.Breaker
	flights singleflight.Group
	log     *slog.Logger

	mu    sync.Mutex
	drops map[Connection]drop
}

// drop is that everything of a connection was dropped by this process.
type drop struct {
	stamp string
	end   time.Time // when nothing from before can be left
	// known is false if Redis did not hear of it, so that it may still
	// have what was dropped.
	known bool
}

// NewConnections returns an empty cache. client may be nil.
func NewConnections(client *redis.Client, log *slog.Logger) *Connections {
	return &Connections{redis: client, log: log, drops: map[Connection]drop{}}
}

var errNoConnection = errors.New("cache: no connection given")

// Get returns the answer of a kind to a question, from the cache or from
// fetch. An error of fetch is returned to all who wait for it and not
// kept. The caller may change what it gets.
func Get[T any](ctx context.Context, c *Connections, of Connection, kind Kind[T], question []string, fetch func(context.Context) (T, error)) (T, error) {
	var none T
	if of == (Connection{}) {
		return none, errNoConnection
	}
	asked, err := json.Marshal(question)
	if err != nil {
		return none, err
	}
	digest := sha256.Sum256(asked)
	key := fmt.Sprintf("%s:%s:%d", redisName(of), kind.name, digest[0]%slots)
	header := kind.format + " " + hex.EncodeToString(digest[:])

	local := c.dropped(of)
	data, err := once(ctx, &c.flights, key+" "+header+" "+local.stamp, func(ctx context.Context) ([]byte, error) {
		found, stamp, answered := []byte(nil), "", false
		if local.known {
			found, stamp, answered = c.lookUp(ctx, of, key)
		}
		// Whatever differs, the entry is not the one looked for.
		header := header + " " + stamp + "\n"
		if data, ok := bytes.CutPrefix(found, []byte(header)); ok && json.Unmarshal(data, new(T)) == nil {
			return data, nil
		}
		value, err := fetch(ctx)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		if answered && len(data) <= maxEntry {
			c.ask(ctx, func(ctx context.Context) error {
				return c.redis.Set(ctx, key, header+string(data), kind.lifetime).Err()
			})
		}
		return data, nil
	})
	if err != nil {
		return none, err
	}
	// Everybody gets a value of their own.
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return none, err
	}
	return value, nil
}

func redisName(of Connection) string { return "mikao:cache:" + of.name }

func stampKey(of Connection) string { return redisName(of) + ":stamp" }

// lookUp returns what is stored under key, and the connection's stamp.
func (c *Connections) lookUp(ctx context.Context, of Connection, key string) (found []byte, stamp string, answered bool) {
	answered = c.ask(ctx, func(ctx context.Context) error {
		values, err := c.redis.MGet(ctx, key, stampKey(of)).Result()
		if err != nil {
			return err
		}
		// They are nil if there is none.
		entry, _ := values[0].(string)
		found = []byte(entry)
		stamp, _ = values[1].(string)
		return nil
	})
	return found, stamp, answered
}

// Drop makes all entries of a connection unusable, for every process that
// uses this Redis. Answers that are still on their way do not become
// entries either: an entry has the stamp from before it was fetched, and
// only counts as long as that is the current one.
func (c *Connections) Drop(ctx context.Context, of Connection) {
	now := time.Now()
	d := drop{stamp: rand.Text(), end: now.Add(stampLifetime)}
	c.mu.Lock()
	for other, old := range c.drops {
		if !now.Before(old.end) {
			delete(c.drops, other)
		}
	}
	c.drops[of] = d
	c.mu.Unlock()

	d.known = c.ask(ctx, func(ctx context.Context) error {
		return c.redis.Set(ctx, stampKey(of), d.stamp, stampLifetime).Err()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.drops[of].stamp == d.stamp {
		c.drops[of] = d
	}
}

// dropped returns the last drop of a connection that still matters.
func (c *Connections) dropped(of Connection) drop {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d, ok := c.drops[of]; ok && time.Now().Before(d.end) {
		return d
	}
	return drop{known: true}
}

// ask runs a command and reports whether Redis answered.
func (c *Connections) ask(ctx context.Context, run func(context.Context) error) bool {
	if c.redis == nil || !c.breaker.Allow() {
		return false
	}
	// A caller that gives up must not look like a failure of Redis.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), redisTimeout)
	defer cancel()
	if err := run(ctx); err != nil {
		if c.breaker.Failed() {
			c.log.Warn("redis is down, answers of Misskey are not cached", "error", err)
		}
		return false
	}
	if c.breaker.Succeeded() {
		c.log.Info("redis is back, answers of Misskey are cached")
	}
	return true
}
