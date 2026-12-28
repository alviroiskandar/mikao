package cache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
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

	// Servers whose names begin with "slow" never answer. "stuck" ones
	// ignore even the end of the context, until stuck is closed.
	stuck         chan struct{}
	running, most atomic.Int32
}

const kilobyte = 1 << 10

func newServers(t *testing.T) *servers {
	t.Helper()
	guard, err := netguard.New("")
	if err != nil {
		t.Fatal(err)
	}
	s := &servers{t: t, guard: guard, calls: map[string]int{}, stuck: make(chan struct{})}
	s.answer = func(context.Context) (string, error) { return strings.Repeat("a", kilobyte-overhead), nil }
	s.Servers = NewServers("texts", Limits{time.Hour, 10 * kilobyte, 4 * kilobyte}, NewCalls(2, 5), slog.New(slog.DiscardHandler),
		func(ctx context.Context, server netguard.Origin) (string, error) {
			s.mu.Lock()
			s.calls[server.Host()]++
			s.most.Store(max(s.most.Load(), s.running.Add(1)))
			s.mu.Unlock()
			defer s.running.Add(-1)
			switch {
			case strings.HasPrefix(server.Host(), "slow"):
				<-ctx.Done()
				return "", ctx.Err()
			case strings.HasPrefix(server.Host(), "stuck"):
				<-s.stuck
				return "", errors.New("down")
			}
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

// askAndLeave asks for a server like a page that does not wait for long.
func (s *servers) askAndLeave(user uuid.UUID, name string) error {
	ctx, cancel := context.WithTimeout(s.t.Context(), time.Second)
	defer cancel()
	_, err := s.ask(ctx, user, name)
	return err
}

func TestCallsAtOnceAreLimited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServers(t)
		wantRunning := func(what string, want int) {
			t.Helper()
			synctest.Wait()
			if got := int(s.running.Load()); got != want {
				t.Errorf("%s: %d calls are running, want %d", what, got, want)
			}
		}
		start := time.Now()
		for i, name := range []string{"m", "n", "o"} {
			user := uuid.New()
			var wg sync.WaitGroup
			for j := range 6 {
				wg.Go(func() {
					if err := s.askAndLeave(user, fmt.Sprint("slow-", name, j)); !errors.Is(err, context.DeadlineExceeded) {
						t.Errorf("got %v", err)
					}
				})
			}
			// Nobody waits for them after a second, but they go on.
			wg.Wait()
			wantRunning(name, min(5, (i+1)*2))
		}
		// These three have taken all places, but only until the calls end,
		// and what else they asked for does not go first.
		if _, err := s.ask(t.Context(), uuid.New(), "a"); err != nil || time.Since(start) != callLimit {
			t.Errorf("got %v after %v", err, time.Since(start))
		}
		time.Sleep(3 * fetchLimit)
		wantRunning("at the end", 0)
		if most := s.most.Load(); most != 5 {
			t.Errorf("%d calls ran at once", most)
		}
	})
}

// Somebody whose own servers are slow keeps nobody from a server that both
// use.
func TestOthersDoNotWaitForAUsersTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServers(t)
		mallory := uuid.New()
		for _, name := range []string{"slow1", "slow2", "slow3", "shared"} {
			_ = s.askAndLeave(mallory, name)
		}
		s.wantCalls("shared", 0)
		start := time.Now()
		if _, err := s.ask(t.Context(), uuid.New(), "shared"); err != nil || time.Since(start) != 0 {
			t.Errorf("got %v after %v", err, time.Since(start))
		}
		s.wantCalls("shared", 1)
		time.Sleep(2 * fetchLimit)
		s.wantCalls("shared", 0)
	})
}

// That there was no time to ask a server says nothing about the server.
func TestBusyIsNotKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServers(t)
		user := uuid.New()
		_ = s.askAndLeave(user, "stuck1")
		_ = s.askAndLeave(user, "stuck2")
		start := time.Now()
		if _, err := s.ask(t.Context(), user, "a"); !errors.Is(err, ErrBusy) || time.Since(start) != waitLimit {
			t.Errorf("got %v after %v", err, time.Since(start))
		}
		s.wantCalls("a", 0)
		close(s.stuck)
		if _, err := s.ask(t.Context(), user, "a"); err != nil {
			t.Error(err)
		}
	})
}
