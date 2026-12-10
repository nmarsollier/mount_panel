// Package statecache provides a minimal single-value cache with freshness (TTL)
// enforcement, concurrent-acquisition coalescing, and generation-based
// invalidation. It is transport- and device-agnostic: it knows nothing about
// CDC, CSV, Alpaca or device semantics.
//
// The contract implemented here is defined in docs/PERF01_DESIGN.md §4.1–§4.2:
// one stored snapshot per instance, at most one active loader, generation
// changes only through Invalidate, and no automatic loader replay.
package statecache

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrInvalidated is returned when an acquisition completed but was invalidated
// by a generation change (an Invalidate, or a session change that called
// Invalidate) while the loader was running. The value was neither stored nor
// returned as a success.
var ErrInvalidated = errors.New("state cache invalidated")

// Snapshot is an immutable value plus the acquisition metadata that belongs to
// that exact value. The value and its timestamp are always returned together so
// a consumer can never read a timestamp that corresponds to a different value.
type Snapshot[T any] struct {
	Value      T
	AcquiredAt time.Time // monotonic; when the CDC acquisition completed
	Fresh      bool      // true when this Get performed and published a fresh acquisition
}

// loadResult carries the outcome of one active acquisition to its waiters. Each
// acquisition allocates its own loadResult, so a waiter reads the result of the
// specific acquisition it waited on, never a later one.
type loadResult[T any] struct {
	done       chan struct{}
	gen        uint64 // generation captured when the load started
	val        T
	err        error
	acquiredAt time.Time
}

// Cache stores one snapshot value with its acquisition time.
type Cache[T any] struct {
	mu         sync.Mutex
	generation uint64
	value      T
	has        bool
	acquiredAt time.Time
	active     *loadResult[T] // non-nil while a loader is running
}

// New returns an empty cache.
func New[T any]() *Cache[T] {
	return &Cache[T]{}
}

// Get returns a snapshot whose value is no older than maxAge, or acquires one.
// maxAge <= 0 forces a fresh acquisition (never a cache hit, never a reuse of an
// in-flight acquisition). Fresh reports whether the loader ran and was published
// for this call.
func (c *Cache[T]) Get(ctx context.Context, maxAge time.Duration, loader func(context.Context) (T, error)) (Snapshot[T], error) {
	// wantGen is the generation this invocation has validated for a shared
	// acquisition it is waiting behind. Once set, every subsequent loop iteration
	// must stay within that generation: crossing into a later generation would be
	// an implicit acquisition in a new generation (E256).
	var wantGen uint64
	wantGenSet := false

	for {
		// A context that is already cancelled must not start a loader, reuse a
		// cached value, or continue into another acquisition (E252).
		if err := ctx.Err(); err != nil {
			return Snapshot[T]{}, err
		}

		c.mu.Lock()

		// A Get invocation affected by an invalidation must not silently enter a
		// later generation (E256).
		if wantGenSet && c.generation != wantGen {
			c.mu.Unlock()
			return Snapshot[T]{}, ErrInvalidated
		}

		// Fast path: a cached value satisfies a positive maxAge.
		if maxAge > 0 && c.has && time.Since(c.acquiredAt) <= maxAge {
			snap := Snapshot[T]{Value: c.value, AcquiredAt: c.acquiredAt, Fresh: false}
			c.mu.Unlock()
			return snap, nil
		}

		// If another acquisition is in flight, wait for it.
		if c.active != nil {
			l := c.active
			c.mu.Unlock()

			select {
			case <-l.done:
				if err := ctx.Err(); err != nil {
					return Snapshot[T]{}, err
				}
				// The shared outcome reaches every waiter, whatever its maxAge: a
				// loader failure or an invalidation is never ignored by a fresh
				// request (E255).
				if l.err != nil {
					return Snapshot[T]{}, l.err
				}
				// The shared acquisition succeeded. Revalidate the generation and,
				// when a further acquisition is required, start it without
				// releasing mu, so an invalidation cannot slip in between (E254).
				c.mu.Lock()
				if c.generation != l.gen {
					c.mu.Unlock()
					return Snapshot[T]{}, ErrInvalidated
				}
				if maxAge > 0 && time.Since(l.acquiredAt) <= maxAge {
					val, at := l.val, l.acquiredAt
					c.mu.Unlock()
					return Snapshot[T]{Value: val, AcquiredAt: at, Fresh: false}, nil
				}
				// A fresh request, or a positive consumer whose value is too old:
				// remember the validated generation and fall through (still holding
				// mu) to start a further acquisition (E256).
				wantGen = l.gen
				wantGenSet = true
			case <-ctx.Done():
				return Snapshot[T]{}, ctx.Err()
			}
		}

		// Become the loader. mu is held here, either from the top of the loop or
		// from the waiter fall-through above. Another loader may have started in
		// the gap where a waiter released mu; wait for it rather than overwrite it.
		if c.active != nil {
			c.mu.Unlock()
			continue
		}
		l := &loadResult[T]{done: make(chan struct{})}
		l.gen = c.generation
		c.active = l
		c.mu.Unlock()

		v, err := loader(ctx)

		// Commit. Generation validity is checked before the ordinary loader
		// outcome, so an invalidated acquisition yields ErrInvalidated regardless
		// of whether its loader succeeded or failed (E254).
		c.mu.Lock()
		c.active = nil
		now := time.Now()
		if l.gen != c.generation {
			l.err = ErrInvalidated
			l.acquiredAt = now
			close(l.done)
			c.mu.Unlock()
			return Snapshot[T]{}, ErrInvalidated
		}
		if err != nil {
			l.err = err
			l.acquiredAt = now
			close(l.done)
			c.mu.Unlock()
			return Snapshot[T]{}, err
		}
		c.value = v
		c.has = true
		c.acquiredAt = now
		l.val = v
		l.acquiredAt = now
		close(l.done)
		c.mu.Unlock()
		return Snapshot[T]{Value: v, AcquiredAt: now, Fresh: true}, nil
	}
}

// Invalidate drops the cached value and bumps the generation, so a stale
// in-flight acquisition can be neither stored nor returned.
func (c *Cache[T]) Invalidate() {
	c.mu.Lock()
	c.generation++
	c.has = false
	var zero T
	c.value = zero
	c.mu.Unlock()
}

// Peek returns the cached value when it is present and no older than maxAge,
// without starting or joining an acquisition. ok is false when a fresh acquisition
// is required. It never blocks and never performs IO. It mirrors the Get fast path,
// so a caller can take a valid-cache-hit path without coordinating an acquisition.
func (c *Cache[T]) Peek(maxAge time.Duration) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.has && maxAge > 0 && time.Since(c.acquiredAt) <= maxAge {
		return c.value, true
	}
	var zero T
	return zero, false
}
