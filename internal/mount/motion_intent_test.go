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
	if uint32(cmd) == mountproto.CmdMoveAxisRenew {
		select {
		case p.renewSeen <- struct{}{}:
		default:
		}
	}
	result, respFields := p.respond(uint32(cmd), parts[2:])
	resp := []string{parts[0], parts[1], strconv.Itoa(int(result))}
	resp = append(resp, respFields...)
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.responses = append(p.responses, strings.Join(resp, ",")+"\n")
	p.mu.Unlock()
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

func (p *commandPort) Close() error { p.once.Do(func() { close(p.closeCh) }); return nil }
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

func TestCaptureMotionIntentRejectsWhileStopPending(t *testing.T) {
	m, _ := newMotionMount(t)
	m.mu.Lock()
	m.stopPendingCount = 1
	m.mu.Unlock()
	if _, err := m.captureMotionIntent(); err != errIntentInvalidated {
		t.Fatalf("captureMotionIntent = %v, want errIntentInvalidated", err)
	}
}

func TestStoreAuthPublishesAndCancels(t *testing.T) {
	m, _ := newMotionMount(t)
	c := m.conn

	m.storeAuth(c, 0, 0.5)(&proto.CSVResponse{ID: 10, Result: mountproto.ResultOK})
	if got := m.authID[0]; got != 10 {
		t.Fatalf("authID[0] after publish = %d, want 10", got)
	}
	// A non-OK response must not publish.
	m.storeAuth(c, 0, 0.7)(&proto.CSVResponse{ID: 11, Result: mountproto.ResultOutOfRange})
	if got := m.authID[0]; got != 10 {
		t.Fatalf("authID[0] after rejected publish = %d, want 10", got)
	}
	// A wrong-arity OK response must not publish.
	m.storeAuth(c, 0, 0.8)(&proto.CSVResponse{ID: 12, Result: mountproto.ResultOK, Fields: []string{"x"}})
	if got := m.authID[0]; got != 10 {
		t.Fatalf("authID[0] after wrong-arity publish = %d, want 10", got)
	}
	// A malformed response must not publish.
	m.storeAuth(c, 0, 0.9)(&proto.CSVResponse{ID: 13, Result: mountproto.ResultOK, Malformed: true})
	if got := m.authID[0]; got != 10 {
		t.Fatalf("authID[0] after malformed publish = %d, want 10", got)
	}
	// Cancellation clears only that axis.
	m.storeAuth(c, 0, 0)(&proto.CSVResponse{ID: 14, Result: mountproto.ResultOK})
	if got := m.authID[0]; got != 0 {
		t.Fatalf("authID[0] after cancel = %d, want 0", got)
	}
}

func TestClearAuthClearsBothAxes(t *testing.T) {
	m, _ := newMotionMount(t)
	c := m.conn
	m.mu.Lock()
	m.authID[0], m.authID[1] = 5, 6
	m.mu.Unlock()
	m.clearAuth(c)(&proto.CSVResponse{Result: mountproto.ResultOK})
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
	// and must clear. Both fields are 13 (INVALID_AUTHORIZATION).
	m.applyRenewalOutcome(c, 9, 20, &proto.CSVResponse{Result: mountproto.ResultOK, Fields: []string{"13", "13"}})
	if m.authID[0] != 10 || m.authID[1] != 0 {
		t.Fatalf("after compare-and-apply: authID = %v %v, want 10 0", m.authID[0], m.authID[1])
	}
}

func TestApplyRenewalOutcomeRejectsInvalidFields(t *testing.T) {
	m, _ := newMotionMount(t)
	c := m.conn
	m.mu.Lock()
	m.authID[0] = 10
	m.mu.Unlock()
	// An invalid typed field (99 is not 0/13) must not clear.
	m.applyRenewalOutcome(c, 10, 0, &proto.CSVResponse{Result: mountproto.ResultOK, Fields: []string{"99", "0"}})
	if m.authID[0] != 10 {
		t.Fatalf("invalid outcome field cleared authID = %d, want 10", m.authID[0])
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

func TestRenewWorkerSkipsWhileStopPending(t *testing.T) {
	m, p := newMotionMount(t, "11,1,0,0,0\n")
	c := m.conn
	m.mu.Lock()
	m.authID[0], m.authID[1] = 7, 9
	m.stopPendingCount = 1
	m.mu.Unlock()
	w := &renewalWorker{c: c}
	w.renew(m)
	if got := p.sent(); got != "" {
		t.Fatalf("wire = %q, want no renewal while STOP pending", got)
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

func TestStopClearsAuthorizationsAndGate(t *testing.T) {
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
	m.mu.RLock()
	count := m.stopPendingCount
	m.mu.RUnlock()
	if count != 0 {
		t.Fatalf("stopPendingCount = %d, want 0", count)
	}
	if got := p.sent(); got != "13,1\n" {
		t.Fatalf("wire = %q, want STOP", got)
	}
}

func TestMoveAxisRejectedWhileStopPending(t *testing.T) {
	m, p := newMotionMount(t, "10,1,0\n")
	m.mu.Lock()
	m.stopPendingCount = 1
	m.mu.Unlock()
	if err := m.MoveAxis(0, 0.5); err != errIntentInvalidated {
		t.Fatalf("MoveAxis = %v, want errIntentInvalidated", err)
	}
	if got := p.sent(); got != "" {
		t.Fatalf("wire = %q, want no movement while STOP pending", got)
	}
}

func TestAbortSlewInternalStopCarriesPredicate(t *testing.T) {
	m, p := newMotionMount(t)
	cap, err := m.captureMotionIntent()
	if err != nil {
		t.Fatalf("captureMotionIntent: %v", err)
	}
	m.beginInvalidation(cap.c)
	if err := cap.c.Stop(mountproto.RequestHooks{
		Admit:      m.admissionHook(cap.c, cap.epoch),
		OnResponse: m.clearAuth(cap.c),
	}); err != errIntentInvalidated {
		t.Fatalf("Stop = %v, want errIntentInvalidated (obsolete intent vetoed)", err)
	}
	if got := p.sent(); got != "" {
		t.Fatalf("wire = %q, want no STOP after invalidation", got)
	}
}

func TestObsoleteSessionCannotMutateReplacementState(t *testing.T) {
	m, _ := newMotionMount(t)
	c1 := m.conn
	c2 := replaceSession(t, m, c1)

	m.mu.Lock()
	m.authID[0], m.authID[1] = 20, 21
	m.stopPendingCount = 3
	// A controlled replacement-session worker (no background goroutine).
	w2 := &renewalWorker{c: c2, stopCh: make(chan struct{}), kickCh: make(chan struct{}, 1)}
	m.renewal = w2
	epochBefore := m.intentEpoch.Load()
	m.mu.Unlock()

	// Every mutation through the obsolete client must be a no-op against c2.
	m.storeAuth(c1, 0, 0.5)(&proto.CSVResponse{ID: 99, Result: mountproto.ResultOK})
	m.clearAuth(c1)(&proto.CSVResponse{Result: mountproto.ResultOK})
	// Reused transaction id: c1's sent ids equal c2's stored ids, but the session
	// identity check must still prevent the clear.
	m.applyRenewalOutcome(c1, 20, 21, &proto.CSVResponse{Result: mountproto.ResultOK, Fields: []string{"13", "13"}})
	m.finishStop(c1)
	if m.beginInvalidation(c1) {
		t.Fatalf("obsolete beginInvalidation acted on the replacement session")
	}
	m.ensureRenewal(c1)
	m.kickRenewal(c1)

	// Synchronized observations.
	ra, dec := m.currentAuthIDs(c2)
	m.mu.RLock()
	count := m.stopPendingCount
	epochNow := m.intentEpoch.Load()
	renewalIsW2 := m.renewal == w2
	stopClosed := false
	select {
	case <-w2.stopCh:
		stopClosed = true
	default:
	}
	kickSignaled := false
	select {
	case <-w2.kickCh:
		kickSignaled = true
	default:
	}
	m.mu.RUnlock()

	if ra != 20 || dec != 21 {
		t.Fatalf("obsolete session mutated authID = %v %v, want 20 21", ra, dec)
	}
	if count != 3 {
		t.Fatalf("obsolete session decremented stopPendingCount = %d, want 3", count)
	}
	if epochNow != epochBefore {
		t.Fatalf("obsolete session advanced intent epoch")
	}
	if !renewalIsW2 {
		t.Fatalf("obsolete ensureRenewal replaced the replacement worker")
	}
	if stopClosed {
		t.Fatalf("obsolete operation signaled the replacement worker's stop channel")
	}
	if kickSignaled {
		t.Fatalf("obsolete operation signaled the replacement worker's kick channel")
	}
}
