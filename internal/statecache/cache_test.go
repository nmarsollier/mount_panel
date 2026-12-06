package statecache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var errTest = errors.New("test error")

// gate is a controllable loader for deterministic concurrency tests. It records
// each invocation, signals started (buffered), and blocks until release is
// closed, then returns val/err. Cancelling ctx while blocked returns ctx.Err().
type gate struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	val     int
	err     error
}

func newGate(val int, err error) *gate {
	return &gate{
		started: make(chan struct{}, 16),
		release: make(chan struct{}),
		val:     val,
		err:     err,
	}
}

func (g *gate) load(ctx context.Context) (int, error) {
	g.calls.Add(1)
	g.started <- struct{}{}
	select {
	case <-g.release:
		return g.val, g.err
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (g *gate) releaseNow() { close(g.release) }

// settle yields the scheduler for a moment so that a goroutine just launched
// reaches its blocking wait. It is used only where a coalescing consumer's
// blocked state cannot be observed through a channel handshake, and is the one
// deliberate non-deterministic element of these otherwise deterministic tests.
func settle() { time.Sleep(5 * time.Millisecond) }

// expire guarantees a snapshot has aged past expireMaxAge: the sleep is far
// longer than the maxAge used in the expiration assertions below.
const (
	expireMaxAge = time.Millisecond
	expireSleep  = 10 * time.Millisecond
)

func TestInitialMiss(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	snap, err := c.Get(context.Background(), time.Hour, g.load)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if snap.Value != 42 {
		t.Fatalf("value = %d, want 42", snap.Value)
	}
	if !snap.Fresh {
		t.Fatal("Fresh = false, want true on initial miss")
	}
	if snap.AcquiredAt.IsZero() {
		t.Fatal("AcquiredAt is zero, want a real timestamp")
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1", g.calls.Load())
	}
}

func TestValidHit(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	if _, err := c.Get(context.Background(), time.Hour, g.load); err != nil {
		t.Fatal(err)
	}
	snap, err := c.Get(context.Background(), time.Hour, g.load)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if snap.Value != 42 {
		t.Fatalf("value = %d, want 42", snap.Value)
	}
	if snap.Fresh {
		t.Fatal("Fresh = true, want false on a cache hit")
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1", g.calls.Load())
	}
}

func TestExpiredSnapshot(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	if _, err := c.Get(context.Background(), time.Hour, g.load); err != nil {
		t.Fatal(err)
	}
	// Guarantee the snapshot ages past the small maxAge below.
	time.Sleep(expireSleep)
	snap, err := c.Get(context.Background(), expireMaxAge, g.load)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if !snap.Fresh {
		t.Fatal("Fresh = false, want true on an expired snapshot")
	}
	if g.calls.Load() != 2 {
		t.Fatalf("loader calls = %d, want 2", g.calls.Load())
	}
}

func TestFreshnessBoundary(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	if _, err := c.Get(context.Background(), time.Hour, g.load); err != nil {
		t.Fatal(err)
	}

	// A positive maxAge well above the snapshot's age is a hit (age <= maxAge).
	hit, err := c.Get(context.Background(), time.Hour, g.load)
	if err != nil {
		t.Fatal(err)
	}
	if hit.Fresh {
		t.Fatal("large maxAge: Fresh = true, want false (age <= maxAge)")
	}

	// A positive maxAge below the guaranteed age is a miss (age > maxAge).
	time.Sleep(expireSleep)
	miss, err := c.Get(context.Background(), expireMaxAge, g.load)
	if err != nil {
		t.Fatal(err)
	}
	if !miss.Fresh {
		t.Fatal("small maxAge: Fresh = false, want true (age > maxAge)")
	}

	// maxAge <= 0 is the boundary at which caching turns off entirely: every call
	// is a fresh acquisition, never a hit.
	for _, m := range []time.Duration{0, -time.Nanosecond} {
		snap, err := c.Get(context.Background(), m, g.load)
		if err != nil {
			t.Fatalf("maxAge %v: err = %v", m, err)
		}
		if !snap.Fresh {
			t.Fatalf("maxAge %v: Fresh = false, want true", m)
		}
	}
}

func TestDifferentMaxAgeAgainstSameSnapshot(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	if _, err := c.Get(context.Background(), time.Hour, g.load); err != nil {
		t.Fatal(err)
	}

	hit, err := c.Get(context.Background(), time.Hour, g.load)
	if err != nil {
		t.Fatal(err)
	}
	if hit.Fresh {
		t.Fatal("large maxAge: Fresh = true, want false (hit)")
	}

	time.Sleep(expireSleep)
	miss, err := c.Get(context.Background(), expireMaxAge, g.load)
	if err != nil {
		t.Fatal(err)
	}
	if !miss.Fresh {
		t.Fatal("small maxAge: Fresh = false, want true (miss)")
	}
	if g.calls.Load() != 2 {
		t.Fatalf("loader calls = %d, want 2", g.calls.Load())
	}
}

func TestSequentialExplicitFreshAcquisitions(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	a, err := c.Get(context.Background(), 0, g.load)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Get(context.Background(), 0, g.load)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Fresh || !b.Fresh {
		t.Fatalf("Fresh = (%v, %v), want (true, true)", a.Fresh, b.Fresh)
	}
	if g.calls.Load() != 2 {
		t.Fatalf("loader calls = %d, want 2", g.calls.Load())
	}
}

func TestCoalescing(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)

	const n = 8
	startGate := make(chan struct{})
	values := make([]int, n)
	fresh := make([]bool, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-startGate
			snap, err := c.Get(context.Background(), time.Hour, g.load)
			values[i] = snap.Value
			fresh[i] = snap.Fresh
			errs[i] = err
		}(i)
	}

	close(startGate)
	<-g.started

	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (coalesced)", g.calls.Load())
	}
	g.releaseNow()
	wg.Wait()

	freshCount := 0
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("consumer %d err = %v, want nil", i, errs[i])
		}
		if values[i] != 42 {
			t.Fatalf("consumer %d value = %d, want 42", i, values[i])
		}
		if fresh[i] {
			freshCount++
		}
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (no additional acquisition)", g.calls.Load())
	}
	if freshCount != 1 {
		t.Fatalf("Fresh count = %d, want exactly 1", freshCount)
	}
}

func TestFreshWaitsBehindExisting(t *testing.T) {
	c := New[int]()
	a := newGate(1, nil)
	b := newGate(2, nil)
	b.releaseNow()

	aDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, a.load)
		aDone <- err
	}()
	<-a.started

	bDone := make(chan Snapshot[int], 1)
	bErr := make(chan error, 1)
	go func() {
		snap, err := c.Get(context.Background(), 0, b.load)
		bDone <- snap
		bErr <- err
	}()

	select {
	case <-b.started:
		t.Fatal("fresh loader ran before the existing acquisition completed")
	default:
	}

	a.releaseNow()
	if err := <-aDone; err != nil {
		t.Fatalf("existing acquisition err = %v, want nil", err)
	}

	select {
	case snap := <-bDone:
		if err := <-bErr; err != nil {
			t.Fatalf("fresh acquisition err = %v, want nil", err)
		}
		if snap.Value != 2 {
			t.Fatalf("fresh value = %d, want 2 (its own acquisition)", snap.Value)
		}
		if !snap.Fresh {
			t.Fatal("fresh acquisition Fresh = false, want true")
		}
	case <-time.After(time.Second):
		t.Fatal("fresh acquisition did not complete")
	}
	if a.calls.Load() != 1 || b.calls.Load() != 1 {
		t.Fatalf("loader calls = (%d, %d), want (1, 1)", a.calls.Load(), b.calls.Load())
	}
}

func TestLoaderErrorPropagated(t *testing.T) {
	c := New[int]()
	g := newGate(0, errTest)

	initDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		initDone <- err
	}()
	<-g.started

	waiterDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		waiterDone <- err
	}()
	settle()

	g.releaseNow()
	if err := <-initDone; !errors.Is(err, errTest) {
		t.Fatalf("initiator err = %v, want errTest", err)
	}
	if err := <-waiterDone; !errors.Is(err, errTest) {
		t.Fatalf("waiter err = %v, want errTest", err)
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (no retry by the waiter)", g.calls.Load())
	}
}

func TestNoAutoRetry(t *testing.T) {
	c := New[int]()
	var calls atomic.Int32
	loader := func(context.Context) (int, error) {
		calls.Add(1)
		return 0, errTest
	}

	if _, err := c.Get(context.Background(), time.Hour, loader); !errors.Is(err, errTest) {
		t.Fatalf("err = %v, want errTest", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (no automatic replay)", calls.Load())
	}
}

func TestInvalidationDuringAcquisition(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)

	done := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		done <- err
	}()
	<-g.started

	c.Invalidate()
	g.releaseNow()

	if err := <-done; !errors.Is(err, ErrInvalidated) {
		t.Fatalf("err = %v, want ErrInvalidated", err)
	}
	if c.has {
		t.Fatal("cache still has a value after invalidation")
	}
}

func TestInvalidatedRejectedByAll(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)

	const waiters = 3
	initDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		initDone <- err
	}()
	<-g.started

	waiterDone := make([]chan error, waiters)
	for i := range waiterDone {
		waiterDone[i] = make(chan error, 1)
		go func(i int) {
			_, err := c.Get(context.Background(), time.Hour, g.load)
			waiterDone[i] <- err
		}(i)
	}
	settle()

	c.Invalidate()
	g.releaseNow()

	if err := <-initDone; !errors.Is(err, ErrInvalidated) {
		t.Fatalf("initiator err = %v, want ErrInvalidated", err)
	}
	for i := range waiterDone {
		if err := <-waiterDone[i]; !errors.Is(err, ErrInvalidated) {
			t.Fatalf("waiter %d err = %v, want ErrInvalidated", i, err)
		}
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (waiters must not start a new acquisition)", g.calls.Load())
	}
}

func TestSuccessAfterInvalidation(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	if _, err := c.Get(context.Background(), time.Hour, g.load); err != nil {
		t.Fatal(err)
	}
	c.Invalidate()

	snap, err := c.Get(context.Background(), 0, g.load)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if !snap.Fresh {
		t.Fatal("Fresh = false, want true")
	}
	if snap.Value != 42 {
		t.Fatalf("value = %d, want 42", snap.Value)
	}
	if g.calls.Load() != 2 {
		t.Fatalf("loader calls = %d, want 2", g.calls.Load())
	}
}

func TestWaitCancellation(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)

	initDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		initDone <- err
	}()
	<-g.started

	ctx, cancel := context.WithCancel(context.Background())
	waiterDone := make(chan error, 1)
	go func() {
		_, err := c.Get(ctx, time.Hour, g.load)
		waiterDone <- err
	}()
	cancel() // no settle: an already-cancelled context is rejected up front (E252)

	if err := <-waiterDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter err = %v, want context.Canceled", err)
	}

	g.releaseNow()
	if err := <-initDone; err != nil {
		t.Fatalf("initiator err = %v, want nil", err)
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (cancelled waiter starts nothing)", g.calls.Load())
	}
}

func TestLoaderCancellation(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := c.Get(ctx, time.Hour, g.load)
		done <- err
	}()
	<-g.started

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestSnapshotConsistency(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	acquired, err := c.Get(context.Background(), time.Hour, g.load)
	if err != nil {
		t.Fatal(err)
	}
	if acquired.Value != 42 || !acquired.Fresh || acquired.AcquiredAt.IsZero() {
		t.Fatalf("acquired = %+v, want value 42, Fresh true, non-zero time", acquired)
	}

	reused, err := c.Get(context.Background(), time.Hour, g.load)
	if err != nil {
		t.Fatal(err)
	}
	if reused.Value != 42 || reused.Fresh {
		t.Fatalf("reused = %+v, want value 42, Fresh false", reused)
	}
	if !reused.AcquiredAt.Equal(acquired.AcquiredAt) {
		t.Fatalf("reused AcquiredAt = %v, want %v (same snapshot)", reused.AcquiredAt, acquired.AcquiredAt)
	}
}

func TestExactlyOneFresh(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)

	const n = 5
	startGate := make(chan struct{})
	fresh := make([]bool, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-startGate
			snap, _ := c.Get(context.Background(), time.Hour, g.load)
			fresh[i] = snap.Fresh
		}(i)
	}
	close(startGate)
	<-g.started
	g.releaseNow()
	wg.Wait()

	count := 0
	for _, f := range fresh {
		if f {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("Fresh count = %d, want exactly 1", count)
	}
}

func TestIndependentInstances(t *testing.T) {
	a := New[int]()
	b := New[int]()
	ga := newGate(1, nil)
	gb := newGate(2, nil)
	ga.releaseNow()
	gb.releaseNow()

	sa, err := a.Get(context.Background(), time.Hour, ga.load)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := b.Get(context.Background(), time.Hour, gb.load)
	if err != nil {
		t.Fatal(err)
	}
	if sa.Value != 1 || sb.Value != 2 {
		t.Fatalf("values = (%d, %d), want (1, 2)", sa.Value, sb.Value)
	}

	a.Invalidate()
	if _, err := a.Get(context.Background(), time.Hour, ga.load); err != nil {
		t.Fatal(err)
	}
	if !b.has {
		t.Fatal("instance b was invalidated by instance a")
	}
	if _, err := b.Get(context.Background(), time.Hour, gb.load); err != nil {
		t.Fatal(err)
	}
	if gb.calls.Load() != 1 {
		t.Fatalf("b loader calls = %d, want 1 (b still a cache hit)", gb.calls.Load())
	}
}

// TestInvalidatedWaiterAfterPublication covers the generation-mismatch path for
// a waiter: a shared acquisition that succeeds and is published is invalidated
// before the waiter processes it. This is a white-box test — publication and
// invalidation are applied atomically under the cache mutex, so the waiter
// (which re-acquires the mutex to re-check the generation) observes the change
// deterministically.
func TestInvalidatedWaiterAfterPublication(t *testing.T) {
	c := New[int]()

	c.mu.Lock()
	l := &loadResult[int]{done: make(chan struct{})}
	l.gen = c.generation
	c.active = l
	c.mu.Unlock()

	waiterDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, func(context.Context) (int, error) {
			t.Error("waiter started its own loader after an invalidated publication")
			return 0, errors.New("unexpected loader")
		})
		waiterDone <- err
	}()
	settle()

	c.mu.Lock()
	l.val = 42
	l.acquiredAt = time.Now()
	c.value = 42
	c.has = true
	c.acquiredAt = l.acquiredAt
	c.active = nil
	close(l.done)
	c.generation++
	c.has = false
	var zero int
	c.value = zero
	c.mu.Unlock()

	if err := <-waiterDone; !errors.Is(err, ErrInvalidated) {
		t.Fatalf("waiter err = %v, want ErrInvalidated", err)
	}
}

// TestInvalidationPrecedesLoaderError covers E254: when an acquisition is
// invalidated while running, ErrInvalidated wins over an ordinary loader error,
// and both positive-maxAge and fresh waiters receive it.
func TestInvalidationPrecedesLoaderError(t *testing.T) {
	c := New[int]()
	g := newGate(0, errTest) // the loader returns an ordinary error when released

	initDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		initDone <- err
	}()
	<-g.started

	posDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		posDone <- err
	}()
	freshDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), 0, g.load)
		freshDone <- err
	}()
	settle()

	c.Invalidate()
	g.releaseNow()

	if err := <-initDone; !errors.Is(err, ErrInvalidated) {
		t.Fatalf("initiator err = %v, want ErrInvalidated (not the loader error)", err)
	}
	if err := <-posDone; !errors.Is(err, ErrInvalidated) {
		t.Fatalf("positive waiter err = %v, want ErrInvalidated", err)
	}
	if err := <-freshDone; !errors.Is(err, ErrInvalidated) {
		t.Fatalf("fresh waiter err = %v, want ErrInvalidated", err)
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (no additional loader)", g.calls.Load())
	}
}

// TestFreshWaiterReceivesLoaderError covers E255: a fresh (maxAge <= 0) waiter
// receives an ordinary shared loader error and does not start its own loader.
func TestFreshWaiterReceivesLoaderError(t *testing.T) {
	c := New[int]()
	g := newGate(0, errTest)

	initDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), time.Hour, g.load)
		initDone <- err
	}()
	<-g.started

	freshDone := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), 0, g.load)
		freshDone <- err
	}()
	settle()

	g.releaseNow()

	if err := <-initDone; !errors.Is(err, errTest) {
		t.Fatalf("initiator err = %v, want errTest", err)
	}
	if err := <-freshDone; !errors.Is(err, errTest) {
		t.Fatalf("fresh waiter err = %v, want errTest (no maxAge exception)", err)
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (fresh waiter must not start its own loader)", g.calls.Load())
	}
}

func TestCancelledContextDoesNotStartLoader(t *testing.T) {
	c := New[int]()
	var calls atomic.Int32
	loader := func(context.Context) (int, error) {
		calls.Add(1)
		return 42, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Get(ctx, time.Hour, loader); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("loader calls = %d, want 0 (cancelled context must not start a loader)", calls.Load())
	}
}

func TestCancelledContextDoesNotReturnCached(t *testing.T) {
	c := New[int]()
	g := newGate(42, nil)
	g.releaseNow()

	if _, err := c.Get(context.Background(), time.Hour, g.load); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Get(ctx, time.Hour, g.load); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if g.calls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1 (cancelled context must not re-acquire)", g.calls.Load())
	}
}

// TestGenerationContinuity covers E256: a consumer that validates a shared
// acquisition's generation and then waits behind a second loader must not cross
// into a later generation if the cache is invalidated before it resumes. It
// receives ErrInvalidated and never starts a loader of its own.
func TestGenerationContinuity(t *testing.T) {
	c := New[int]()

	// Arrange an active acquisition l at generation 0.
	c.mu.Lock()
	l := &loadResult[int]{done: make(chan struct{})}
	l.gen = c.generation
	c.active = l
	c.mu.Unlock()

	done := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), 0, func(context.Context) (int, error) {
			t.Error("consumer started a loader in a later generation")
			return 0, errors.New("unexpected loader")
		})
		done <- err
	}()
	settle() // the consumer blocks on l.done

	// Publish l's successful result and arrange a second active loader b, so the
	// consumer wakes, validates l's generation, falls through, and must wait for b
	// rather than start (or overwrite) a loader of its own.
	c.mu.Lock()
	l.val = 42
	l.acquiredAt = time.Now()
	c.value = 42
	c.has = true
	c.acquiredAt = l.acquiredAt
	c.active = nil
	close(l.done)
	b := &loadResult[int]{done: make(chan struct{})}
	b.gen = c.generation
	c.active = b
	c.mu.Unlock()

	settle() // the consumer falls through and waits on b

	// Invalidate the generation, then complete b (invalidated).
	c.Invalidate()
	c.mu.Lock()
	c.active = nil
	b.err = ErrInvalidated
	b.acquiredAt = time.Now()
	close(b.done)
	c.mu.Unlock()

	if err := <-done; !errors.Is(err, ErrInvalidated) {
		t.Fatalf("consumer err = %v, want ErrInvalidated", err)
	}
}
