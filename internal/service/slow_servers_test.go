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

// newSlowServer starts a server whose answer from an endpoint is slow.
func (s *slowServers) newSlowServer(t *testing.T, endpoint, answer string) *misskeytest.Fake {
	t.Helper()
	const length = 7 << 20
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
		fakes = append(fakes, slow.newSlowServer(t, "emojis", `{"emojis":[{"name":"a","url":"https://misskey.example/a.png"}]}`))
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
