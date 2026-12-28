package web

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mikao/internal/breaker"
)

// fakeRenderer returns a client of a renderer that answers with h, and
// what it logs.
func fakeRenderer(t *testing.T, h http.HandlerFunc) (*renderer, *bytes.Buffer) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	var log bytes.Buffer
	return newRenderer(srv.URL, slog.New(slog.NewTextHandler(&log, nil))), &log
}

func write(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
}

func TestRender(t *testing.T) {
	r, _ := fakeRenderer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/render" {
			t.Errorf("got %s %s", r.Method, r.URL)
		}
		write(`{"html":"<p>","head":{"title":"T","description":"D"}}`)(w, r)
	})
	got, ok := r.render(t.Context(), "front", []byte("{}"))
	want := rendered{HTML: "<p>", Head: head{Title: "T", Description: "D"}}
	if !ok || got != want {
		t.Errorf("got %+v, %v", got, ok)
	}
}

func TestRendererDownIsNotAskedEveryTime(t *testing.T) {
	var asked atomic.Int32
	release := make(chan struct{})
	r, log := fakeRenderer(t, func(http.ResponseWriter, *http.Request) {
		asked.Add(1)
		<-release
	})
	defer close(release)

	start := time.Now()
	for range 50 {
		if _, ok := r.render(t.Context(), "front", nil); ok {
			t.Fatal("rendered without an answer")
		}
	}
	if n := asked.Load(); n != breaker.Failures {
		t.Errorf("asked %d times, want %d", n, breaker.Failures)
	}
	if took := time.Since(start); took > (breaker.Failures+2)*renderTimeout {
		t.Errorf("50 requests took %v", took)
	}
	if n := strings.Count(log.String(), "renderer is down"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, log)
	}
}

func TestTimeLimitCoversTheBody(t *testing.T) {
	release := make(chan struct{})
	r, _ := fakeRenderer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-release
	})
	defer close(release)
	if _, err := r.ask(t.Context(), nil); err == nil || !strings.Contains(err.Error(), errNoAnswer.Error()) {
		t.Errorf("got error %v", err)
	}
}

// A page that cannot be rendered says nothing about other pages.
func TestBadPagesDoNotStopRendering(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"error":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"redirect":  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/other", http.StatusFound) },
		"not JSON":  write("<html>"),
		"empty":     write("{}"),
		"too large": write(`{"html":"` + strings.Repeat("a", maxRendered) + `"}`),
	} {
		t.Run(name, func(t *testing.T) {
			var asked int
			r, log := fakeRenderer(t, func(w http.ResponseWriter, r *http.Request) {
				asked++
				h(w, r)
			})
			for range breaker.Failures + 1 {
				if _, ok := r.render(t.Context(), "bad", []byte(`"secret"`)); ok {
					t.Error("accepted")
				}
			}
			if asked != breaker.Failures+1 {
				t.Errorf("asked %d times", asked)
			}
			if !strings.Contains(log.String(), "page=bad") || strings.Contains(log.String(), "secret") {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}

func TestDisconnectedClientsAreNoFailures(t *testing.T) {
	var leave context.CancelFunc
	r, log := fakeRenderer(t, func(w http.ResponseWriter, r *http.Request) {
		leave()
		write(`{"html":"<p>"}`)(w, r)
	})
	for range 2 * breaker.Failures {
		var ctx context.Context
		ctx, leave = context.WithCancel(t.Context())
		r.render(ctx, "front", nil)
		r.render(ctx, "front", nil) // Gone before the renderer is asked.
		leave()
	}
	if log.Len() != 0 {
		t.Errorf("log:\n%s", log)
	}
	// If one had counted, fewer than usual would open the breaker.
	for range breaker.Failures - 1 {
		if r.breaker.Failed() {
			t.Error("a client that left counts as a failure")
		}
	}
}
