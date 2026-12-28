package service_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

// slowServers are servers of one user that never finish a long answer
// before release is closed.
type slowServers struct {
	release chan struct{}

	mu            sync.Mutex
	running, most int
}

func (s *slowServers) count(change int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running += change
	s.most = max(s.most, s.running)
}

// calls returns how many calls are running, and how many did at most.
func (s *slowServers) calls() (running, most int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running, s.most
}

// newSlowServer starts a server whose answer from an endpoint is slow and
// has more than length bytes.
func (s *slowServers) newSlowServer(t *testing.T, endpoint string, length int, answer string) *misskeytest.Fake {
	t.Helper()
	var fake *misskeytest.Fake
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/"+endpoint {
			fake.ServeHTTP(w, r)
			return
		}
		s.count(1)
		defer s.count(-1)
		_, _ = w.Write(bytes.Repeat([]byte(" "), length))
		_ = http.NewResponseController(w).Flush()
		select {
		case <-s.release:
		case <-r.Context().Done():
		}
		_, _ = io.WriteString(w, answer)
	}))
	fake = misskeytest.NewFakeAt(server.Listener.Addr().String(), t.Errorf)
	server.Start()
	t.Cleanup(server.Close)
	return fake
}

// One user has servers that answer slowly and at length. Only a few of the
// answers are in memory at a time, also when nobody waits for them any
// more, and another user does not notice.
func TestSlowServersOfOneUser(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	slow := &slowServers{release: make(chan struct{})}
	fakes := []*misskeytest.Fake{f.server}
	for range 6 {
		fakes = append(fakes, slow.newSlowServer(t, "emojis", 7<<20, `{"emojis":[{"name":"a","url":"https://misskey.example/a.png"}]}`))
	}
	f.guard = misskeytest.Guard(t, fakes...)
	f.restart(f.guard, f.keyFile)
	alice, mallory := f.add("alice", authz.User), f.add("mallory", authz.User)
	f.server.SetEmojis(map[string]string{"a": "https://misskey.example/a.png"})
	ofAlice, _ := f.connect(alice, f.server, "ali")
	var ofMallory []service.Connection
	for i, fake := range fakes[1:] {
		connection, _ := f.connect(mallory, fake, fmt.Sprint("mal", i))
		ofMallory = append(ofMallory, connection)
	}
	emojis := func(connection service.Connection) (n int) {
		err := f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
			n = len(a.EmojiURLs(ctx, "a"))
			return nil
		})
		if err != nil {
			t.Error(err)
		}
		return n
	}

	var wg sync.WaitGroup
	for range 3 {
		for _, connection := range ofMallory {
			wg.Go(func() {
				if emojis(connection) != 0 {
					t.Error("a slow server has answered")
				}
			})
		}
	}
	wg.Wait() // They have given up.
	if n, _ := slow.calls(); n != service.ServerCallsPerUser {
		t.Errorf("%d calls go on, want %d", n, service.ServerCallsPerUser)
	}
	if emojis(ofAlice) != 1 {
		t.Error("another user had to wait")
	}

	close(slow.release)
	deadline := time.Now().Add(20 * time.Second)
	for _, connection := range ofMallory {
		for emojis(connection) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("a server was never asked")
			}
		}
	}
	if _, most := slow.calls(); most != service.ServerCallsPerUser {
		t.Errorf("%d answers were read at once", most)
	}
}

// The same for calls with a key, whose answers are not shared.
func TestSlowCallsOfOneUser(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	slow := &slowServers{release: make(chan struct{})}
	server := slow.newSlowServer(t, "users/show", 500_000, `{"id":"x","username":"x"}`)
	f.guard = misskeytest.Guard(t, f.server, server)
	f.restart(f.guard, f.keyFile)
	alice, mallory := f.add("alice", authz.User), f.add("mallory", authz.User)
	ofAlice, _ := f.connect(alice, f.server, "ali")
	ofMallory, _ := f.connect(mallory, server, "mal")
	key := server.AddKey("mal2")

	// Reads that several can wait for go on when nobody does.
	var wg sync.WaitGroup
	for i := range 2 * service.CallsPerUser {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			err := f.with(ofMallory, func(_ context.Context, a *service.ActiveAccount) error {
				_, err := a.Profile(ctx, fmt.Sprint("id", i))
				return err
			})
			wantError(t, "Profile", err, context.DeadlineExceeded)
		})
	}
	wg.Wait()
	if n, _ := slow.calls(); n != service.CallsPerUser {
		t.Errorf("%d calls go on, want %d", n, service.CallsPerUser)
	}
	server.Calls()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := f.Connect(ctx, service.AsUser(mallory.ID), mallory.ID, server.URL, config.NewSecret(key))
	wantError(t, "Connect", err, misskey.ErrBusy)
	if calls := server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked for %v", calls)
	}
	f.wantProfile("another user", ofAlice, "ali", 1)
	// An access token can still be revoked.
	gone, err := f.RemoveConnection(t.Context(), service.AsUser(mallory.ID), ofMallory.ID)
	if err != nil || gone.Err != nil {
		t.Errorf("got %v, %v", gone.Err, err)
	}

	close(slow.release)
	_, err = f.Connect(t.Context(), service.AsUser(mallory.ID), mallory.ID, server.URL, config.NewSecret(key))
	must(t, err)
	if _, most := slow.calls(); most != service.CallsPerUser {
		t.Errorf("%d answers were read at once", most)
	}
}
