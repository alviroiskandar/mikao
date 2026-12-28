package limiter

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
	"uuid"
)

func TestPerUser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPerUser(2)
		alice, bob := uuid.New(), uuid.New()
		enter := func(user uuid.UUID) (func(), error) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			return p.Enter(ctx, user)
		}
		var leave [2]func()
		for i := range leave {
			var err error
			if leave[i], err = enter(alice); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := enter(alice); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a third: got %v", err)
		}
		start := time.Now()
		ofBob, err := enter(bob)
		if err != nil || time.Since(start) != 0 {
			t.Errorf("another user: got %v after %v", err, time.Since(start))
		}
		time.AfterFunc(time.Second/2, leave[0])
		third, err := enter(alice)
		if err != nil || time.Since(start) != time.Second/2 {
			t.Errorf("after one has left: got %v after %v", err, time.Since(start))
		}
		third()
		leave[1]()
		ofBob()
		if len(p.users) != 0 {
			t.Errorf("%d users are left", len(p.users))
		}
	})
}

func TestTryEnter(t *testing.T) {
	p := NewPerUser(1)
	alice, bob := uuid.New(), uuid.New()
	leave := p.TryEnter(alice)
	if leave == nil {
		t.Fatal("no place for the first")
	}
	if p.TryEnter(alice) != nil {
		t.Error("a place for the second")
	}
	ofBob := p.TryEnter(bob)
	if ofBob == nil {
		t.Fatal("no place for another user")
	}
	ofBob()
	leave()
	if leave = p.TryEnter(alice); leave == nil {
		t.Fatal("no place after the first has left")
	}
	leave()
	if len(p.users) != 0 {
		t.Errorf("%d users are left", len(p.users))
	}
}
