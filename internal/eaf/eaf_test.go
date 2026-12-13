package eaf

import (
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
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
// responses follow, with the nominal boot identity and firmware limits. The
// STATE cache starts empty; a connected read populates it lazily from STATE.
func newTestEAF(t *testing.T, responses ...string) (*EAF, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(responses...)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	return &EAF{
		conn:       c,
		bootID:     testBootID,
		bootIDSet:  true,
		minCounter: 0,
		maxCounter: 200000,
		stateCache: statecache.New[*eafproto.StateResponse](),
	}, p
}

// stateReads counts the STATE commands (lines starting "2,") written to the port.
func stateReads(p *scriptedPort) int {
	n := 0
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, "2,") {
			n++
		}
	}
	return n
}

// ── Movement (EAF-G02/G03/G05) ───────────────────────────────────────────────

func TestMoveByPositiveAndNegative(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE: counter 100000
		"18,2,0\n", // MOVE(100): OK
	)
	if err := e.MoveBy(100); err != nil {
		t.Fatalf("MoveBy(+100): %v", err)
	}
	if got := p.sent(); got != "2,1\n18,2,100,100000\n" {
		t.Fatalf("MoveBy(+100) wire = %q", got)
	}

	// Negative displacement on a fresh session.
	e2, p2 := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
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
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE: counter 100000
		"18,2,31\n", // MOVE(10000,100000): COUNTER_CHANGED
		"2,3,0,12345,0,100500,1,1,1,1,0,0,0,0.00,0\n", // STATE: counter 100500
		"18,4,0\n", // MOVE(9500,100500): OK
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
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE: counter 100000
		"18,2,31\n", // MOVE(-320,100000): COUNTER_CHANGED
		"2,3,0,12345,0,100500,1,1,1,1,0,0,0,0.00,0\n", // STATE: counter 100500
		"18,4,0\n", // MOVE(-320,100500): OK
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
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
		"18,2,31\n",
		"2,3,0,12345,0,100100,1,1,1,1,0,0,0,0.00,0\n",
		"18,4,31\n",
		"2,5,0,12345,0,100200,1,1,1,1,0,0,0,0.00,0\n",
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
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	if err := e.MoveTo(200001); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("MoveTo beyond max: want ErrPositionRange, got %v", err)
	}

	e2, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	if err := e2.MoveTo(-1); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("MoveTo negative: want ErrPositionRange, got %v", err)
	}
}

func TestMoveNoReference(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,0,1,1,1,0,0,0,0.00,0\n") // counter_valid=0
	if err := e.MoveBy(100); !errors.Is(err, ErrNoReference) {
		t.Fatalf("want ErrNoReference, got %v", err)
	}
}

func TestMoveOverflowDelta(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	// |delta| > UINT32_MAX is rejected locally (EAF spec §5.3).
	if err := e.MoveBy(5000000000); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("delta > UINT32_MAX: want ErrPositionRange, got %v", err)
	}
}

// TestMoveDoesNotUpdatePosition (EAF-G02): a MOVE acceptance does not change the
// reported physical position — it still reflects the last firmware STATE. The
// MOVE invalidates the STATE cache, so the post-move Position re-reads STATE
// rather than reusing an optimistic position.
func TestMoveDoesNotUpdatePosition(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE: counter 100000
		"18,2,0\n", // MOVE: OK (no position payload)
		"2,3,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE after MOVE: counter still 100000
	)
	if err := e.MoveBy(100); err != nil {
		t.Fatalf("move: %v", err)
	}
	pos, err := e.Position()
	if err != nil || pos != 100000 {
		t.Fatalf("position after move = %d, %v; want 100000 (no optimistic update)", pos, err)
	}
	if got := p.sent(); got != "2,1\n18,2,100,100000\n2,3\n" {
		t.Fatalf("wire = %q (MOVE must invalidate the cache, so Position re-reads STATE)", got)
	}
}

// TestNoRetransmitOnAmbiguousMove (EAF-G12): a MOVE is transmitted exactly once,
// then its response is lost (timeout). The outcome is ambiguous, so the model
// must not retransmit. The test proves the MOVE itself was sent, not merely that
// the preceding STATE acquisition failed.
func TestNoRetransmitOnAmbiguousMove(t *testing.T) {
	p := newHangPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n") // STATE succeeds; MOVE hangs
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", 20*time.Millisecond)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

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
		"1,1,0,EAF,575,16,1000,100000,100000,0,200000\n", // CAPABILITIES (id 1)
		"2,2,0,0,0,100000,1,1,1,1,0,0,0,0.00,0\n",        // STATE (id 2, boot_id 0)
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
		"1,1,0,EAF,575,16,1000,100000,100000,0,200000\n", "2,2,1\n",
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
		"1,1,0,EAF,575,16,1000,100000,100000,0,200000\n",
		"2,2,0,999,0,100000,1,1,1,1,0,0,0,0.00,0\n", // boot_id 999 ≠ caps 0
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

// TestRestartDetectedOnRead: a changed boot_id invalidates the session and
// clears the cached limits; the read surfaces as ErrNotConnected (the session
// loss invalidates the in-flight acquisition, which the shared cache translates
// to the device-level not-connected).
func TestRestartDetectedOnRead(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,99999,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	if _, err := e.Position(); !errors.Is(err, ErrNotConnected) {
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

// TestHandshakeRequiredInvalidates: HANDSHAKE_REQUIRED invalidates the session,
// surfaced through the read path as ErrNotConnected.
func TestHandshakeRequiredInvalidates(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,2\n")
	if _, err := e.Position(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("want ErrNotConnected on HANDSHAKE_REQUIRED, got %v", err)
	}
	if e.IsConnected() {
		t.Fatal("eaf still connected after HANDSHAKE_REQUIRED")
	}
}

// TestObsoleteClientDisconnectDoesNotModifySession (EAF-G07): disconnecting an
// obsolete client must not clear the current session (limits, identity).
func TestObsoleteClientDisconnectDoesNotModifySession(t *testing.T) {
	cA := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	cB := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	e := &EAF{conn: cB, bootID: 999, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}
	e.disconnect(cA) // obsolete client
	if e.conn != cB {
		t.Fatal("disconnecting an obsolete client cleared the current session")
	}
	if e.MaxStep() != 200000 {
		t.Fatalf("obsolete disconnect cleared current limits: max=%d", e.MaxStep())
	}
}

// TestStaleSnapshotRejected (EAF-G07): a late success from an obsolete client is
// not published as current after a replacement session is installed.
func TestStaleSnapshotRejected(t *testing.T) {
	pA := newDelayedPort("2,1,0,12345,0,150000,1,1,1,1,0,0,0,0.00,0\n")
	cA := &eafproto.Client{CSVClient: proto.NewCSVClient(pA, "fake", time.Second)}
	cB := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	e := &EAF{conn: cA, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	errCh := make(chan error, 1)
	go func() {
		_, err := e.Position()
		errCh <- err
	}()
	<-pA.written // STATE request written; read is in flight

	// Install a replacement session.
	e.mu.Lock()
	e.conn = cB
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
	if e.conn != cB {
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
	p := newDelayedPort("2,1,0,99999,0,100000,1,1,1,1,0,0,0,0.00,0\n") // boot_id 99999 ≠ 12345
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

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
			e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,"+tc.fault+",0,0,0.00,0\n")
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
	// state=1 (busy) → State "busy" and IsMoving; op_status=2 (completed).
	e, _ := newTestEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,2,0,0.00,0\n")
	st := e.Status()
	if st.Focuser.State != "busy" || !st.Focuser.IsMoving || st.Focuser.CounterSteps != 100000 ||
		!st.Focuser.CounterValid || st.Focuser.OpStatus != "completed" ||
		!st.Focuser.DriverOK || !st.Focuser.Enabled {
		t.Fatalf("bad focuser view: %+v", st.Focuser)
	}
}

// TestStatusPropagatesAuthoritativeState verifies the firmware motor state is
// carried through FocuserView for each of the four wire enum values (R01), so the
// frontend can consume it rather than reconstructing readiness from the flags.
func TestStatusPropagatesAuthoritativeState(t *testing.T) {
	cases := []struct{ line, want string }{
		{"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", "ready"},
		{"2,1,0,12345,1,100000,1,1,1,1,0,0,0,0.00,0\n", "busy"},
		{"2,1,0,12345,2,100000,0,0,1,1,0,0,0,0.00,0\n", "disabled"},
		{"2,1,0,12345,3,100000,0,1,0,1,1,0,0,0.00,0\n", "error"},
	}
	for _, tc := range cases {
		e, _ := newTestEAF(t, tc.line)
		if st := e.Status(); st.Focuser.State != tc.want {
			t.Fatalf("State = %q, want %q (line %q)", st.Focuser.State, tc.want, tc.line)
		}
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
	e, _ := newTestEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,1,0,0.00,0\n") // state=busy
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
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE OK
		"18,2,2\n", // MOVE → HANDSHAKE_REQUIRED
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
	e, p := newTestEAF(t, "2,1,0,12345,0,-9223372036854775808,1,1,1,1,0,0,0,0.00,0\n")
	if err := e.MoveTo(5); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("want ErrPositionRange, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("invalid subtraction transmitted a MOVE: %q", got)
	}
}

func TestMoveByAdditionOverflow(t *testing.T) {
	// counter = INT64_MAX, delta = 1 → counter + delta overflows int64.
	e, p := newTestEAF(t, "2,1,0,12345,0,9223372036854775807,1,1,1,1,0,0,0,0.00,0\n")
	if err := e.MoveBy(1); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("want ErrPositionRange, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("invalid addition transmitted a MOVE: %q", got)
	}
}

func TestMoveToAbsoluteTargetOutOfRange(t *testing.T) {
	// An absolute target beyond the session limits is rejected locally (no MOVE).
	e, p := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	if err := e.MoveTo(200001); !errors.Is(err, ErrPositionRange) {
		t.Fatalf("want ErrPositionRange, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("out-of-range absolute target transmitted a MOVE: %q", got)
	}
}

func TestZeroDisplacementNoOp(t *testing.T) {
	// MoveBy(0) and MoveTo(current counter) are valid no-ops: no MOVE is sent.
	e, p := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	if err := e.MoveBy(0); err != nil {
		t.Fatalf("MoveBy(0): %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("MoveBy(0) transmitted: %q", got)
	}

	e2, p2 := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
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
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
		"18,2,31\n",
		"2,3,0,12345,0,100100,1,1,1,1,0,0,0,0.00,0\n",
		"18,4,31\n",
		"2,5,0,12345,0,100200,1,1,1,1,0,0,0,0.00,0\n",
		"18,6,31\n",
		"10,7,0\n", // STOP, after the bounded move loop releases opMu
	)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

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
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	if _, err := e.Position(); err == nil {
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
	p := newDelayedPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	done := make(chan error, 1)
	go func() { _, err := e.Position(); done <- err }()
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
	e := &EAF{conn: old, bootID: 111, bootIDSet: true, minCounter: 0, maxCounter: 100, stateCache: statecache.New[*eafproto.StateResponse]()}

	// Detach the old session — limits are cleared. bootID/bootIDSet intentionally
	// persist (restart detection re-reads them on the next initSession), matching
	// the fan/amb models.
	e.disconnect(old)
	if e.IsConnected() || e.MaxStep() != 0 || e.PositionValid() {
		t.Fatal("stale session state not cleared on detach")
	}

	// A fresh client initializes a completely new session. The raw test client
	// performs no handshake (Identity().BootID == 0), so the STATE boot_id is 0.
	p := newScriptedPort(
		"1,1,0,EAF,575,16,1000,100000,100000,0,200000\n",
		"2,2,0,0,0,100000,1,1,1,1,0,0,0,0.00,0\n",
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
		"1,1,0,EAF,575,16,1000,100000,100000,-3000000000,-2999999900\n",
		"2,2,0,0,0,100000,1,1,1,1,0,0,0,0.00,0\n",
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
	p := newScriptedPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	// A successful STATE read establishes the position snapshot.
	if _, err := e.Position(); err != nil {
		t.Fatalf("Position: %v", err)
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

// ── PERF01 — shared STATE cache regression tests ─────────────────────────────

// TestSharedPositionIsMovingSnapshot verifies Position and IsMoving share one
// STATE acquisition within the 100 ms Alpaca window.
func TestSharedPositionIsMovingSnapshot(t *testing.T) {
	e, p := newTestEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,1,0,0.00,0\n") // state=busy
	if pos, err := e.Position(); err != nil || pos != 100000 {
		t.Fatalf("Position = %d, %v; want 100000", pos, err)
	}
	if moving, err := e.IsMoving(); err != nil || !moving {
		t.Fatalf("IsMoving = %v, %v; want true", moving, err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (shared snapshot)", got)
	}
}

// TestMixedConsumerFreshness verifies the Alpaca 100 ms and UI 800 ms
// freshnesses share one cache: a 100 ms consumer renews an expired snapshot while
// the 800 ms consumer still reuses it.
func TestMixedConsumerFreshness(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
		"2,2,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
	)
	// Alpaca (100 ms): first read acquires, second reuses.
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (within 100 ms window)", got)
	}
	// After the 100 ms window the Alpaca snapshot expires and is renewed.
	time.Sleep(200 * time.Millisecond)
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (expired snapshot renewed)", got)
	}
	// The UI (800 ms) snapshot is still fresh from the last renewal.
	if st := e.Status(); !st.Detected {
		t.Fatal("status not detected")
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (UI reuses the renewed snapshot)", got)
	}
}

// TestConcurrentStateCoalescing verifies concurrent Position consumers coalesce
// onto one STATE acquisition.
func TestConcurrentStateCoalescing(t *testing.T) {
	e, p := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	const n = 8
	start := make(chan struct{})
	pos := make([]int32, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			pos[i], errs[i] = e.Position()
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("consumer %d err = %v, want nil", i, errs[i])
		}
		if pos[i] != 100000 {
			t.Fatalf("consumer %d pos = %d, want 100000", i, pos[i])
		}
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (coalesced)", got)
	}
}

// TestMovePrerequisiteUsesFreshState verifies a move reads fresh STATE even when
// a valid snapshot is cached: the movement prerequisite bypasses the cache.
func TestMovePrerequisiteUsesFreshState(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE for Position (cache)
		"2,2,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // fresh STATE for the move prerequisite
		"18,3,0\n", // MOVE OK
	)
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if err := e.MoveBy(100); err != nil {
		t.Fatalf("move: %v", err)
	}
	if got := p.sent(); got != "2,1\n2,2\n18,3,100,100000\n" {
		t.Fatalf("wire = %q, want a fresh STATE for the move prerequisite", got)
	}
}

// TestMoveInvalidatesState verifies a MOVE invalidates the cache, so the next
// read observes post-command state (command completion followed by a state read).
// The MOVE's own prerequisite STATE read is fresh (id 2) and the post-move read
// is fresh again (id 4), never the pre-move cached snapshot.
func TestMoveInvalidatesState(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE (Position cache)
		"2,2,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // fresh STATE (move prerequisite)
		"18,3,0\n", // MOVE OK
		"2,4,0,12345,0,100100,1,1,1,1,0,0,0,0.00,0\n", // fresh STATE after MOVE (counter moved)
	)
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if err := e.MoveBy(100); err != nil {
		t.Fatal(err)
	}
	pos, err := e.Position()
	if err != nil {
		t.Fatal(err)
	}
	if pos != 100100 {
		t.Fatalf("position = %d, want 100100 (fresh post-move STATE)", pos)
	}
	if got := p.sent(); got != "2,1\n2,2\n18,3,100,100000\n2,4\n" {
		t.Fatalf("wire = %q, want a fresh post-move STATE (MOVE invalidated the cache)", got)
	}
}

// TestStopInvalidatesState verifies STOP invalidates the cache.
func TestStopInvalidatesState(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,1,100000,1,1,1,1,0,1,0,0.00,0\n", // STATE busy (cache)
		"10,2,0\n", // STOP OK
		"2,3,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // fresh STATE ready
	)
	if moving, err := e.IsMoving(); err != nil || !moving {
		t.Fatalf("IsMoving = %v, %v; want true", moving, err)
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	if moving, err := e.IsMoving(); err != nil || moving {
		t.Fatalf("IsMoving after STOP = %v, %v; want false (fresh STATE)", moving, err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2", got)
	}
}

// TestEnableInvalidatesState verifies ENABLE invalidates the cache.
func TestEnableInvalidatesState(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE enabled=1 (cache)
		"21,2,0\n", // ENABLE(false) OK
		"2,3,0,12345,0,100000,1,0,1,1,0,0,0,0.00,0\n", // fresh STATE enabled=0 (field 4)
	)
	if st := e.Status(); !st.Focuser.Enabled {
		t.Fatal("expected enabled initially")
	}
	if err := e.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if st := e.Status(); st.Focuser.Enabled {
		t.Fatal("still enabled after SetEnabled(false) (stale snapshot reused)")
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2", got)
	}
}

// TestRecoverableMoveErrorInvalidatesState verifies a recoverable MOVE error
// (ERROR_STATE) preserves the session but still invalidates the cache, so the
// next read is fresh (recoverable outcome invalidation).
func TestRecoverableMoveErrorInvalidatesState(t *testing.T) {
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE (cache)
		"2,2,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // fresh STATE (move prerequisite)
		"18,3,13\n", // MOVE → ERROR_STATE (recoverable)
		"2,4,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // fresh STATE after the recoverable error
	)
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if err := e.MoveBy(100); err == nil {
		t.Fatal("want ERROR_STATE from MOVE")
	}
	if !e.IsConnected() {
		t.Fatal("session disconnected on a recoverable MOVE error")
	}
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 3 {
		t.Fatalf("STATE reads = %d, want 3 (recoverable MOVE error invalidated the cache)", got)
	}
}

// TestRecoverableStateErrorPropagation verifies a recoverable STATE error
// (INTERNAL) propagates with its specific code without invalidating the session.
func TestRecoverableStateErrorPropagation(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,4\n") // STATE → INTERNAL (recoverable)
	_, err := e.Position()
	var pe *eafproto.Error
	if !errors.As(err, &pe) || pe.Code != eafproto.ResultInternal {
		t.Fatalf("want INTERNAL, got %v", err)
	}
	if !e.IsConnected() {
		t.Fatal("disconnected on a recoverable STATE error")
	}
}

// TestInFlightAcquisitionInvalidated verifies a session loss during an in-flight
// acquisition rejects it as not-connected (the cache invalidated the result).
func TestInFlightAcquisitionInvalidated(t *testing.T) {
	p := newDelayedPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	done := make(chan error, 1)
	go func() { _, err := e.Position(); done <- err }()
	<-p.written // STATE in flight

	e.disconnect(c) // session loss invalidates the in-flight acquisition

	close(p.release)

	if err := <-done; !errors.Is(err, ErrNotConnected) {
		t.Fatalf("in-flight invalidation = %v, want ErrNotConnected", err)
	}
}

// TestSessionDetachReplacesCache verifies session detachment invalidates the
// previous cache and replaces it with a distinct instance.
func TestSessionDetachReplacesCache(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	old := e.stateCache
	e.Disconnect()
	if e.stateCache == old {
		t.Fatal("STATE cache not replaced on detachment")
	}
	if _, err := e.Position(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Position after detach = %v, want ErrNotConnected", err)
	}
}

// TestReconnectPreventsReuse verifies a reconnection performs a fresh STATE read
// rather than reusing the previous session's cached snapshot.
func TestReconnectPreventsReuse(t *testing.T) {
	p1 := newScriptedPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	c1 := &eafproto.Client{CSVClient: proto.NewCSVClient(p1, "fake", time.Second)}
	t.Cleanup(func() { c1.Close() })
	e := &EAF{conn: c1, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	e.Disconnect()

	p2 := newScriptedPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	c2 := &eafproto.Client{CSVClient: proto.NewCSVClient(p2, "fake", time.Second)}
	t.Cleanup(func() { c2.Close() })
	e.mu.Lock()
	e.conn = c2
	e.bootID = testBootID
	e.bootIDSet = true
	e.minCounter, e.maxCounter = 0, 200000
	e.mu.Unlock()

	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if got := p2.sent(); got != "2,1\n" {
		t.Fatalf("reconnect did not trigger a fresh STATE read: %q", got)
	}
}

// TestLoaderBoundToSessionRejectsReplacement verifies a loader bound to a session
// that has since been replaced returns ErrNotConnected without transmitting
// against the replacement session.
func TestLoaderBoundToSessionRejectsReplacement(t *testing.T) {
	cA := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	e := &EAF{conn: cA, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	pB := newScriptedPort()
	cB := &eafproto.Client{CSVClient: proto.NewCSVClient(pB, "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })
	e.mu.Lock()
	e.conn = cB
	e.mu.Unlock()

	if _, err := e.loadState(cA); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("bound loader = %v, want ErrNotConnected", err)
	}
	if got := pB.sent(); got != "" {
		t.Fatalf("obsolete acquisition transmitted against the replacement: %q", got)
	}
}

// TestObsoleteCommandInvalidationSkipsReplacement (E273) verifies an obsolete
// operation bound to a detached client does not invalidate a replacement
// session's cache: the replacement snapshot stays reusable.
func TestObsoleteCommandInvalidationSkipsReplacement(t *testing.T) {
	cA := &eafproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	pB := newScriptedPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	cB := &eafproto.Client{CSVClient: proto.NewCSVClient(pB, "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })

	e := &EAF{conn: cB, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	// Populate the replacement session's cache.
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	oldCache := e.stateCache

	// An obsolete command bound to the detached client A must skip invalidation.
	e.invalidateState(cA)

	if e.stateCache != oldCache {
		t.Fatal("obsolete invalidation replaced the current cache instance")
	}
	// The snapshot is still reusable: the next read is a cache hit.
	if _, err := e.Position(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(pB); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (obsolete invalidation must not invalidate the replacement cache)", got)
	}
}

// TestMutationInvalidationNotDisconnected (E274) verifies a STATE acquisition
// invalidated by a normal mutation (a MOVE/STOP/ENABLE invalidateState) while the
// session remains valid surfaces as ErrCounterChanged, never ErrNotConnected.
func TestMutationInvalidationNotDisconnected(t *testing.T) {
	p := newDelayedPort("2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	// Start a read; it acquires opMu and blocks on the wire response.
	done := make(chan error, 1)
	go func() { _, err := e.Position(); done <- err }()
	<-p.written // STATE request written; loadState holds opMu

	// A mutation invalidates the snapshot while the session stays valid.
	e.invalidateState(c)

	close(p.release) // release the response; the in-flight acquisition is invalidated

	if err := <-done; errors.Is(err, ErrNotConnected) {
		t.Fatal("mutation invalidation incorrectly reported not-connected")
	} else if !errors.Is(err, ErrCounterChanged) {
		t.Fatalf("mutation invalidation = %v, want ErrCounterChanged", err)
	}
	if !e.IsConnected() {
		t.Fatal("session disconnected by a mutation-only invalidation")
	}
}

// stagePort serves lines in order and gates the response at gateIdx until gate is
// closed, signalling each write via the buffered writes channel. It lets a test
// deterministically hold an in-flight acquisition (opMu held) while a second
// operation queues behind it.
type stagePort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	respCh  chan struct{}
	gateIdx int
	gate    chan struct{}
	writes  chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newStagePort(gateIdx int, lines ...string) *stagePort {
	return &stagePort{
		lines:   lines,
		respCh:  make(chan struct{}, 1),
		gateIdx: gateIdx,
		gate:    make(chan struct{}),
		writes:  make(chan struct{}, len(lines)+1),
		closeCh: make(chan struct{}),
	}
}

func (p *stagePort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
	p.mu.Lock()
	if p.idx == p.gateIdx {
		p.mu.Unlock()
		select {
		case <-p.gate:
		case <-p.closeCh:
			return 0, errors.New("port closed")
		}
		p.mu.Lock()
	}
	defer p.mu.Unlock()
	if p.idx >= len(p.lines) {
		return 0, errors.New("no more responses")
	}
	n := copy(buf, p.lines[p.idx])
	p.idx++
	return n, nil
}

func (p *stagePort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	select {
	case p.writes <- struct{}{}:
	default:
	}
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *stagePort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

func (p *stagePort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}
func (p *stagePort) SetMode(*serial.Mode) error         { return nil }
func (p *stagePort) Drain() error                       { return nil }
func (p *stagePort) ResetInputBuffer() error            { return nil }
func (p *stagePort) ResetOutputBuffer() error           { return nil }
func (p *stagePort) SetDTR(bool) error                  { return nil }
func (p *stagePort) SetRTS(bool) error                  { return nil }
func (p *stagePort) SetReadTimeout(time.Duration) error { return nil }
func (p *stagePort) Break(time.Duration) error          { return nil }
func (p *stagePort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// TestPendingAcquisitionSerializedWithCommand (E276/E277) verifies the actual
// opMu serialization: a pending STATE acquisition completes, a real STOP command
// runs and invalidates the snapshot while preserving the session, and the next
// read observes fresh post-command state rather than the stale pre-command
// snapshot. Because the STATE loader releases opMu before Cache.Get finishes
// publishing, the concurrent STOP may invalidate the acquisition before
// publication; both the "completed first" and "invalidated first" outcomes are
// valid (E277).
func TestPendingAcquisitionSerializedWithCommand(t *testing.T) {
	p := newStagePort(0,
		"2,1,0,12345,1,100000,1,1,1,1,0,1,0,0.00,0\n", // STATE: busy (pending read)
		"10,2,0\n", // STOP OK
		"2,3,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE: ready (post-command read)
	)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := &EAF{conn: c, bootID: testBootID, bootIDSet: true, minCounter: 0, maxCounter: 200000, stateCache: statecache.New[*eafproto.StateResponse]()}

	// A read blocks on its gated STATE response while holding opMu.
	readADone := make(chan struct {
		moving bool
		err    error
	}, 1)
	go func() {
		moving, err := e.IsMoving()
		readADone <- struct {
			moving bool
			err    error
		}{moving, err}
	}()
	<-p.writes // read A's STATE request written; loadState holds opMu

	// A real STOP queues behind the pending read (blocks on opMu).
	stopDone := make(chan error, 1)
	go func() { stopDone <- e.Stop() }()

	close(p.gate) // release read A's gated STATE response

	// The concurrent STOP may invalidate the acquisition before publication, so
	// the read reports either the pre-command busy snapshot or ErrCounterChanged
	// (never ErrNotConnected and never another error) (E277).
	ra := <-readADone
	switch {
	case ra.err == nil && ra.moving:
		// completed before STOP's invalidation
	case errors.Is(ra.err, ErrCounterChanged):
		// STOP invalidated the acquisition before publication
	default:
		t.Fatalf("pending read = moving %v, err %v; want (true, nil) or ErrCounterChanged", ra.moving, ra.err)
	}
	if err := <-stopDone; err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !e.IsConnected() {
		t.Fatal("session lost after STOP")
	}

	// The next read observes fresh post-command state, not the stale busy snapshot.
	moving, err := e.IsMoving()
	if err != nil {
		t.Fatal(err)
	}
	if moving {
		t.Fatal("post-command read still busy (stale snapshot reused)")
	}
	if got := p.sent(); got != "2,1\n10,2\n2,3\n" {
		t.Fatalf("wire = %q, want STATE, STOP, STATE", got)
	}
}

// ── DS18B20 temperature (MP04) ───────────────────────────────────────────────

func TestTemperatureValid(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,1,20.50,0\n")
	v, err := e.Temperature()
	if err != nil || v != 20.50 {
		t.Fatalf("Temperature() = %v, %v; want 20.50, nil", v, err)
	}
}

func TestTemperatureValidZero(t *testing.T) {
	// A valid 0 °C is a measurement, not an unavailable reading.
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,1,0.00,0\n")
	v, err := e.Temperature()
	if err != nil || v != 0 {
		t.Fatalf("Temperature() = %v, %v; want 0, nil", v, err)
	}
}

func TestTemperatureUnavailable(t *testing.T) {
	// temp_valid=0 → the placeholder 0.00 must not be published as a measurement.
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	if _, err := e.Temperature(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Temperature() err = %v, want ErrUnavailable", err)
	}
}

func TestTemperatureSensorFaultDoesNotBlockMotor(t *testing.T) {
	// A persistent sensor fault (sensor_fault=1, temp_valid=0) is a thermal
	// condition: the temperature is unavailable but the motor still moves.
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,1\n", // sensor fault, ready motor
		"2,2,0,12345,0,100000,1,1,1,1,0,0,0,0.00,1\n", // fresh STATE for the move prerequisite
		"18,3,0\n", // MOVE OK
	)
	if _, err := e.Temperature(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Temperature() err = %v, want ErrUnavailable", err)
	}
	if err := e.MoveBy(100); err != nil {
		t.Fatalf("motor blocked by a thermal fault: %v", err)
	}
	if got := p.sent(); got != "2,1\n2,2\n18,3,100,100000\n" {
		t.Fatalf("wire = %q", got)
	}
}

func TestTemperatureDisconnected(t *testing.T) {
	e := &EAF{}
	if _, err := e.Temperature(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Temperature() err = %v, want ErrNotConnected", err)
	}
}

// TestTemperatureSharesStateSnapshot verifies Temperature() and Status() read
// the temperature from the same STATE acquisition (one serial read).
func TestTemperatureSharesStateSnapshot(t *testing.T) {
	e, p := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,1,20.50,0\n")
	if v, err := e.Temperature(); err != nil || v != 20.50 {
		t.Fatalf("Temperature() = %v, %v", v, err)
	}
	st := e.Status()
	if st.Focuser.TempC == nil || *st.Focuser.TempC != 20.50 {
		t.Fatalf("Status() temp = %v, want 20.50", st.Focuser.TempC)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (shared snapshot)", got)
	}
}

func TestStatusThermalView(t *testing.T) {
	// temp_valid=0 → TempC nil; sensor_fault independent of motor health.
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,1\n")
	st := e.Status()
	if st.Focuser.TempC != nil {
		t.Fatalf("TempC = %v, want nil (temp_valid=0)", *st.Focuser.TempC)
	}
	if !st.Focuser.SensorFault {
		t.Fatal("SensorFault = false, want true")
	}
	if st.Health != "ok" {
		t.Fatalf("Health = %q, want ok (thermal fault is not a motor fault)", st.Health)
	}
}

// ── Operational fault propagation (Alpaca R01–R04) ───────────────────────────

func TestMoveDuringMotorError(t *testing.T) {
	// state=error (external power lost / driver fault): the move is rejected with
	// the primary hardware error, and no MOVE is transmitted.
	e, p := newTestEAF(t, "2,1,0,12345,3,100000,0,1,0,0,1,4,0,0.00,0\n")
	if err := e.MoveBy(100); !errors.Is(err, ErrMotorError) {
		t.Fatalf("MoveBy during motor error = %v, want ErrMotorError", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want only the STATE prerequisite (no MOVE)", got)
	}
}

func TestPositionMotorError(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,3,100000,0,1,0,0,1,4,0,0.00,0\n")
	if _, err := e.Position(); !errors.Is(err, ErrMotorError) {
		t.Fatalf("Position during motor error = %v, want ErrMotorError", err)
	}
}

func TestPositionInvalidReference(t *testing.T) {
	// state=disabled, counter_valid=false, no motor fault: the position reference
	// is invalid, not the motor.
	e, _ := newTestEAF(t, "2,1,0,12345,2,100000,0,0,1,1,0,0,0,0.00,0\n")
	if _, err := e.Position(); !errors.Is(err, ErrNoReference) {
		t.Fatalf("Position invalid reference = %v, want ErrNoReference", err)
	}
}

func TestPositionValidAfterRecovery(t *testing.T) {
	// state=ready, counter_valid=true (reference re-declared), op_status=failed:
	// the position is valid again after recovery.
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,4,0,0.00,0\n")
	pos, err := e.Position()
	if err != nil || pos != 100000 {
		t.Fatalf("Position after recovery = %d, %v; want 100000, nil", pos, err)
	}
}

func TestIsMovingMotorError(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,3,100000,0,1,0,0,1,4,0,0.00,0\n")
	if _, err := e.IsMoving(); !errors.Is(err, ErrMotorError) {
		t.Fatalf("IsMoving during motor error = %v, want ErrMotorError", err)
	}
}

// TestIsMovingFailedOperationSurvivesRecovery verifies a move that failed during
// a power fault is still reported as a failure after power is restored (the
// failed op_status survives recovery), so it is never read as completion.
func TestIsMovingFailedOperationSurvivesRecovery(t *testing.T) {
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,4,0,0.00,0\n")
	if _, err := e.IsMoving(); !errors.Is(err, ErrMotorError) {
		t.Fatalf("IsMoving after a failed move = %v, want ErrMotorError", err)
	}
}

func TestIsMovingHaltNotError(t *testing.T) {
	// state=ready, op_status=cancelled (intentional Halt): not moving, no error.
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,3,0,0.00,0\n")
	moving, err := e.IsMoving()
	if err != nil || moving {
		t.Fatalf("IsMoving after Halt = %v, %v; want false, nil", moving, err)
	}
}

func TestIsMovingCompletedNotError(t *testing.T) {
	// state=ready, op_status=completed: a successful move finished.
	e, _ := newTestEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,2,0,0.00,0\n")
	moving, err := e.IsMoving()
	if err != nil || moving {
		t.Fatalf("IsMoving after successful move = %v, %v; want false, nil", moving, err)
	}
}

func TestMoveAfterRecovery(t *testing.T) {
	// A recovered focuser (state=ready, valid reference, op_status still failed)
	// admits a new movement.
	e, p := newTestEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,4,0,0.00,0\n", // recovered
		"18,2,0\n", // MOVE OK
	)
	if err := e.MoveBy(100); err != nil {
		t.Fatalf("MoveBy after recovery: %v", err)
	}
	if got := p.sent(); got != "2,1\n18,2,100,100000\n" {
		t.Fatalf("wire = %q, want a fresh STATE then the MOVE", got)
	}
}

// TestEffectiveConnection verifies the ALP20 effective-connection contract: the
// logical intent AND physical CDC availability, with the intent preserved across
// transport loss and cleared by an explicit disconnect. Connected() checks only
// the CDC link, never motor power/health, so an external power failure with the
// CDC link up does not report a disconnection.
func TestEffectiveConnection(t *testing.T) {
	// Disconnected: no physical provider, no effective connection.
	if dis := NewForTest(nil, 0, 0, 200000); dis.Connected() {
		t.Fatal("effective connection true with no provider")
	}

	// Physically connected: NewForTest treats a non-nil transport as logically
	// connected, so the effective connection is true.
	p := newScriptedPort()
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	e := NewForTest(c, 0, 0, 200000)
	if !e.Connected() {
		t.Fatal("effective connection false with CDC up")
	}

	// Transport loss: effective false, intent preserved.
	c.Close()
	if e.Connected() {
		t.Fatal("effective connection true after transport loss")
	}
	e.mu.RLock()
	intent := e.connected
	e.mu.RUnlock()
	if !intent {
		t.Fatal("intent cleared after transport loss")
	}

	if err := e.SetConnected(false); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if e.Connected() {
		t.Fatal("effective connection true after disconnect")
	}
}

// TestConnectRequiresPhysical verifies a connect with no reachable focuser fails
// while still recording the intent.
func TestConnectRequiresPhysical(t *testing.T) {
	e := NewForTest(nil, 0, 0, 200000)
	if err := e.SetConnected(true); err == nil {
		t.Fatal("connect succeeded without a physical provider")
	}
	if !e.connected {
		t.Fatal("intent not recorded on failed connect")
	}
	if e.Connected() {
		t.Fatal("effective connection true without physical provider")
	}
}
