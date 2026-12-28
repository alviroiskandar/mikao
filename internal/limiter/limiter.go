// Package limiter limits how much users do at the same time.
package limiter

import (
	"context"
	"sync"
	"uuid"
)

// PerUser lets each user do a number of things at once. Further ones wait.
// What one user does never makes another one wait.
type PerUser struct {
	atOnce int

	mu    sync.Mutex
	users map[uuid.UUID]*places
}

// places has an element for each thing the user is doing.
type places struct {
	taken chan struct{}
	// interested counts who is in or waits; without any, the entry goes.
	interested int
}

// NewPerUser returns a PerUser for this many things at once.
func NewPerUser(atOnce int) *PerUser {
	return &PerUser{atOnce: atOnce, users: map[uuid.UUID]*places{}}
}

// Enter waits for the user's turn. Without an error, leave must be called
// once at the end. The error is that of ctx.
func (p *PerUser) Enter(ctx context.Context, user uuid.UUID) (leave func(), err error) {
	of, forget := p.approach(user)
	select {
	case of.taken <- struct{}{}:
		return func() { <-of.taken; forget() }, nil
	case <-ctx.Done():
		forget()
		return nil, ctx.Err()
	}
}

// TryEnter is Enter for who would rather go away than wait. It returns nil
// if there is no place.
func (p *PerUser) TryEnter(user uuid.UUID) (leave func()) {
	of, forget := p.approach(user)
	select {
	case of.taken <- struct{}{}:
		return func() { <-of.taken; forget() }
	default:
		forget()
		return nil
	}
}

// approach returns the places of a user. The caller must call forget when
// it needs them no more.
func (p *PerUser) approach(user uuid.UUID) (of *places, forget func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	of = p.users[user]
	if of == nil {
		of = &places{taken: make(chan struct{}, p.atOnce)}
		p.users[user] = of
	}
	of.interested++
	return of, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if of.interested--; of.interested == 0 {
			delete(p.users, user)
		}
	}
}
