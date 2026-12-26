package mount

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// scriptedPort serves a fixed sequence of CSV responses in order, one per Write,
// and records every written request so a test can assert the exact wire traffic.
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
func (p *scriptedPort) SetMode(*serial.Mode) error         { return nil }
func (p *scriptedPort) Drain() error                       { return nil }
func (p *scriptedPort) ResetInputBuffer() error            { return nil }
func (p *scriptedPort) ResetOutputBuffer() error           { return nil }
func (p *scriptedPort) SetDTR(bool) error                  { return nil }
func (p *scriptedPort) SetRTS(bool) error                  { return nil }
func (p *scriptedPort) SetReadTimeout(time.Duration) error { return nil }
func (p *scriptedPort) Break(time.Duration) error          { return nil }
func (p *scriptedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

func stateReads(p *scriptedPort) int {
	n := 0
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, "2,") {
			n++
		}
	}
	return n
}

func configReads(p *scriptedPort) int {
	n := 0
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, "3,") {
			n++
		}
	}
	return n
}

// stateResp builds a 26-field STATE response with the given request id, state,
// tracking_maintained and config_rev (boot 9999). ra_deg/dec_deg are fixed
// mechanical positions (12.5 / -33.0).
func stateResp(id, state, maintained, configRev int) string {
	return fmt.Sprintf("2,%d,0,%d,12.500000,-33.000000,%d,0,0,0,0,0,0,1,0,0,0,%d,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n",
		id, state, maintained, configRev)
}

// configResp builds a 5-field CONFIG_GET response with the given id and config_rev.
func configResp(id, configRev int) string {
	return fmt.Sprintf("3,%d,0,%d,-100.000000,100.000000,-150.000000,150.000000\n", id, configRev)
}

func newCacheMount(t *testing.T, lines ...string) (*Mount, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(lines...)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}
	return m, p
}

// TestStateSharedAcrossConsumers verifies several Alpaca STATE consumers share one
// 100 ms acquisition.
func TestStateSharedAcrossConsumers(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 2, 1, 3))
	if slewing, err := m.Slewing(); err != nil || slewing {
		t.Fatalf("Slewing = %v, %v; want false", slewing, err)
	}
	if tracking, err := m.Tracking(); err != nil || !tracking {
		t.Fatalf("Tracking = %v, %v; want true", tracking, err)
	}
	if atHome, err := m.AtHome(); err != nil || atHome {
		t.Fatalf("AtHome = %v, %v; want false", atHome, err)
	}
	if atPark, err := m.AtPark(); err != nil || atPark {
		t.Fatalf("AtPark = %v, %v; want false", atPark, err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (shared snapshot)", got)
	}
}

// TestMixedStateFreshness verifies the 100 ms Alpaca window renews while the
// 800 ms UI window still reuses the snapshot.
func TestMixedStateFreshness(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3), configResp(3, 3))
	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (within 100 ms)", got)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (expired 100 ms snapshot renewed)", got)
	}
	if st := m.Status(); st.Status != "ready" {
		t.Fatalf("Status = %q, want ready", st.Status)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (UI reuses the snapshot)", got)
	}
	if got := configReads(p); got != 1 {
		t.Fatalf("CONFIG_GET reads = %d, want 1", got)
	}
}

// TestIsPulseGuidingFreshness verifies IsPulseGuiding uses the 50 ms freshness.
func TestIsPulseGuidingFreshness(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3))
	if guiding, err := m.IsPulseGuiding(); err != nil || guiding {
		t.Fatalf("IsPulseGuiding = %v, %v; want false", guiding, err)
	}
	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (100 ms consumer reuses the 50 ms snapshot)", got)
	}
	time.Sleep(120 * time.Millisecond)
	if _, err := m.IsPulseGuiding(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (50 ms snapshot renewed)", got)
	}
}

// assertConfigLimits asserts the Status snapshot carries the CONFIG_GET fixture's
// operational limits, proving the CONFIG acquisition produced a valid snapshot.
func assertConfigLimits(t *testing.T, st Status) {
	t.Helper()
	if st.Debug.Limits.RaMin != -100 || st.Debug.Limits.RaMax != 100 ||
		st.Debug.Limits.DecMin != -150 || st.Debug.Limits.DecMax != 150 {
		t.Fatalf("Status limits = %+v, want the CONFIG_GET fixture (-100/100/-150/150)", st.Debug.Limits)
	}
}

// TestConfigSharedAcrossStatusSnapshots verifies successive Status snapshots share
// one 1000 ms CONFIG_GET acquisition and each exposes the operational limits.
func TestConfigSharedAcrossStatusSnapshots(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 0, 3), configResp(2, 3))
	assertConfigLimits(t, m.Status())
	assertConfigLimits(t, m.Status())
	if got := configReads(p); got != 1 {
		t.Fatalf("CONFIG_GET reads = %d, want 1 (shared snapshot)", got)
	}
}

// TestDeviceStateSingleSnapshot verifies DeviceState derives its properties from
// one coherent STATE acquisition and the session-bound caps, with no CONFIG_GET
// round trip (limits are no longer part of the astronomical reconstruction).
func TestDeviceStateSingleSnapshot(t *testing.T) {
	p := newScriptedPort(stateResp(1, 0, 0, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

	ds, err := m.DeviceState()
	if err != nil {
		t.Fatalf("DeviceState: %v", err)
	}
	if ds.Slewing || ds.Tracking || ds.AtPark || ds.AtHome || ds.IsPulseGuiding {
		t.Fatalf("bad DeviceState flags: %+v", ds)
	}
	if ds.SideOfPier != 1 { // dec_deg -33 → west
		t.Fatalf("SideOfPier = %d, want 1 (west)", ds.SideOfPier)
	}
	if !isFinite(ds.RightAscension) || !isFinite(ds.Declination) {
		t.Fatalf("non-finite astronomical values: %+v", ds)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single STATE read (no CONFIG_GET)", got)
	}
}

// TestConcurrentStateCoalescing verifies concurrent STATE consumers coalesce onto
// one acquisition.
func TestConcurrentStateCoalescing(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 0, 3))
	const n = 8
	start := make(chan struct{})
	slews := make([]bool, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			slews[i], errs[i] = m.Slewing()
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("consumer %d err = %v", i, errs[i])
		}
		if slews[i] {
			t.Fatalf("consumer %d slewing = true, want false", i)
		}
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (coalesced)", got)
	}
}

// TestCapsSessionReuse verifies capabilities are read once and reused for the
// session, with no repeated CAPS round trips.
func TestCapsSessionReuse(t *testing.T) {
	capsBase := "1,1,0,H300,0,90.000000,-180.000000,180.000000,-180.000000,180.000000,-100.000000,100.000000,-150.000000,150.000000,1.600000000,2.000000000,0.337500,2.700000,5.000000\n"
	p := newScriptedPort(capsBase)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	parsed, err := c.Caps()
	if err != nil {
		t.Fatalf("Caps: %v", err)
	}
	m := NewForTest(c, 9999, true, parsed)

	if got, err := m.MoveAxisMax(); err != nil || got != 2.0 {
		t.Fatalf("MoveAxisMax = %v, %v; want 2.0", got, err)
	}
	if got, err := m.MoveAxisMax(); err != nil || got != 2.0 {
		t.Fatalf("MoveAxisMax = %v, %v; want 2.0", got, err)
	}
	if got := p.sent(); got != "1,1\n" {
		t.Fatalf("wire = %q, want a single CAPS read", got)
	}
}

// TestStopInvalidatesStateOnly verifies a motion command (STOP) invalidates STATE
// but not CONFIG_GET.
func TestStopInvalidatesStateOnly(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 0, 3), configResp(2, 3), "13,3,0\n", stateResp(4, 0, 0, 3))
	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	assertConfigLimits(t, m.Status())
	if err := m.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	assertConfigLimits(t, m.Status())
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (STOP invalidated STATE)", got)
	}
	if got := configReads(p); got != 1 {
		t.Fatalf("CONFIG_GET reads = %d, want 1 (STOP preserved CONFIG_GET)", got)
	}
}

// TestMutationInvalidationNotDisconnected verifies a STATE acquisition invalidated
// by a normal command while the session stays valid surfaces as ErrSnapshotInvalidated
// (E288) — never as a false disconnection. The condition is transient and retriable:
// the session stays connected and the next read performs a fresh acquisition, so a
// single-read client that observes ErrSnapshotInvalidated (Alpaca 1025) must retry
// rather than treat it as a connection loss.
func TestMutationInvalidationNotDisconnected(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 0, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	done := make(chan error, 1)
	go func() { _, err := m.Slewing(); done <- err }()
	<-p.written // STATE request written; the acquisition is in flight

	m.invalidateState(c) // a command invalidates the snapshot, session stays valid

	close(p.release)
	if err := <-done; errors.Is(err, errNotConnected) {
		t.Fatal("mutation invalidation incorrectly reported not-connected")
	} else if !errors.Is(err, ErrSnapshotInvalidated) {
		t.Fatalf("mutation invalidation = %v, want ErrSnapshotInvalidated", err)
	}
	if !m.IsConnected() {
		t.Fatal("session disconnected by a mutation-only invalidation")
	}
}

// TestSessionLossInvalidatesBothCaches verifies a disconnect invalidates and
// replaces both session-owned caches, discards capabilities, and rejects a pending
// acquisition. Under opMu the disconnect serializes behind the in-flight acquisition,
// which then fails on the torn-down transport (bounded by the read timeout) rather
// than with a clean not-connected result.
func TestSessionLossInvalidatesBothCaches(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 0, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	done := make(chan error, 1)
	go func() { _, err := m.Slewing(); done <- err }()
	<-p.written

	oldState, oldConfig := m.stateCache, m.configCache
	m.disconnect(c)

	if err := <-done; err == nil || errors.Is(err, errNotConnected) {
		t.Fatalf("pending acquisition = %v, want a transport failure", err)
	}
	if m.stateCache == oldState || m.configCache == oldConfig {
		t.Fatal("caches not replaced on detachment")
	}
	if m.caps != nil {
		t.Fatal("capabilities not discarded on detachment")
	}
}

// TestObsoleteInvalidateStateSkipsReplacement verifies an obsolete command bound to
// a detached client does not invalidate a replacement session's STATE cache.
func TestObsoleteInvalidateStateSkipsReplacement(t *testing.T) {
	cA := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	pB := newScriptedPort(stateResp(1, 0, 0, 3))
	cB := &mountproto.Client{CSVClient: proto.NewCSVClient(pB, "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })
	m := NewForTest(cB, 9999, true, nil)

	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	m.invalidateState(cA) // obsolete client

	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(pB); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (obsolete invalidation must not invalidate the replacement)", got)
	}
}

// TestTerminalClosureNotOperational verifies a terminally-closed transport does not
// serve cached STATE, CONFIG_GET or CAPS as operational.
func TestTerminalClosureNotOperational(t *testing.T) {
	p := newScriptedPort(stateResp(1, 0, 0, 3), configResp(2, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, &mountproto.CapabilitiesResponse{})

	if _, err := m.Slewing(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.readConfig(c, m.configCache, configFreshness); err != nil {
		t.Fatal(err)
	}
	c.Close() // terminally close without detaching the model

	if _, err := m.Slewing(); !errors.Is(err, errNotConnected) {
		t.Fatalf("Slewing on dead transport = %v, want errNotConnected", err)
	}
	if _, err := m.readConfig(c, m.configCache, configFreshness); !errors.Is(err, errNotConnected) {
		t.Fatalf("readConfig on dead transport = %v, want errNotConnected", err)
	}
	if _, err := m.MoveAxisMax(); !errors.Is(err, errNotConnected) {
		t.Fatalf("MoveAxisMax on dead transport = %v, want errNotConnected", err)
	}
}

// TestResetInvalidatesSession verifies RESET tears down the whole session.
func TestResetInvalidatesSession(t *testing.T) {
	m, p := newCacheMount(t, "17,1,0\n")
	if err := m.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if m.IsConnected() {
		t.Fatal("session still connected after RESET")
	}
	if _, err := m.Slewing(); !errors.Is(err, errNotConnected) {
		t.Fatalf("Slewing after RESET = %v, want errNotConnected", err)
	}
	if got := p.sent(); got != "17,1\n" {
		t.Fatalf("wire = %q, want a single RESET", got)
	}
}

// TestTerminalClosureDuringInvalidation (E286) verifies a snapshot invalidated by a
// command while the transport is also terminally closed is a session loss.
func TestTerminalClosureDuringInvalidation(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 0, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	done := make(chan error, 1)
	go func() { _, err := m.Slewing(); done <- err }()
	<-p.written

	m.invalidateState(c)
	c.Close()

	if err := <-done; !errors.Is(err, errNotConnected) {
		t.Fatalf("terminal closure during invalidation = %v, want errNotConnected", err)
	}
}

// TestObsoleteAggregateRejected (E287) verifies a composite aggregate whose session
// is replaced mid-acquisition is discarded as not-connected.
func TestObsoleteAggregateRejected(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 0, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

	done := make(chan error, 1)
	go func() { _, err := m.DeviceState(); done <- err }()
	<-p.written

	m.mu.Lock()
	m.conn = nil // replace the session mid-acquisition
	m.mu.Unlock()
	close(p.release)

	if err := <-done; !errors.Is(err, errNotConnected) {
		t.Fatalf("obsolete aggregate = %v, want errNotConnected", err)
	}
}

// TestMovementAppendIgnoresObsoleteSession (E287) verifies an obsolete aggregate
// never modifies the replacement session's movement history.
func TestMovementAppendIgnoresObsoleteSession(t *testing.T) {
	cA := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	cB := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })
	m := NewForTest(cB, 9999, true, nil)

	m.movementAppend(cA, MovementSample{TsMs: 1000, Moving: true})

	if h := m.MovementHistory(); len(h.Intervals) != 0 {
		t.Fatalf("obsolete aggregate modified replacement history: %+v", h.Intervals)
	}
}

// TestStatusTerminalClosureDuringConfig (E289) verifies a successful STATE
// acquisition followed by a terminal transport closure during CONFIG_GET does not
// present the closed session as operational, and publishes no movement history.
func TestStatusTerminalClosureDuringConfig(t *testing.T) {
	p := newScriptedPort(stateResp(1, 0, 0, 3)) // STATE only; CONFIG_GET errors out
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	st := m.Status()
	if st.Status != "disconnected" {
		t.Fatalf("Status = %q, want disconnected (terminal closure during CONFIG_GET)", st.Status)
	}
	if h := m.MovementHistory(); len(h.Intervals) != 0 {
		t.Fatalf("movement history published from an invalid aggregate: %+v", h.Intervals)
	}
}
