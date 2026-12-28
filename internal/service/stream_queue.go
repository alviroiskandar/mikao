package service

import (
	"context"
	"sync"
)

// queue passes things on in order, from whoever must not wait to one who
// takes them. It has room for a number of them and a total size.
type queue[T any] struct {
	maxItems, maxSize int

	mu    sync.Mutex
	items []queued[T]
	size  int
	err   error
	ready chan struct{}
}

type queued[T any] struct {
	value T
	size  int
}

func newQueue[T any](maxItems, maxSize int) *queue[T] {
	return &queue[T]{maxItems: maxItems, maxSize: maxSize, ready: make(chan struct{}, 1)}
}

// push adds something, or returns false if there is no room. Something
// larger than maxSize finds room only alone. After end it does nothing.
func (q *queue[T]) push(value T, size int) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return true
	}
	if len(q.items) >= q.maxItems || len(q.items) > 0 && q.size+size > q.maxSize {
		return false
	}
	q.items = append(q.items, queued[T]{value, size})
	q.size += size
	q.signal()
	return true
}

func (q *queue[T]) isHalfFull() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return 2*len(q.items) > q.maxItems || 2*q.size > q.maxSize
}

// end makes pop return an error from now on. What is still there is
// dropped: whoever waits for it may have lost the right to see it.
func (q *queue[T]) end(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err == nil {
		q.err, q.items, q.size = err, nil, 0
		q.signal()
	}
}

func (q *queue[T]) signal() {
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

// pop waits for the next thing. Only one may call it at a time.
func (q *queue[T]) pop(ctx context.Context) (T, error) {
	for {
		value, found, err := q.take()
		if found || err != nil {
			return value, err
		}
		select {
		case <-q.ready:
		case <-ctx.Done():
			return value, ctx.Err()
		}
	}
}

func (q *queue[T]) take() (value T, found bool, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil || len(q.items) == 0 {
		return value, false, q.err
	}
	first := q.items[0]
	q.items[0] = queued[T]{} // for the garbage collector
	q.items = q.items[1:]
	q.size -= first.size
	return first.value, true, nil
}
