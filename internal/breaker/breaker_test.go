package breaker

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestBreaker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b Breaker
		allow := func(want bool) {
			t.Helper()
			if got := b.Allow(); got != want {
				t.Fatalf("Allow() = %v, want %v", got, want)
			}
		}

		for i := range Failures {
			allow(true)
			if opened := b.Failed(); opened != (i == Failures-1) {
				t.Fatalf("failure %d: opened = %v", i+1, opened)
			}
		}
		allow(false)

		time.Sleep(pause)
		allow(true) // One request tries,
		allow(false)
		if b.Failed() { // and fails.
			t.Error("opened while open")
		}
		allow(false)

		// The next one's result never comes; that must not block others.
		time.Sleep(pause)
		allow(true)
		allow(false)

		time.Sleep(pause)
		allow(true)
		if !b.Succeeded() {
			t.Error("a success did not close the breaker")
		}
		allow(true)
		allow(true)
	})
}

func TestBreakerCountsFailuresInARow(t *testing.T) {
	var b Breaker
	for range 3 * Failures {
		b.Failed()
		if b.Succeeded() || !b.Allow() {
			t.Fatal("opened although the service answers in between")
		}
	}
}
