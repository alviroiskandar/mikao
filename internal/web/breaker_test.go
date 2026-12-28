package web

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestBreaker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b breaker
		allow := func(want bool) {
			t.Helper()
			if got := b.allow(); got != want {
				t.Fatalf("allow() = %v, want %v", got, want)
			}
		}

		for i := range breakerFailures {
			allow(true)
			if opened := b.failed(); opened != (i == breakerFailures-1) {
				t.Fatalf("failure %d: opened = %v", i+1, opened)
			}
		}
		allow(false)

		time.Sleep(breakerPause)
		allow(true) // One request tries,
		allow(false)
		if b.failed() { // and fails.
			t.Error("opened while open")
		}
		allow(false)

		// The next one's result never comes; that must not block others.
		time.Sleep(breakerPause)
		allow(true)
		allow(false)

		time.Sleep(breakerPause)
		allow(true)
		if !b.succeeded() {
			t.Error("a success did not close the breaker")
		}
		allow(true)
		allow(true)
	})
}

func TestBreakerCountsFailuresInARow(t *testing.T) {
	var b breaker
	for range 3 * breakerFailures {
		b.failed()
		if b.succeeded() || !b.allow() {
			t.Fatal("opened although the service answers in between")
		}
	}
}
