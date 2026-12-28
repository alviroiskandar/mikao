// Package breaker keeps requests from waiting for a service that is down.
package breaker

import (
	"sync"
	"time"
)

const (
	// Failures is how many failures in a row open a breaker.
	Failures = 3
	// pause is how often an open breaker lets one request try.
	pause = 5 * time.Second
)

// Breaker keeps requests from waiting for a service that is down. Its
// zero value is closed: everything passes.
type Breaker struct {
	mu       sync.Mutex
	failures int
	nextTry  time.Time
}

// Allow tells whether to ask the service. While the breaker is open, one
// request per pause may, and closes it by succeeding.
func (b *Breaker) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failures < Failures {
		return true
	}
	now := time.Now()
	if now.Before(b.nextTry) {
		return false
	}
	b.nextTry = now.Add(pause)
	return true
}

// Succeeded reports an answer. It returns whether that closed b.
func (b *Breaker) Succeeded() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	closed := b.failures >= Failures
	b.failures = 0
	return closed
}

// Failed reports a missing answer. It returns whether that opened b.
func (b *Breaker) Failed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	if b.failures != Failures {
		return false
	}
	b.nextTry = time.Now().Add(pause)
	return true
}
