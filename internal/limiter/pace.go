package limiter

import (
	"context"
	"time"
)

const (
	// paceRate is how many units pass in a second, after paceBurst at once. A
	// message is a unit, or more if it is long: one for each paceUnit bytes.
	paceRate  = 100
	paceBurst = 1000
	paceUnit  = 10 << 10
)

// Pace is how fast the messages of a server are read, whatever it sends. One
// at a time may use it.
type Pace struct {
	units float64
	last  time.Time
}

// NewPace returns a Pace that begins now.
func NewPace() *Pace { return &Pace{units: paceBurst, last: time.Now()} }

// Wait waits after a message of a size in bytes if there were too many. The
// error is that of ctx.
func (p *Pace) Wait(ctx context.Context, size int) error {
	now := time.Now()
	p.units = min(p.units+now.Sub(p.last).Seconds()*paceRate, paceBurst)
	p.last = now
	p.units -= 1 + float64(size)/paceUnit
	if p.units >= 0 {
		return nil
	}
	select {
	case <-time.After(time.Duration(-p.units / paceRate * float64(time.Second))):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
