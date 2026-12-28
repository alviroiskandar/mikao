package cache

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"

	"mikao/internal/breaker"
	"mikao/internal/misskey"
	"mikao/internal/redistest"
)

type answer struct {
	Text string
	List []string
}

var answers = NewKind[answer]("answers", time.Minute)

func newConnections(client *redis.Client) *Connections {
	return NewConnections(client, slog.New(slog.DiscardHandler))
}

func someone() Connection { return ForConnection(uuid.New(), 1) }

// get asks for the answer to a question. If it is not in the cache, it is
// text.
func get(t *testing.T, c *Connections, of Connection, text string, question ...string) string {
	t.Helper()
	got, err := Get(t.Context(), c, of, answers, question, func(context.Context) (answer, error) {
		return answer{Text: text}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got.Text
}

func want(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestEntriesAreFoundByTheirQuestion(t *testing.T) {
	t.Parallel()
	c, of := newConnections(redistest.New(t)), someone()
	want(t, "first", get(t, c, of, "1", "a", "b"), "1")
	want(t, "again", get(t, c, of, "2", "a", "b"), "1")
	want(t, "another process", get(t, newConnections(redistest.New(t)), of, "2", "a", "b"), "1")
	want(t, "other parts", get(t, c, of, "3", "ab"), "3")
	want(t, "no parts", get(t, c, of, "4"), "4")
}

func TestConnectionsShareNothing(t *testing.T) {
	t.Parallel()
	c, id := newConnections(redistest.New(t)), uuid.New()
	want(t, "one", get(t, c, ForConnection(id, 1), "1", "a"), "1")
	want(t, "its next key", get(t, c, ForConnection(id, 2), "2", "a"), "2")
	want(t, "another", get(t, c, ForConnection(uuid.New(), 1), "3", "a"), "3")

	_, err := Get(t.Context(), c, Connection{}, answers, nil, func(context.Context) (answer, error) {
		t.Error("asked for nobody")
		return answer{}, nil
	})
	if !errors.Is(err, errNoConnection) {
		t.Errorf("nobody: got %v", err)
	}
}

// Calls at the same time are shared, but not between connections.
func TestOneCallAtATime(t *testing.T) {
	t.Parallel()
	for name, client := range map[string]*redis.Client{"with Redis": redistest.New(t), "without": nil} {
		t.Run(name, func(t *testing.T) {
			c := newConnections(client)
			release := make(chan struct{})
			var calls [2]atomic.Int32
			var wg sync.WaitGroup
			for i, of := range []Connection{someone(), someone()} {
				own := strings.Repeat("x", i+1)
				for range 50 {
					wg.Go(func() {
						got, err := Get(t.Context(), c, of, answers, nil, func(context.Context) (answer, error) {
							calls[i].Add(1)
							<-release
							return answer{own, []string{"a"}}, nil
						})
						if err != nil || got.Text != own {
							t.Errorf("got %+v, %v", got, err)
							return
						}
						// The race detector notices if it is shared.
						got.List[0] = "mine"
					})
				}
			}
			time.Sleep(200 * time.Millisecond)
			close(release)
			wg.Wait()
			for i := range calls {
				if n := calls[i].Load(); n != 1 {
					t.Errorf("connection %d made %d calls", i, n)
				}
			}
		})
	}
}

func TestGivingUpAlone(t *testing.T) {
	t.Parallel()
	c, of := newConnections(redistest.New(t)), someone()
	started, release := make(chan struct{}), make(chan struct{})
	fetch := func(ctx context.Context) (answer, error) {
		close(started)
		<-release
		return answer{Text: "1"}, ctx.Err()
	}
	leaving, leave := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, err := Get(leaving, c, of, answers, nil, fetch); !errors.Is(err, context.Canceled) {
			t.Errorf("the one who left got %v", err)
		}
	})
	<-started
	stayed := make(chan string)
	go func() { stayed <- get(t, c, of, "2") }()
	time.Sleep(50 * time.Millisecond)
	leave()
	wg.Wait()
	close(release)
	want(t, "the one who stayed", <-stayed, "1")
	want(t, "afterwards", get(t, c, of, "3"), "1")
}

func TestErrorsAreNotKept(t *testing.T) {
	t.Parallel()
	c, of := newConnections(redistest.New(t)), someone()
	_, err := Get(t.Context(), c, of, answers, nil, func(context.Context) (answer, error) {
		return answer{}, misskey.ErrKeyRefused
	})
	if !errors.Is(err, misskey.ErrKeyRefused) {
		t.Errorf("got %v", err)
	}
	want(t, "afterwards", get(t, c, of, "1"), "1")
}

func TestDrop(t *testing.T) {
	t.Parallel()
	c, other, of := newConnections(redistest.New(t)), newConnections(redistest.New(t)), someone()
	bystander := someone()
	get(t, c, of, "1", "a")
	get(t, c, of, "1", "b")
	get(t, c, bystander, "1", "a")
	other.Drop(t.Context(), of)
	want(t, "a", get(t, c, of, "2", "a"), "2")
	want(t, "b, in the process that dropped it", get(t, other, of, "2", "b"), "2")
	want(t, "a is kept again", get(t, other, of, "3", "a"), "2")
	want(t, "another connection", get(t, c, bystander, "2", "a"), "1")
}

// An answer that was on its way when something changed is old.
func TestDropDuringACall(t *testing.T) {
	t.Parallel()
	for name, client := range map[string]*redis.Client{"with Redis": redistest.New(t), "without": nil} {
		for _, dropping := range []string{"same process", "another"} {
			if client == nil && dropping == "another" {
				continue
			}
			t.Run(name+", "+dropping, func(t *testing.T) {
				c, of := newConnections(client), someone()
				dropper := c
				if dropping == "another" {
					dropper = newConnections(client)
				}
				got, err := Get(t.Context(), c, of, answers, nil, func(context.Context) (answer, error) {
					dropper.Drop(t.Context(), of)
					if dropper == c {
						want(t, "asked meanwhile", get(t, c, of, "new"), "new")
					}
					return answer{Text: "old"}, nil
				})
				if err != nil || got.Text != "old" {
					t.Errorf("got %+v, %v", got, err)
				}
				if got := get(t, c, of, "newer"); got == "old" {
					t.Error("the old answer was kept")
				}
			})
		}
	}
}

// What Redis still has when it returns may have been dropped meanwhile.
func TestDropWhileRedisIsAway(t *testing.T) {
	t.Parallel()
	way := redistest.NewSwitch(t)
	c, of := newConnections(redistest.At(t, way.URL())), someone()
	get(t, c, of, "old")
	way.Off()
	c.Drop(t.Context(), of)
	way.On()
	want(t, "afterwards", get(t, c, of, "new"), "new")
	want(t, "another connection", get(t, c, someone(), "1"), "1")

	c.Drop(t.Context(), of)
	want(t, "after a drop that Redis knows", get(t, c, of, "newer"), "newer")
	want(t, "which is kept", get(t, c, of, "newest"), "newer")
}

func TestRedisStopsAndReturns(t *testing.T) {
	t.Parallel()
	way := redistest.NewSwitch(t)
	var log bytes.Buffer
	c, of := NewConnections(redistest.At(t, way.URL()), slog.New(slog.NewTextHandler(&log, nil))), someone()
	want(t, "at first", get(t, c, of, "1"), "1")
	way.Off()
	for range 2 * breaker.Failures {
		want(t, "stopped", get(t, c, of, "2"), "2")
	}
	way.On()
	deadline := time.Now().Add(20 * time.Second)
	for get(t, c, of, "3") != "1" {
		if time.Now().After(deadline) {
			t.Fatal("Redis is not used again")
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, message := range []string{"redis is down", "redis is back"} {
		if n := strings.Count(log.String(), message); n != 1 {
			t.Errorf("%q was logged %d times:\n%s", message, n, log.String())
		}
	}
}

func TestSilentRedisCostsLittle(t *testing.T) {
	t.Parallel()
	c := newConnections(redistest.At(t, redistest.Silent(t)))
	start := time.Now()
	for range 100 {
		want(t, "silent", get(t, c, someone(), "1"), "1")
	}
	if took := time.Since(start); took > (breaker.Failures+2)*redisTimeout {
		t.Errorf("took %v", took)
	}
}

func TestOtherEntriesAreMisses(t *testing.T) {
	t.Parallel()
	client := redistest.New(t)
	c := newConnections(client)
	// The same name with another type, as in the next version.
	type next struct {
		Text string
		List []int
	}
	of := someone()
	get(t, c, of, "1")
	got, err := Get(t.Context(), c, of, NewKind[next]("answers", time.Minute), nil, func(context.Context) (next, error) {
		return next{Text: "2"}, nil
	})
	if err != nil || got.Text != "2" {
		t.Errorf("another version: got %+v, %v", got, err)
	}

	for name, damage := range map[string]func(string) string{
		"empty":     func(string) string { return "" },
		"foreign":   func(string) string { return "\x00\xff" },
		"cut":       func(s string) string { return s[:len(s)-3] },
		"no value":  func(s string) string { return s[:strings.Index(s, "\n")+1] },
		"wrong one": func(s string) string { return strings.Replace(s, `"Text":"1"`, `"Text":1`, 1) },
	} {
		of := someone()
		get(t, c, of, "1")
		keys, err := client.Keys(t.Context(), redisName(of)+":*").Result()
		if err != nil || len(keys) != 1 {
			t.Fatalf("keys %v, %v", keys, err)
		}
		entry := client.Get(t.Context(), keys[0]).Val()
		if damage(entry) == entry {
			t.Fatalf("%s: %q is not changed", name, entry)
		}
		if err := client.Set(t.Context(), keys[0], damage(entry), 0).Err(); err != nil {
			t.Fatal(err)
		}
		want(t, name, get(t, c, of, "2"), "2")
		want(t, name+", afterwards", get(t, c, of, "3"), "2")
	}
}

func TestEntriesAreBounded(t *testing.T) {
	t.Parallel()
	client := redistest.New(t)
	c, of := newConnections(client), someone()
	big := strings.Repeat("a", maxEntry)
	want(t, "too big", get(t, c, of, big), big)
	want(t, "too big, again", get(t, c, of, "2"), "2")

	for range 10 * slots {
		get(t, c, of, "1", uuid.New().String())
	}
	c.Drop(t.Context(), of)
	keys := client.Keys(t.Context(), redisName(of)+":*").Val()
	if len(keys) > slots+1 || len(keys) < slots/2 {
		t.Errorf("%d keys", len(keys))
	}
	for _, key := range keys {
		limit := answers.lifetime
		if key == stampKey(of) {
			limit = stampLifetime
		}
		if left := client.PTTL(t.Context(), key).Val(); left <= 0 || left > limit {
			t.Errorf("%s lasts %v", key, left)
		}
	}
}

func TestDropsAreForgotten(t *testing.T) {
	c := newConnections(nil)
	c.drops[someone()] = drop{end: time.Now()}
	of := someone()
	c.Drop(t.Context(), of)
	if len(c.drops) != 1 || c.dropped(of).stamp == "" {
		t.Errorf("got %+v", c.drops)
	}
	c.drops[of] = drop{stamp: "a", end: time.Now()}
	if d := c.dropped(of); d.stamp != "" || !d.known {
		t.Errorf("got %+v", d)
	}
}

func TestFormat(t *testing.T) {
	type tree struct{ Children []tree }
	type a struct{ A string }
	type b struct {
		A string `json:"b"`
	}
	seen := map[string]reflect.Type{}
	for _, v := range []any{"", 0, []string{}, map[string]int{}, map[string]string{}, a{}, b{}, struct{ A a }{}, struct{ A b }{},
		struct{ a }{}, struct{ B *a }{}, tree{}, misskey.Note{}, misskey.UserDetail{}} {
		of := reflect.TypeOf(v)
		if other, ok := seen[format(of)]; ok {
			t.Errorf("%v looks like %v", of, other)
		}
		seen[format(of)] = of
	}
}

func TestNewKindLimitsTheLifetime(t *testing.T) {
	for _, lifetime := range []time.Duration{0, maxLifetime + 1} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%v is accepted", lifetime)
				}
			}()
			NewKind[string]("x", lifetime)
		}()
	}
}
