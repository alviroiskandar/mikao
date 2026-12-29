package limiter

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestPace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPace()
		wait := func(messages, size int) time.Duration {
			start := time.Now()
			for range messages {
				if err := p.Wait(t.Context(), size); err != nil {
					t.Fatal(err)
				}
			}
			return time.Since(start).Round(100 * time.Millisecond)
		}
		if got := wait(paceBurst, 0); got != 0 {
			t.Errorf("a burst takes %v", got)
		}
		if got := wait(5*paceRate, 0); got != 5*time.Second {
			t.Errorf("many messages take %v", got)
		}
		// Each counts as eleven.
		if got := wait(paceRate, 10*paceUnit); got != 11*time.Second {
			t.Errorf("long messages take %v", got)
		}
		time.Sleep(time.Hour)
		if got := wait(paceBurst, 0); got != 0 {
			t.Errorf("a burst after a pause takes %v", got)
		}
	})
}
