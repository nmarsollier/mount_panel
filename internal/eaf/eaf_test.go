package eaf

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

const testBootID = 12345

// scriptedPort returns the given lines (LF-terminated) on Read, one per Write.
type scriptedPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	respCh  chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newScriptedPort(lines ...string) *scriptedPort {
	return &scriptedPort{lines: lines, respCh: make(chan struct{}, 1), closeCh: make(chan struct{})}
}

func (p *scriptedPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idx >= len(p.lines) {
		return 0, errors.New("no more responses")
	}
	n := copy(buf, p.lines[p.idx])
	p.idx++
	return n, nil
}

func (p *scriptedPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *scriptedPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

func (p *scriptedPort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}
func (p *scriptedPort) SetMode(*serial.Mode) error { return nil }
func (p *scriptedPort) Drain() error               { return nil }
func (p *scriptedPort) ResetInputBuffer() error    { return nil }
func (p *scriptedPort) ResetOutputBuffer() error   { return nil }
func (p *scriptedPort) SetDTR(bool) error          { return nil }
func (p *scriptedPort) SetRTS(bool) error          { return nil }
func (p *scriptedPort) SetReadTimeout(time.Duration) error {
	return nil
}
func (p *scriptedPort) Break(time.Duration) error { return nil }
func (p *scriptedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// delayedPort holds one response behind a release channel; Write signals when a
// request is sent, so a test can coordinate a late response deterministically.
type delayedPort struct {
	resp    string
	written chan struct{}
	release chan struct{}
	closeCh chan struct{}
	once    sync.Once

	mu    sync.Mutex
	bytes []byte
	onceW sync.Once
}

func newDelayedPort(resp string) *delayedPort {
	return &delayedPort{resp: resp, written: make(chan struct{}, 1), release: make(chan struct{}), closeCh: make(chan struct{})}
}

func (p *delayedPort) Read(buf []byte) (int, error) {
	select {
	case <-p.release:
		return copy(buf, p.resp), nil
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
}

func (p *delayedPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.bytes = append(p.bytes, b...)
	p.mu.Unlock()
	p.onceW.Do(func() { close(p.written) })
	return len(b), nil
}

func (p *delayedPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.bytes)
}

func (p *delayedPort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}
func (p *delayedPort) SetMode(*serial.Mode) error         { return nil }
func (p *delayedPort) Drain() error                       { return nil }
func (p *delayedPort) ResetInputBuffer() error            { return nil }
func (p *delayedPort) ResetOutputBuffer() error           { return nil }
func (p *delayedPort) SetDTR(bool) error                  { return nil }
func (p *delayedPort) SetRTS(bool) error                  { return nil }
func (p *delayedPort) SetReadTimeout(time.Duration) error { return nil }
func (p *delayedPort) Break(time.Duration) error          { return nil }
func (p *delayedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// hangPort serves the given lines, then blocks on Read forever (simulating a
// lost response) until Close unblocks it. It reproduces a true round-trip
// timeout, distinct from an immediate read error.
type hangPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	respCh  chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newHangPort(lines ...string) *hangPort {
	return &hangPort{lines: lines, respCh: make(chan struct{}, 1), closeCh: make(chan struct{})}
}

func (p *hangPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
	p.mu.Lock()
	if p.idx >= len(p.lines) {
		p.mu.Unlock()
		<-p.closeCh // hang until the deadline fires and Close unblocks us
		return 0, errors.New("port closed")
	}
	n := copy(buf, p.lines[p.idx])
	p.idx++
	p.mu.Unlock()
	return n, nil
}

func (p *hangPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *hangPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

func (p *hangPort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}
func (p *hangPort) SetMode(*serial.Mode) error { return nil }
func (p *hangPort) Drain() error               { return nil }
func (p *hangPort) ResetInputBuffer() error    { return nil }
func (p *hangPort) ResetOutputBuffer() error   { return nil }
func (p *hangPort) SetDTR(bool) error          { return nil }
func (p *hangPort) SetRTS(bool) error          { return nil }
func (p *hangPort) SetReadTimeout(time.Duration) error {
	return nil
}
func (p *hangPort) Break(time.Duration) error { return nil }
func (p *hangPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// gatedPort serves a list of lines in lockstep and closes `started` after the
// first write, so a test can deterministically observe that an operation is in
// progress before launching a concurrent one (no sleeps).
type gatedPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	respCh  chan struct{}
	closeCh chan struct{}
	once    sync.Once

	started chan struct{}
	onceS   sync.Once
}

func newGatedPort(lines ...string) *gatedPort {
	return &gatedPort{lines: lines, respCh: make(chan struct{}, 1), closeCh: make(chan struct{}), started: make(chan struct{})}
}

func (p *gatedPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idx >= len(p.lines) {
		return 0, errors.New("no more responses")
	}
	n := copy(buf, p.lines[p.idx])
	p.idx++
	return n, nil
}

func (p *gatedPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	p.onceS.Do(func() { close(p.started) })
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *gatedPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

func (p *gatedPort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}
func (p *gatedPort) SetMode(*serial.Mode) error { return nil }
func (p *gatedPort) Drain() error               { return nil }
func (p *gatedPort) ResetInputBuffer() error    { return nil }
func (p *gatedPort) ResetOutputBuffer() error   { return nil }
func (p *gatedPort) SetDTR(bool) error          { return nil }
func (p *gatedPort) SetRTS(bool) error          { return nil }
func (p *gatedPort) SetReadTimeout(time.Duration) error {
	return nil
}
func (p *gatedPort) Break(time.Duration) error { return nil }
func (p *gatedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// newTestEAF constructs a connected EAF model over a scripted port whose
// responses follow, with the nominal boot identity and firmware limits.
func newTestEAF(t *testing.T, responses ...string) (*EAF, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(responses...)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	return &EAF{
		conn: c, bootID: testBootID, bootIDSet: true,
		minCounter: 0, maxCounter: 200000,
		position: 100000, positionValid: true,
	}, p
}

// ── Movement (EAF-G02/G03/G05) ───────────────────────────────────────────────

func TestMoveByPositiveAndNegative(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n", // STATE: counter 100000
		"18,2,0\n",                           // MOVE(100): OK
	)
	if err := e.MoveBy(100); err != nil {
		t.Fatalf("MoveBy(+100): %v", err)
	}
	if got := p.sent(); got != "2,1\n18,2,100,100000\n" {
		t.Fatalf("MoveBy(+100) wire = %q", got)
	}

	// Negative displacement on a fresh session.
	e2, p2 := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n",
		"18,2,0\n",
	)
	if err := e2.MoveBy(-320); err != nil {
		t.Fatalf("MoveBy(-320): %v", err)
	}
	if got := p2.sent(); got != "2,1\n18,2,-320,100000\n" {
		t.Fatalf("MoveBy(-320) wire = %q", got)
	}
}

// TestMoveToPreservesAbsoluteDestination is the EAF-G03 regression: after a
// COUNTER_CHANGED rejection the absolute destination is preserved, so the delta
// is recomputed from the fresh counter (9500, not the stale 10000).
func TestMoveToPreservesAbsoluteDestination(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n", // STATE: counter 100000
		"18,2,31\n",                          // MOVE(10000,100000): COUNTER_CHANGED
		"2,3,0,12345,0,100500,1,1,1,1,0,0\n", // STATE: counter 100500
		"18,4,0\n",                           // MOVE(9500,100500): OK
	)
	if err := e.MoveTo(110000); err != nil {
		t.Fatalf("MoveTo: %v", err)
	}
	want := "2,1\n18,2,10000,100000\n2,3\n18,4,9500,100500\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire = %q, want %q", got, want)
	}
}

// TestMoveByPreservesRelativeDisplacement: after COUNTER_CHANGED the requested
// relative displacement is unchanged (still -320).
func TestMoveByPreservesRelativeDisplacement(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n", // STATE: counter 100000
		"18,2,31\n",                          // MOVE(-320,100000): COUNTER_CHANGED
		"2,3,0,12345,0,100500,1,1,1,1,0,0\n", // STATE: counter 100500
		"18,4,0\n",                           // MOVE(-320,100500): OK
	)
	if err := e.MoveBy(-320); err != nil {
		t.Fatalf("MoveBy: %v", err)
	}
	want := "2,1\n18,2,-320,100000\n2,3\n18,4,-320,100500\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire = %q, want %q", got, want)
	}
}

// TestMoveToCounterChangedExhausted: three COUNTER_CHANGED rejections exhaust the
// bounded retry and surface ErrCounterChanged (mapped to 1025 by Alpaca).
func TestMoveToCounterChangedExhausted(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n",
		"18,2,31\n",
		"2,3,0,12345,0,100100,1,1,1,1,0,0\n",
		"18,4,31\n",
		"2,5,0,12345,0,100200,1,1,1,1,0,0\n",
		"18,6,31\n",
	)
	if err := e.MoveTo(110000); !errors.Is(err, ErrCounterChanged) {
		t.Fatalf("want ErrCounterChanged, got %v", err)
	}
	if got := p.sent(); got != "2,1\n18,2,10000,100000\n2,3\n18,4,9900,100100\n2,5\n18,6,9800,100200\n" {
		t.Fatalf("wire = %q", got)
	}
}

func TestMoveToOutOfRange(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	if err := e.MoveTo(200001); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("MoveTo beyond max: want ErrPositionRange, got %v", err)
	}

	e2, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	if err := e2.MoveTo(-1); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("MoveTo negative: want ErrPositionRange, got %v", err)
	}
}

func TestMoveNoReference(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,0,1,1,1,0,0\n") // counter_valid=0
	if err := e.MoveBy(100); !errors.Is(err, ErrNoReference) {
		t.Fatalf("want ErrNoReference, got %v", err)
	}
}

func TestMoveOverflowDelta(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	// |delta| > UINT32_MAX is rejected locally (EAF spec §5.3).
	if err := e.MoveBy(5000000000); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("delta > UINT32_MAX: want ErrPositionRange, got %v", err)
	}
}

// TestMoveDoesNotUpdatePosition (EAF-G02): a MOVE acceptance does not change the
// reported physical position — it still reflects the last firmware STATE.
func TestMoveDoesNotUpdatePosition(t *testing.T) {
	e, _ := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n", // STATE: counter 100000
		"18,2,0\n",                           // MOVE: OK (no position payload)
	)
	if err := e.MoveBy(100); err != nil {
		t.Fatalf("move: %v", err)
	}
	pos, err := e.Position()
	if err != nil || pos != 100000 {
		t.Fatalf("position after move = %d, %v; want 100000 (no optimistic update)", pos, err)
	}
}

// TestNoRetransmitOnAmbiguousMove (EAF-G12): a MOVE is transmitted exactly once,
// then its response is lost (timeout). The outcome is ambiguous, so the model
// must not retransmit. The test proves the MOVE itself was sent, not merely that
// the preceding STATE acquisition failed.
func TestNoRetransmitOnAmbiguousMove(t *testing.T) {
	p := newHangPort("2,1,0,12345,0,100000,1,1,1,1,0,0\n") // STATE succeeds; MOVE hangs
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", 20*time.Millisecond)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 100000, positionValid: true}

	if err := e.MoveBy(100); err == nil {
		t.Fatal("expected a timeout error")
	}
	// STATE + MOVE transmitted exactly once; the lost MOVE response is never
	// followed by a retransmission.
	if got := p.sent(); got != "2,1\n18,2,100,100000\n" {
		t.Fatalf("wire = %q; want STATE+MOVE once, no retransmit", got)
	}
}

// ── Session lifecycle (EAF-G06/G07) ──────────────────────────────────────────

func TestInitSession(t *testing.T) {
	p := newScriptedPort(
		"1,1,0,EAF,63,16,1000,100000,100000,0,200000\n", // CAPABILITIES (id 1)
		"2,2,0,0,0,100000,1,1,1,1,0,0\n",                // STATE (id 2, boot_id 0)
	)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{}
	if err := e.initSession(c); err != nil {
		t.Fatalf("init: %v", err)
	}
	if e.conn != c || e.bootID != 0 || !e.bootIDSet {
		t.Fatalf("session not published: conn=%p boot=%d set=%v", e.conn, e.bootID, e.bootIDSet)
	}
	if e.minCounter != 0 || e.maxCounter != 200000 {
		t.Fatalf("limits not cached: %d %d", e.minCounter, e.maxCounter)
	}
	if e.position != 100000 || !e.positionValid {
		t.Fatalf("position not seeded from STATE: %d valid=%v", e.position, e.positionValid)
	}
}

func TestInitSessionCapabilitiesFailure(t *testing.T) {
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort("1,1,1\n"), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{}
	if err := e.initSession(c); err == nil {
		t.Fatal("want error on capabilities failure")
	}
	if e.conn != nil {
		t.Fatal("session published despite capabilities failure")
	}
}

func TestInitSessionStateFailure(t *testing.T) {
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(
		"1,1,0,EAF,63,16,1000,100000,100000,0,200000\n", "2,2,1\n",
	), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{}
	if err := e.initSession(c); err == nil {
		t.Fatal("want error on STATE failure")
	}
	if e.conn != nil {
		t.Fatal("session published despite STATE failure")
	}
}

func TestInitSessionBootIDMismatch(t *testing.T) {
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(
		"1,1,0,EAF,63,16,1000,100000,100000,0,200000\n",
		"2,2,0,999,0,100000,1,1,1,1,0,0\n", // boot_id 999 ≠ caps 0
	), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{}
	if err := e.initSession(c); err == nil {
		t.Fatal("want error on boot_id mismatch")
	}
	if e.conn != nil {
		t.Fatal("session published despite boot_id mismatch")
	}
}

// TestFetchStateDetectsRestart: a changed boot_id invalidates the session and
// clears the cached limits and position.
func TestFetchStateDetectsRestart(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,99999,0,100000,1,1,1,1,0,0\n")
	if _, err := e.fetchState(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("want ErrNotConnected on restart, got %v", err)
	}
	if e.IsConnected() {
		t.Fatal("eaf still connected after a boot_id change")
	}
	if e.MaxStep() != 0 || e.MaxIncrement() != 0 {
		t.Fatalf("limits not cleared on restart: %d %d", e.MaxStep(), e.MaxIncrement())
	}
	if e.PositionValid() {
		t.Fatal("position still valid after restart")
	}
}

// TestHandshakeRequiredInvalidates: HANDSHAKE_REQUIRED invalidates the session.
func TestHandshakeRequiredInvalidates(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,2\n")
	_, err := e.fetchState()
	var pe *eafproto.Error
	if !errors.As(err, &pe) || pe.Code != eafproto.ResultHandshakeRequired {
		t.Fatalf("want HANDSHAKE_REQUIRED, got %v", err)
	}
	if e.IsConnected() {
		t.Fatal("eaf still connected after HANDSHAKE_REQUIRED")
	}
}

// TestObsoleteClientDisconnectDoesNotModifySession (EAF-G07): disconnecting an
// obsolete client must not clear the current session (position, limits, identity).
func TestObsoleteClientDisconnectDoesNotModifySession(t *testing.T) {
	cA := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	cB := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	e := &EAF{conn: cB, bootID: 999, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 150000, positionValid: true}
	e.disconnect(cA) // obsolete client
	if e.conn != cB {
		t.Fatal("disconnecting an obsolete client cleared the current session")
	}
	if e.MaxStep() != 200000 || e.position != 150000 || !e.positionValid {
		t.Fatalf("obsolete disconnect cleared current state: max=%d pos=%d valid=%v",
			e.MaxStep(), e.position, e.positionValid)
	}
}

// TestStaleSnapshotRejected (EAF-G07): a late success from an obsolete client is
// not published as current after a replacement session is installed.
func TestStaleSnapshotRejected(t *testing.T) {
	pA := newDelayedPort("2,1,0,12345,0,150000,1,1,1,1,0,0\n")
	cA := &eafproto.Client{CSVClient: proto.NewCSVClient(pA, "fake", time.Second)}
	cB := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	e := &EAF{conn: cA, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 100000, positionValid: true}

	errCh := make(chan error, 1)
	go func() {
		_, err := e.fetchState()
		errCh <- err
	}()
	<-pA.written // STATE request written; read is in flight

	// Install a replacement session.
	e.mu.Lock()
	e.conn = cB
	e.position = 200000
	e.mu.Unlock()

	close(pA.release) // release the stale response

	select {
	case err := <-errCh:
		if !errors.Is(err, ErrNotConnected) {
			t.Fatalf("stale snapshot accepted: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read did not return after the stale response")
	}
	if e.conn != cB || e.position != 200000 {
		t.Fatal("replacement session was modified by the obsolete client")
	}
}

// ── Concurrency (EAF-G04) ────────────────────────────────────────────────────

// TestConcurrentMoveBlocksQueuedMove (EAF-G12): a restart detected by the
// in-flight move invalidates the session, and the queued move returns
// ErrNotConnected without transmitting. The `queued` signal plus the wire
// assertion while the first move holds opMu establish that the second operation
// is already queued — not merely launched after the first completes.
func TestConcurrentMoveBlocksQueuedMove(t *testing.T) {
	p := newDelayedPort("2,1,0,99999,0,100000,1,1,1,1,0,0\n") // boot_id 99999 ≠ 12345
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 100000, positionValid: true}

	first := make(chan error, 1)
	go func() { first <- e.MoveBy(100) }()
	<-p.written // first move's STATE written; it holds opMu, blocked on the read

	queued := make(chan struct{})
	second := make(chan error, 1)
	go func() {
		close(queued) // signal that the second move is about to run
		second <- e.MoveBy(-50)
	}()
	<-queued
	// The first move still holds opMu (the delayed STATE is unreleased), so the
	// second move is queued and must not have transmitted.
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("queued move transmitted before the first completed: %q", got)
	}

	close(p.release) // release the STATE with the changed boot_id

	if err := <-first; !errors.Is(err, ErrNotConnected) {
		t.Fatalf("first move: want ErrNotConnected, got %v", err)
	}
	if err := <-second; !errors.Is(err, ErrNotConnected) {
		t.Fatalf("queued move: want ErrNotConnected, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("queued move transmitted after invalidation: %q", got)
	}
}

// ── Status / Health / limits (EAF-G08, D2, EAF-G05) ──────────────────────────

func TestStatusHealthMapping(t *testing.T) {
	cases := []struct{ fault, want string }{
		{"0", "ok"},
		{"1", "power"},
		{"2", "fault"},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,"+tc.fault+",0\n")
			st := e.Status()
			if !st.Detected {
				t.Fatal("not detected")
			}
			if st.Health != tc.want {
				t.Fatalf("health = %q, want %q", st.Health, tc.want)
			}
			if st.BootID != "00003039" { // 12345 = 0x3039
				t.Fatalf("BootID = %q, want 00003039", st.BootID)
			}
		})
	}
}

func TestStatusFocuserView(t *testing.T) {
	// state=1 (busy) → IsMoving; op_status=2 (completed).
	e, _ := newTestEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,2\n")
	st := e.Status()
	if !st.Focuser.IsMoving || st.Focuser.CounterSteps != 100000 ||
		!st.Focuser.CounterValid || st.Focuser.OpStatus != "completed" ||
		!st.Focuser.DriverOK || !st.Focuser.Enabled {
		t.Fatalf("bad focuser view: %+v", st.Focuser)
	}
}

func TestMaxStepMaxIncrementDerived(t *testing.T) {
	e, _ := newTestEAF(t) // minCounter 0, maxCounter 200000
	if e.MaxStep() != 200000 {
		t.Fatalf("MaxStep = %d, want 200000", e.MaxStep())
	}
	if e.MaxIncrement() != 200000 {
		t.Fatalf("MaxIncrement = %d, want 200000", e.MaxIncrement())
	}
}

func TestIsMovingLiveRead(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,1\n") // state=busy
	moving, err := e.IsMoving()
	if err != nil || !moving {
		t.Fatalf("IsMoving = %v, %v; want true", moving, err)
	}
}

func TestStatusDisconnected(t *testing.T) {
	e := &EAF{}
	st := e.Status()
	if st.Detected || st.Health != "unknown" {
		t.Fatalf("disconnected status = %+v", st)
	}
	if _, err := e.Position(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Position disconnected: want ErrNotConnected, got %v", err)
	}
}

// TestStepSizeUnavailable documents that StepSize remains not-implemented.
func TestStepSizeUnavailable(t *testing.T) {
	e := &EAF{}
	if _, err := e.StepSize(); !errors.Is(err, errStepSizeUnknown) {
		t.Fatalf("want errStepSizeUnknown, got %v", err)
	}
}

// ── EAF-G06-B — MOVE/STOP/ENABLE session invalidation ─────────────────────────

func TestMoveHandshakeRequiredInvalidates(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n", // STATE OK
		"18,2,2\n",                           // MOVE → HANDSHAKE_REQUIRED
	)
	err := e.MoveBy(100)
	var pe *eafproto.Error
	if !errors.As(err, &pe) || pe.Code != eafproto.ResultHandshakeRequired {
		t.Fatalf("want HANDSHAKE_REQUIRED, got %v", err)
	}
	if e.IsConnected() {
		t.Fatal("eaf still connected after MOVE HANDSHAKE_REQUIRED")
	}
	if got := p.sent(); got != "2,1\n18,2,100,100000\n" {
		t.Fatalf("wire = %q", got)
	}
}

func TestStopHandshakeRequiredInvalidates(t *testing.T) {
	e, _ := newTestEAF(t, "10,1,2\n") // STOP → HANDSHAKE_REQUIRED
	err := e.Stop()
	var pe *eafproto.Error
	if !errors.As(err, &pe) || pe.Code != eafproto.ResultHandshakeRequired {
		t.Fatalf("want HANDSHAKE_REQUIRED, got %v", err)
	}
	if e.IsConnected() {
		t.Fatal("eaf still connected after STOP HANDSHAKE_REQUIRED")
	}
}

func TestEnableHandshakeRequiredInvalidates(t *testing.T) {
	e, _ := newTestEAF(t, "21,1,2\n") // ENABLE → HANDSHAKE_REQUIRED
	err := e.SetEnabled(true)
	var pe *eafproto.Error
	if !errors.As(err, &pe) || pe.Code != eafproto.ResultHandshakeRequired {
		t.Fatalf("want HANDSHAKE_REQUIRED, got %v", err)
	}
	if e.IsConnected() {
		t.Fatal("eaf still connected after ENABLE HANDSHAKE_REQUIRED")
	}
}

// ── EAF-G09-B — overflow-safe arithmetic ──────────────────────────────────────

func TestMoveToSubtractionOverflow(t *testing.T) {
	// counter = INT64_MIN, position = 5 → delta = 5 − INT64_MIN overflows int64.
	e, p := newTestEAF(t, "2,1,0,12345,0,-9223372036854775808,1,1,1,1,0,0\n")
	if err := e.MoveTo(5); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("want ErrPositionRange, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("invalid subtraction transmitted a MOVE: %q", got)
	}
}

func TestMoveByAdditionOverflow(t *testing.T) {
	// counter = INT64_MAX, delta = 1 → counter + delta overflows int64.
	e, p := newTestEAF(t, "2,1,0,12345,0,9223372036854775807,1,1,1,1,0,0\n")
	if err := e.MoveBy(1); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("want ErrPositionRange, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("invalid addition transmitted a MOVE: %q", got)
	}
}

func TestMoveToAbsoluteTargetOutOfRange(t *testing.T) {
	// An absolute target beyond the session limits is rejected locally (no MOVE).
	e, p := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	if err := e.MoveTo(200001); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("want ErrPositionRange, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("out-of-range absolute target transmitted a MOVE: %q", got)
	}
}

func TestZeroDisplacementNoOp(t *testing.T) {
	// MoveBy(0) and MoveTo(current counter) are valid no-ops: no MOVE is sent.
	e, p := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	if err := e.MoveBy(0); err != nil {
		t.Fatalf("MoveBy(0): %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("MoveBy(0) transmitted: %q", got)
	}

	e2, p2 := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	if err := e2.MoveTo(100000); err != nil {
		t.Fatalf("MoveTo(same counter): %v", err)
	}
	if got := p2.sent(); got != "2,1\n" {
		t.Fatalf("MoveTo(same counter) transmitted: %q", got)
	}
}

// ── EAF-G04-B — STOP queues behind the bounded reconciliation ─────────────────

func TestStopQueuesBehindReconciliation(t *testing.T) {
	p := newGatedPort(
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n",
		"18,2,31\n",
		"2,3,0,12345,0,100100,1,1,1,1,0,0\n",
		"18,4,31\n",
		"2,5,0,12345,0,100200,1,1,1,1,0,0\n",
		"18,6,31\n",
		"10,7,0\n", // STOP, after the bounded move loop releases opMu
	)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 100000, positionValid: true}

	// Deterministic ordering: start the move, wait until it has written its first
	// request (holding opMu), then request STOP — which must queue behind it.
	moveDone := make(chan error, 1)
	go func() { moveDone <- e.MoveBy(100) }()
	<-p.started // first move request written; moveWith holds opMu

	stopDone := make(chan error, 1)
	go func() { stopDone <- e.Stop() }()

	if err := <-moveDone; !errors.Is(err, ErrCounterChanged) {
		t.Fatalf("move: want ErrCounterChanged, got %v", err)
	}
	if err := <-stopDone; err != nil {
		t.Fatalf("stop: %v", err)
	}
	want := "2,1\n18,2,100,100000\n2,3\n18,4,100,100100\n2,5\n18,6,100,100200\n10,7\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire = %q, want %q", got, want)
	}
}

// ── EAF-G08-B — terminal transport closure ────────────────────────────────────

func TestTerminalTransportClosureInvalidates(t *testing.T) {
	// A lost STATE response (timeout) terminally closes the transport; the
	// session is invalidated synchronously, not left to the async watch.
	p := newHangPort()
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", 20*time.Millisecond)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 100000, positionValid: true}

	if _, err := e.fetchState(); err == nil {
		t.Fatal("expected a timeout error")
	}
	if e.IsConnected() {
		t.Fatal("session still connected after terminal transport closure")
	}
	if e.Status().Detected {
		t.Fatal("terminal closure still publishes a detected snapshot")
	}
	if _, err := e.Position(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Position after terminal closure: want ErrNotConnected, got %v", err)
	}
}

func TestExplicitDisconnectDuringBlockedOperation(t *testing.T) {
	p := newDelayedPort("2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 100000, positionValid: true}

	done := make(chan error, 1)
	go func() { _, err := e.fetchState(); done <- err }()
	<-p.written // STATE written; read is in flight (blocked on release)

	e.Disconnect() // explicit disconnect must interrupt the blocked read

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error after explicit disconnect")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked read did not return after explicit disconnect")
	}
	if e.IsConnected() {
		t.Fatal("still connected after disconnect")
	}
}

// ── EAF-G12 — session recovery ────────────────────────────────────────────────

func TestSessionRecoveryRequiresFreshInit(t *testing.T) {
	old := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { old.Close() })
	e := &EAF{conn: old, bootID: 111, bootIDSet: true, minCounter: 0, maxCounter: 100, position: 50, positionValid: true}

	// Detach the old session — limits and position are cleared. bootID/bootIDSet
	// intentionally persist (restart detection re-reads them on the next
	// initSession), matching the fan/amb models.
	e.disconnect(old)
	if e.IsConnected() || e.MaxStep() != 0 || e.PositionValid() {
		t.Fatal("stale session state not cleared on detach")
	}

	// A fresh client initializes a completely new session. The raw test client
	// performs no handshake (Identity().BootID == 0), so the STATE boot_id is 0.
	p := newScriptedPort(
		"1,1,0,EAF,63,16,1000,100000,100000,0,200000\n",
		"2,2,0,0,0,100000,1,1,1,1,0,0\n",
	)
	fresh := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { fresh.Close() })
	if err := e.initSession(fresh); err != nil {
		t.Fatalf("fresh init: %v", err)
	}
	if e.bootID != 0 || e.MaxStep() != 200000 || e.MaxIncrement() != 200000 {
		t.Fatalf("fresh session reused stale identity/limits: boot=%d max=%d inc=%d",
			e.bootID, e.MaxStep(), e.MaxIncrement())
	}
	if e.position != 100000 || !e.positionValid {
		t.Fatalf("fresh session position not re-seeded from STATE: %d valid=%v", e.position, e.positionValid)
	}
}

// ── EAF-G05-C — complete external representation validation ───────────────────

func TestLimitsRepresentable(t *testing.T) {
	cases := []struct {
		name          string
		min, max      int64
		representable bool
	}{
		{"nominal", 0, 200000, true},
		{"zero range", 100, 100, true},
		{"negative min", -1, 100, false},
		{"negative max", -3000000000, -2999999900, false},
		{"max above int32", 0, 5000000000, false},
		{"max at int32", 0, math.MaxInt32, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := limitsRepresentable(tc.min, tc.max); got != tc.representable {
				t.Fatalf("limitsRepresentable(%d, %d) = %v, want %v", tc.min, tc.max, got, tc.representable)
			}
		})
	}
}

// TestInitSessionIncompatibleLimits proves incompatible capabilities (a negative
// minimum counter, valid int64 wire data but incompatible with the non-negative
// external Alpaca position) cannot establish an operational session.
func TestInitSessionIncompatibleLimits(t *testing.T) {
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(
		"1,1,0,EAF,63,16,1000,100000,100000,-3000000000,-2999999900\n",
		"2,2,0,0,0,100000,1,1,1,1,0,0\n",
	), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{}
	if err := e.initSession(c); err == nil {
		t.Fatal("want error on incompatible limits")
	}
	if e.conn != nil {
		t.Fatal("session published despite incompatible limits")
	}
}

// ── EAF-G08-C — known terminal closure at publication boundaries ──────────────

// TestDeadTransportNotOperational proves a terminally-closed transport is never
// exposed as operational, even in the window before the asynchronous watcher
// detaches it (EAF-G08-C).
func TestDeadTransportNotOperational(t *testing.T) {
	p := newScriptedPort("2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, position: 100000, positionValid: true}

	// A successful STATE read establishes the position cache.
	if _, err := e.fetchState(); err != nil {
		t.Fatalf("fetchState: %v", err)
	}

	// Terminally close the transport without detaching the client (the window
	// before watch() runs).
	c.Close()

	if e.IsConnected() {
		t.Fatal("dead transport still reports connected")
	}
	if _, err := e.Position(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Position on dead transport: want ErrNotConnected, got %v", err)
	}
	if e.PositionValid() {
		t.Fatal("dead transport still reports a valid position")
	}
}
