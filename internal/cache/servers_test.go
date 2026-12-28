package cache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"mikao/internal/netguard"
)

// servers is a cache of texts, whose sizes are their lengths.
type servers struct {
	*Servers[string]
	t     *testing.T
	guard *netguard.Guard

	mu     sync.Mutex
	calls  map[string]int
	answer func(ctx context.Context) (string, error)
}

const kilobyte = 1 << 10

func newServers(t *testing.T) *servers {
	t.Helper()
	guard, err := netguard.New("")
	if err != nil {
		t.Fatal(err)
	}
	s := &servers{t: t, guard: guard, calls: map[string]int{}}
	s.answer = func(context.Context) (string, error) { return strings.Repeat("a", kilobyte-overhead), nil }
	s.Servers = NewServers("texts", Limits{time.Hour, 10 * kilobyte, 4 * kilobyte}, slog.New(slog.DiscardHandler),
		func(ctx context.Context, server netguard.Origin) (string, error) {
			s.mu.Lock()
			s.calls[server.Host()]++
			s.mu.Unlock()
			return s.answer(ctx)
		}, func(text string) int { return len(text) })
	return s
}

func (s *servers) ask(ctx context.Context, user uuid.UUID, name string) (string, error) {
	s.t.Helper()
	origin, err := s.guard.Parse(name + ".example.com")
	if err != nil {
		s.t.Fatal(err)
	}
	return s.Get(ctx, user, origin)
}

// wantCalls checks how often a server was asked since the last time.
func (s *servers) wantCalls(name string, want int) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if got := s.calls[name+".example.com"]; got != want {
		s.t.Errorf("%s was asked %d times, want %d", name, got, want)
	}
	delete(s.calls, name+".example.com")
}

func TestServersAreAskedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServers(t)
		answer := s.answer
		s.answer = func(ctx context.Context) (string, error) {
			time.Sleep(time.Second)
			if ctx.Err() != nil {
				t.Error("the call was given up")
			}
			return answer(ctx)
		}
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Go(func() {
				ctx := t.Context()
				if i%2 == 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, time.Millisecond)
					defer cancel()
				}
				_, err := s.ask(ctx, uuid.New(), "a")
				if left := errors.Is(err, context.DeadlineExceeded); left != (i%2 == 0) || err != nil && !left {
					t.Errorf("caller %d got %v", i, err)
				}
			})
		}
		wg.Wait()
		s.wantCalls("a", 1)
		_, _ = s.ask(t.Context(), uuid.New(), "a")
		s.wantCalls("a", 0)
		time.Sleep(time.Hour)
		_, _ = s.ask(t.Context(), uuid.New(), "a")
		s.wantCalls("a", 1)
	})
}

func TestFailuresAreKeptBriefly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServers(t)
		down := errors.New("down")
		s.answer = func(context.Context) (string, error) { return "", down }
		for range 10 {
			if _, err := s.ask(t.Context(), uuid.New(), "a"); !errors.Is(err, down) {
				t.Errorf("got %v", err)
			}
		}
		s.wantCalls("a", 1)
		s.answer = func(context.Context) (string, error) { return "b", nil }
		time.Sleep(failureLifetime)
		if got, err := s.ask(t.Context(), uuid.New(), "a"); got != "b" || err != nil {
			t.Errorf("got %q, %v", got, err)
		}
	})
}

// Whoever brings in many servers pushes out their own.
func TestOneUserCannotFillTheCache(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServers(t)
		alice, mallory := uuid.New(), uuid.New()
		ask := func(user uuid.UUID, name string) {
			t.Helper()
			time.Sleep(time.Second)
			if _, err := s.ask(t.Context(), user, name); err != nil {
				t.Fatal(err)
			}
		}
		ask(alice, "a")
		for i := range 100 {
			ask(mallory, fmt.Sprint("m", i))
		}
		if n := len(s.entries); n != 5 {
			t.Errorf("%d entries", n)
		}
		s.wantCalls("a", 1)
		ask(alice, "a")
		s.wantCalls("a", 0)
		// The oldest went first.
		s.wantCalls("m99", 1)
		s.wantCalls("m0", 1)
		ask(mallory, "m99")
		ask(mallory, "m0")
		s.wantCalls("m99", 0)
		s.wantCalls("m0", 1)

		// Many users together stay within the whole.
		for i := range 100 {
			ask(uuid.New(), fmt.Sprint("b", i))
		}
		if n := len(s.entries); n != 10 {
			t.Errorf("%d entries", n)
		}

		// Failures count too, or there could be any number.
		s.answer = func(context.Context) (string, error) { return "", errors.New("down") }
		for i := range 100 {
			_, _ = s.ask(t.Context(), mallory, fmt.Sprint("f", i))
		}
		if n := len(s.entries); n > 20 {
			t.Errorf("%d entries", n)
		}
	})
}
