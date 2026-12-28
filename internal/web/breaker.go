package web

import (
	"sync"
	"time"
)

const (
	// breakerFailures is how many failures in a row open a breaker.
	breakerFailures = 3
	// breakerPause is how often an open breaker lets one request try.
	breakerPause = 5 * time.Second
)

// breaker keeps requests from waiting for a service that is down. Its
// zero value is closed: everything passes.
type breaker struct {
	mu       sync.Mutex
	failures int
	nextTry  time.Time
}

// allow tells whether to ask the service. While the breaker is open, one
// request per breakerPause may, and closes it by succeeding.
func (b *breaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failures < breakerFailures {
		return true
	}
	now := time.Now()
	if now.Before(b.nextTry) {
		return false
	}
	b.nextTry = now.Add(breakerPause)
	return true
}

// succeeded reports an answer. It returns whether that closed b.
func (b *breaker) succeeded() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	closed := b.failures >= breakerFailures
	b.failures = 0
	return closed
}

// failed reports a missing answer. It returns whether that opened b.
func (b *breaker) failed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	if b.failures != breakerFailures {
		return false
	}
	b.nextTry = time.Now().Add(breakerPause)
	return true
}
