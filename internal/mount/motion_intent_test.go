package mount

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// newMotionMount builds a mount over a scripted port with a cleanup that tears the
// session down (stopping any renewal worker) rather than only closing the client.
func newMotionMount(t *testing.T, lines ...string) (*Mount, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(lines...)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	m := NewForTest(c, 9999, true, germanCaps())
	t.Cleanup(func() { m.disconnect(c) })
	return m, p
}

// newMotionMountCommand builds a mount over a command-aware port.
func newMotionMountCommand(t *testing.T, p *commandPort) *Mount {
	t.Helper()
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	m := NewForTest(c, 9999, true, germanCaps())
	t.Cleanup(func() { m.disconnect(c) })
	return m
}

// replaceSession disconnects old and installs a genuine replacement session with
// its own client, so obsolete-session behaviour can be exercised against active
// replacement state.
func replaceSession(t *testing.T, m *Mount, old *mountproto.Client) *mountproto.Client {
	t.Helper()
	m.disconnect(old)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake2", time.Second)}
	m.mu.Lock()
	m.conn = c
	m.caps = germanCaps()
	m.mu.Unlock()
	t.Cleanup(func() { m.disconnect(c) })
	return c
}

// commandPort serves a response per request command (and fields), generating the
// response id from the request, so an asynchronous renewal can interleave with
// sequential commands without misaligning a fixed response sequence. It is a
// minimal test seam; the respond closure is pure and runs on the transport's write
// goroutine.
type commandPort struct {
	mu        sync.Mutex
	respond   func(cmd uint32, fields []string) (uint8, []string)
	written   []byte
	responses []string
	respCh    chan struct{}
	renewSeen chan struct{}
	closeCh   chan struct{}
	once      sync.Once
}

func newCommandPort(respond func(cmd uint32, fields []string) (uint8, []string)) *commandPort {
	return &commandPort{
		respond:   respond,
		respCh:    make(chan struct{}, 1),
		renewSeen: make(chan struct{}, 1),
		closeCh:   make(chan struct{}),
	}
}

func (p *commandPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.responses) == 0 {
		return 0, errors.New("no response available")
	}
	line := p.responses[0]
	p.responses = p.responses[1:]
	return copy(buf, line), nil
}

func (p *commandPort) Write(b []byte) (int, error) {
	req := strings.TrimRight(string(b), "\n")
	parts := strings.Split(req, ",")
	cmd, _ := strconv.ParseUint(parts[0], 10, 32)
	result, respFields := p.respond(uint32(cmd), parts[2:])
	resp := []string{parts[0], parts[1], strconv.Itoa(int(result))}
	resp = append(resp, respFields...)
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.responses = append(p.responses, strings.Join(resp, ",")+"\n")
	p.mu.Unlock()
	// Notify after the request history is committed and mu released, so a consumer
	// that observes renewSeen is guaranteed to see the renewal request in sent().
	if uint32(cmd) == mountproto.CmdMoveAxisRenew {
		select {
		case p.renewSeen <- struct{}{}:
		default:
		}
	}
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *commandPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

func (p *commandPort) Close() error               { p.once.Do(func() { close(p.closeCh) }); return nil }
func (p *commandPort) SetMode(*serial.Mode) error { return nil }
func (p *commandPort) Drain() error               { return nil }
func (p *commandPort) ResetInputBuffer() error    { return nil }
func (p *commandPort) ResetOutputBuffer() error   { return nil }
func (p *commandPort) SetDTR(bool) error          { return nil }
func (p *commandPort) SetRTS(bool) error          { return nil }
func (p *commandPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *commandPort) SetReadTimeout(time.Duration) error { return nil }
func (p *commandPort) Break(time.Duration) error          { return nil }

// moveAxisID extracts the transaction id of the MOVE_AXIS request for the given
// axis ("0" = RA, "1" = DEC) from the recorded wire traffic.
func moveAxisID(sent, axis string) uint32 {
	for _, line := range strings.Split(sent, "\n") {
		parts := strings.Split(line, ",")
		if len(parts) >= 3 && parts[0] == "10" && parts[2] == axis {
			id, _ := strconv.ParseUint(parts[1], 10, 32)
			return uint32(id)
		}
	}
	return 0
}

// renewIDs extracts the per-axis authorization ids from the first MOVE_AXIS_RENEW
// request in the recorded wire traffic.
func renewIDs(sent string) (raID, decID uint32, found bool) {
	for _, line := range strings.Split(sent, "\n") {
		parts := strings.Split(line, ",")
		if len(parts) >= 4 && parts[0] == "11" {
			ra, _ := strconv.ParseUint(parts[2], 10, 32)
			dec, _ := strconv.ParseUint(parts[3], 10, 32)
			return uint32(ra), uint32(dec), true
		}
	}
	return 0, 0, false
}

// waitRenew blocks until a renewal request has been written (deterministic; the
// timeout only fails the test, it does not conceal a race).
func waitRenew(t *testing.T, p *commandPort) {
	t.Helper()
	select {
	case <-p.renewSeen:
	case <-time.After(5 * time.Second):
		t.Fatalf("renewal not observed")
	}
}

// moveAxisRenewOK is a commandPort responder where every MOVE_AXIS and
// MOVE_AXIS_RENEW succeeds.
func moveAxisRenewOK(cmd uint32, _ []string) (uint8, []string) {
	switch cmd {
	case mountproto.CmdMoveAxis:
		return mountproto.ResultOK, nil
	case mountproto.CmdMoveAxisRenew:
		return mountproto.ResultOK, []string{"0", "0"}
	default:
		return mountproto.ResultOK, nil
	}
}

func TestStoreAuthPublishesAndCancels(t *testing.T) {
	m, _ := newMotionMount(t)
	c := m.conn

	m.storeAuth(c, 0, 0.5, 10)
	if got := m.authID[0]; got != 10 {
		t.Fatalf("authID[0] after publish = %d, want 10", got)
	}
	// Cancellation clears only that axis.
	m.storeAuth(c, 0, 0, 11)
	if got := m.authID[0]; got != 0 {
		t.Fatalf("authID[0] after cancel = %d, want 0", got)
	}
}

func TestStoreAuthSessionBound(t *testing.T) {
	m, _ := newMotionMount(t)
	c1 := m.conn
	c2 := replaceSession(t, m, c1)
	m.mu.Lock()
	m.authID[0] = 10
	m.mu.Unlock()
	// An obsolete session's publish must be a no-op against the replacement.
	m.storeAuth(c1, 0, 0.5, 99)
	if got := m.authID[0]; got != 10 {
		t.Fatalf("obsolete session mutated authID[0] = %d, want 10", got)
	}
	_ = c2
}

func TestClearAuthClearsBothAxes(t *testing.T) {
	m, _ := newMotionMount(t)
	c := m.conn
	m.mu.Lock()
	m.authID[0], m.authID[1] = 5, 6
	m.mu.Unlock()
	m.clearAuth(c)
	if m.authID[0] != 0 || m.authID[1] != 0 {
		t.Fatalf("clearAuth left authID = %v %v, want 0 0", m.authID[0], m.authID[1])
	}
}

func TestApplyRenewalOutcomeCompareAndApply(t *testing.T) {
	m, _ := newMotionMount(t)
	c := m.conn
	m.mu.Lock()
	m.authID[0], m.authID[1] = 10, 20
	m.mu.Unlock()
	// RA sent 9 is stale (current 10) and must not clear; DEC sent 20 is current
	// and must clear.
	m.applyRenewalOutcome(c, 9, 20, mountproto.ResultInvalidAuthorization, mountproto.ResultInvalidAuthorization)
	if m.authID[0] != 10 || m.authID[1] != 0 {
		t.Fatalf("after compare-and-apply: authID = %v %v, want 10 0", m.authID[0], m.authID[1])
	}
}

func TestRenewWorkerIssuesCombinedRenewal(t *testing.T) {
	m, p := newMotionMount(t, "11,1,0,0,0\n")
	c := m.conn
	m.mu.Lock()
	m.authID[0], m.authID[1] = 7, 9
	m.mu.Unlock()
	w := &renewalWorker{c: c}
	w.renew(m)
	if got := p.sent(); got != "11,1,7,9\n" {
		t.Fatalf("wire = %q, want combined renewal 11,1,7,9", got)
	}
}

func TestRenewWorkerSkipsObsoleteSession(t *testing.T) {
	m, p := newMotionMount(t, "11,1,0,0,0\n")
	c1 := m.conn
	replaceSession(t, m, c1)
	m.mu.Lock()
	m.authID[0], m.authID[1] = 7, 9
	m.mu.Unlock()
	// The obsolete worker is bound to c1; the replacement session is current.
	w := &renewalWorker{c: c1}
	w.renew(m)
	if got := p.sent(); got != "" {
		t.Fatalf("wire = %q, want no renewal from an obsolete session", got)
	}
}

func TestRenewWorkerHandlesHandshakeRequired(t *testing.T) {
	m, _ := newMotionMount(t, "11,1,2\n")
	c := m.conn
	m.mu.Lock()
	m.authID[0] = 7
	m.mu.Unlock()
	w := &renewalWorker{c: c}
	w.renew(m)
	m.mu.RLock()
	connIsNil := m.conn == nil
	m.mu.RUnlock()
	if !connIsNil {
		t.Fatalf("session not invalidated on handshake_required")
	}
}

func TestMoveAxisPublishesAuthorization(t *testing.T) {
	p := newCommandPort(moveAxisRenewOK)
	m := newMotionMountCommand(t, p)
	if err := m.MoveAxis(0, 0.5); err != nil {
		t.Fatalf("MoveAxis: %v", err)
	}
	ra, _ := m.currentAuthIDs(m.conn)
	if want := moveAxisID(p.sent(), "0"); ra != want {
		t.Fatalf("authID[0] = %d, want %d (the RA MOVE_AXIS transaction id)", ra, want)
	}
}

func TestMoveAxisSpeedStoresBothAxes(t *testing.T) {
	p := newCommandPort(moveAxisRenewOK)
	m := newMotionMountCommand(t, p)
	if err := m.MoveAxisSpeed(0.5, 0.25); err != nil {
		t.Fatalf("MoveAxisSpeed: %v", err)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if want := moveAxisID(p.sent(), "0"); ra != want {
		t.Fatalf("authID[0] = %d, want %d (the RA MOVE_AXIS transaction id)", ra, want)
	}
	if want := moveAxisID(p.sent(), "1"); dec != want {
		t.Fatalf("authID[1] = %d, want %d (the DEC MOVE_AXIS transaction id)", dec, want)
	}
}

func TestMoveAxisSpeedPartialSuccessFirstAxis(t *testing.T) {
	// RA succeeds, DEC is explicitly rejected: RA's authorization must be retained
	// and actually submitted for renewal with its own transaction id.
	p := newCommandPort(func(cmd uint32, fields []string) (uint8, []string) {
		switch cmd {
		case mountproto.CmdMoveAxis:
			if fields[0] == "0" {
				return mountproto.ResultOK, nil
			}
			return mountproto.ResultInvalidState, nil
		case mountproto.CmdMoveAxisRenew:
			return mountproto.ResultOK, []string{"0", "0"}
		default:
			return mountproto.ResultOK, nil
		}
	})
	m := newMotionMountCommand(t, p)
	if err := m.MoveAxisSpeed(0.5, 0.25); err == nil {
		t.Fatalf("MoveAxisSpeed = nil, want DEC rejection")
	}
	ra, dec := m.currentAuthIDs(m.conn)
	raWant := moveAxisID(p.sent(), "0")
	if ra != raWant {
		t.Fatalf("authID[0] = %d, want %d (RA authorization retained)", ra, raWant)
	}
	if dec != 0 {
		t.Fatalf("authID[1] = %d, want 0 (DEC rejected)", dec)
	}
	waitRenew(t, p)
	raRenew, decRenew, found := renewIDs(p.sent())
	if !found {
		t.Fatalf("no renewal request observed")
	}
	if raRenew != raWant {
		t.Fatalf("renewal RA id = %d, want %d", raRenew, raWant)
	}
	if decRenew != 0 {
		t.Fatalf("renewal DEC id = %d, want 0", decRenew)
	}
}

func TestMoveAxisSpeedPartialSuccessSecondAxis(t *testing.T) {
	// RA is explicitly rejected, DEC succeeds: DEC's authorization must be retained
	// and actually submitted for renewal with its own transaction id.
	p := newCommandPort(func(cmd uint32, fields []string) (uint8, []string) {
		switch cmd {
		case mountproto.CmdMoveAxis:
			if fields[0] == "0" {
				return mountproto.ResultInvalidState, nil
			}
			return mountproto.ResultOK, nil
		case mountproto.CmdMoveAxisRenew:
			return mountproto.ResultOK, []string{"0", "0"}
		default:
			return mountproto.ResultOK, nil
		}
	})
	m := newMotionMountCommand(t, p)
	if err := m.MoveAxisSpeed(0.5, 0.25); err == nil {
		t.Fatalf("MoveAxisSpeed = nil, want RA rejection")
	}
	ra, dec := m.currentAuthIDs(m.conn)
	decWant := moveAxisID(p.sent(), "1")
	if ra != 0 {
		t.Fatalf("authID[0] = %d, want 0 (RA rejected)", ra)
	}
	if dec != decWant {
		t.Fatalf("authID[1] = %d, want %d (DEC authorization retained)", dec, decWant)
	}
	waitRenew(t, p)
	raRenew, decRenew, found := renewIDs(p.sent())
	if !found {
		t.Fatalf("no renewal request observed")
	}
	if raRenew != 0 {
		t.Fatalf("renewal RA id = %d, want 0", raRenew)
	}
	if decRenew != decWant {
		t.Fatalf("renewal DEC id = %d, want %d", decRenew, decWant)
	}
}

func TestMoveAxisSpeedSecondAxisHandshakeRequiredProcessed(t *testing.T) {
	// RA returns out_of_range (ordinary domain rejection), DEC returns
	// handshake_required (session-invalidating). The session must be invalidated
	// even though the caller sees the RA error.
	p := newCommandPort(func(cmd uint32, fields []string) (uint8, []string) {
		switch cmd {
		case mountproto.CmdMoveAxis:
			if fields[0] == "0" {
				return mountproto.ResultOutOfRange, nil
			}
			return mountproto.ResultHandshakeRequired, nil
		case mountproto.CmdMoveAxisRenew:
			return mountproto.ResultOK, []string{"0", "0"}
		default:
			return mountproto.ResultOK, nil
		}
	})
	m := newMotionMountCommand(t, p)
	if err := m.MoveAxisSpeed(0.5, 0.25); err == nil {
		t.Fatalf("MoveAxisSpeed = nil, want error")
	}
	m.mu.RLock()
	connIsNil := m.conn == nil
	m.mu.RUnlock()
	if !connIsNil {
		t.Fatalf("session not invalidated by DEC handshake_required")
	}
}

func TestStopClearsAuthorizations(t *testing.T) {
	m, p := newMotionMount(t, "13,1,0\n")
	m.mu.Lock()
	m.authID[0], m.authID[1] = 42, 43
	m.mu.Unlock()
	if err := m.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 0 || dec != 0 {
		t.Fatalf("authID not cleared: %v %v", ra, dec)
	}
	if got := p.sent(); got != "13,1\n" {
		t.Fatalf("wire = %q, want STOP", got)
	}
}

func TestObsoleteSessionCannotMutateReplacementState(t *testing.T) {
	m, _ := newMotionMount(t)
	c1 := m.conn
	c2 := replaceSession(t, m, c1)

	m.mu.Lock()
	m.authID[0], m.authID[1] = 20, 21
	m.mu.Unlock()

	// Every mutation through the obsolete client must be a no-op against c2.
	m.storeAuth(c1, 0, 0.5, 99)
	m.clearAuth(c1)
	m.applyRenewalOutcome(c1, 20, 21, mountproto.ResultInvalidAuthorization, mountproto.ResultInvalidAuthorization)
	m.ensureRenewal(c1)
	m.kickRenewal(c1)

	ra, dec := m.currentAuthIDs(c2)
	if ra != 20 || dec != 21 {
		t.Fatalf("obsolete session mutated authID = %v %v, want 20 21", ra, dec)
	}
	m.mu.RLock()
	renewalIsNil := m.renewal == nil
	m.mu.RUnlock()
	if !renewalIsNil {
		t.Fatalf("obsolete ensureRenewal installed a worker on the replacement session")
	}
}

// TestStopSerializesBehindHeldOperation verifies opMu serializes a global STOP
// behind a single in-flight round-trip (individual serialization). The compound
// AbortSlew E530 case is TestAbortSlewSerializesBeforeGlobalStop.
func TestStopSerializesBehindHeldOperation(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	p := newCommandPort(func(cmd uint32, _ []string) (uint8, []string) {
		if cmd == mountproto.CmdMoveAxis {
			once.Do(func() { close(started) })
			<-release
		}
		return mountproto.ResultOK, nil
	})
	m := newMotionMountCommand(t, p)

	moveDone := make(chan error, 1)
	go func() { moveDone <- m.MoveAxis(0, 0.5) }()
	<-started // MoveAxis holds opMu, blocked in the transport write

	stopDone := make(chan error, 1)
	go func() { stopDone <- m.Stop() }()

	// Release the held MoveAxis; the STOP serializes behind opMu and transmits only
	// after the MoveAxis round-trip completes (deterministic wire order).
	close(release)
	if err := <-moveDone; err != nil {
		t.Fatalf("MoveAxis: %v", err)
	}
	if err := <-stopDone; err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if got := p.sent(); !strings.HasPrefix(got, "10,") || !strings.Contains(got, "\n13,") {
		t.Fatalf("wire = %q, want MOVE_AXIS then STOP", got)
	}
}

// stateFields returns the 26 STATE success fields for a commandPort responder, so a
// gated concurrency regression can serve deterministic STATE responses.
func stateFields(state, maintained, moveRa, moveDec, pgRa, pgDec, posUncertain, power, opID, term int) []string {
	return []string{
		strconv.Itoa(state), "12.500000", "-33.000000",
		strconv.Itoa(maintained), strconv.Itoa(moveRa), strconv.Itoa(moveDec),
		strconv.Itoa(pgRa), strconv.Itoa(pgDec), "0",
		strconv.Itoa(posUncertain), strconv.Itoa(power), strconv.Itoa(opID),
		"0", strconv.Itoa(term), "3", "9999", "0.000000000", "0.000000000",
		"0", "2", "0.000000000", "0.000000000", "0.000000000", "0.000000000",
		"0", "0.000000000",
	}
}

// TestAbortSlewSerializesBeforeGlobalStop exercises the actual AbortSlew
// tracking-restoration sequence against a concurrent global STOP (E530): the whole
// sequence — internal STOP, post-stop STATE verification, and restoration TRACKING —
// is serialized under opMu, so the global STOP cannot interleave between the
// verified post-stop STATE and the restoration TRACKING, and no obsolete restoration
// occurs after the concurrent STOP.
func TestAbortSlewSerializesBeforeGlobalStop(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	stateCalls := 0
	p := newCommandPort(func(cmd uint32, _ []string) (uint8, []string) {
		switch cmd {
		case mountproto.CmdState:
			stateCalls++
			if stateCalls == 1 {
				// Maintained tracking with an active timed correction.
				return mountproto.ResultOK, stateFields(2, 1, 0, 0, 1, 0, 0, 1, 42, 0)
			}
			// Clean REST after STOP: same principal, "stopped" termination.
			return mountproto.ResultOK, stateFields(0, 0, 0, 0, 0, 0, 0, 1, 42, 2)
		case mountproto.CmdTracking:
			// The restoration TRACKING: AbortSlew has verified the post-stop
			// preconditions and holds opMu. Block here to hold opMu deterministically.
			once.Do(func() { close(started) })
			<-release
			return mountproto.ResultOK, nil
		default:
			return mountproto.ResultOK, nil
		}
	})
	m := newMotionMountCommand(t, p)

	abortDone := make(chan error, 1)
	go func() { abortDone <- m.AbortSlew() }()
	<-started // AbortSlew verified the post-stop STATE and is issuing the restoration TRACKING

	stopDone := make(chan error, 1)
	go func() { stopDone <- m.Stop() }()

	// Release the restoration TRACKING. The global STOP serializes behind AbortSlew's
	// opMu — held across the whole compound (internal STOP → post-stop STATE
	// verification → restoration TRACKING) — so it cannot interleave between the
	// verified post-stop STATE and the restoration TRACKING, and no obsolete
	// restoration occurs after the STOP.
	close(release)
	if err := <-abortDone; err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if err := <-stopDone; err != nil {
		t.Fatalf("Stop: %v", err)
	}

	want := "2,1\n13,2\n2,3\n6,4,0.004178074,0\n13,5\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire = %q, want %q (STOP after the full AbortSlew restoration)", got, want)
	}
}

// TestReadSucceedsDespiteCommandInvalidation verifies the corrected read path: a
// read racing a command's invalidateState acquires opMu for the whole acquisition
// lifecycle (re-check, fresh round-trip, publication), so it cannot observe a
// generation change and always returns a fresh snapshot — never ErrSnapshotInvalidated
// (E288 → Alpaca 1025). The started/release channels gate the command; the read's
// opMu.Lock blocks deterministically behind the command's held opMu.
func TestReadSucceedsDespiteCommandInvalidation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	p := newCommandPort(func(cmd uint32, _ []string) (uint8, []string) {
		switch cmd {
		case mountproto.CmdMoveAxis:
			once.Do(func() { close(started) })
			<-release
			return mountproto.ResultOK, nil
		case mountproto.CmdState:
			return mountproto.ResultOK, stateFields(0, 0, 0, 0, 0, 0, 0, 1, 42, 0)
		default:
			return mountproto.ResultOK, nil
		}
	})
	m := newMotionMountCommand(t, p)

	// A command holds opMu, blocked mid round-trip.
	moveDone := make(chan error, 1)
	go func() { moveDone <- m.MoveAxis(0, 0) }()
	<-started // MoveAxis holds opMu

	// A concurrent read; it blocks on opMu until the command completes.
	readDone := make(chan error, 1)
	go func() { _, err := m.Slewing(); readDone <- err }()

	// Release the command: it invalidates the snapshot, then releases opMu.
	close(release)
	if err := <-moveDone; err != nil {
		t.Fatalf("MoveAxis: %v", err)
	}

	// The read acquires opMu, performs a fresh acquisition, and succeeds.
	if err := <-readDone; err != nil {
		t.Fatalf("Slewing = %v, want a fresh snapshot (no ErrSnapshotInvalidated)", err)
	}
}

// TestCacheHitIndependentOfOpMu verifies the corrected fast path: a valid cache hit
// returns without acquiring opMu, so it completes even while a command holds opMu.
func TestCacheHitIndependentOfOpMu(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	p := newCommandPort(func(cmd uint32, _ []string) (uint8, []string) {
		switch cmd {
		case mountproto.CmdMoveAxis:
			once.Do(func() { close(started) })
			<-release
			return mountproto.ResultOK, nil
		default:
			return mountproto.ResultOK, stateFields(0, 0, 0, 0, 0, 0, 0, 1, 42, 0)
		}
	})
	m := newMotionMountCommand(t, p)

	// Fill the cache with a fresh snapshot.
	if _, err := m.Slewing(); err != nil {
		t.Fatalf("Slewing: %v", err)
	}

	// Hold opMu with a gated command.
	moveDone := make(chan error, 1)
	go func() { moveDone <- m.MoveAxis(0, 0) }()
	<-started // MoveAxis holds opMu

	// A valid cache hit must return without blocking on opMu. The bounded select
	// detects an incorrect opMu acquisition (which would hang otherwise).
	readDone := make(chan error, 1)
	go func() { _, err := m.Slewing(); readDone <- err }()
	select {
	case err := <-readDone:
		if err != nil {
			t.Fatalf("cache hit: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cache hit acquired opMu (blocked behind the held command)")
	}

	close(release)
	if err := <-moveDone; err != nil {
		t.Fatalf("MoveAxis: %v", err)
	}
}
