package fan

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/fanproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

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
// request is sent, so a test can coordinate a late response deterministically
// (no sleeps).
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

// FAN06: a late success from an obsolete client must not publish an obsolete
// snapshot as current after a replacement session is installed.
func TestStaleSnapshotRejected(t *testing.T) {
	pA := newDelayedPort("2,1,0,12345,1,1,100,100,2200,1,22.50,1,0,0,0\n")
	cA := &fanproto.Client{CSVClient: proto.NewCSVClient(pA, "fake", time.Second)}
	cB := &fanproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	f := &Fan{conn: cA, bootID: 12345, bootIDSet: true, speedMin: 1, speedMax: 100, rpmMin: 450, rpmMax: 2200, state: statecache.New[*fanproto.StateResponse]()}

	errCh := make(chan error, 1)
	go func() {
		_, err := f.FanPower()
		errCh <- err
	}()

	// The request has been written; the read is in flight.
	<-pA.written

	// Install a replacement session.
	f.mu.Lock()
	f.conn = cB
	f.mu.Unlock()

	// Release the stale response from the obsolete client.
	close(pA.release)

	select {
	case err := <-errCh:
		if !errors.Is(err, errNotConnected) {
			t.Fatalf("stale snapshot accepted: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read did not return after the stale response")
	}

	if f.conn != cB {
		t.Fatal("replacement session was not preserved")
	}
}

// newTestFan constructs a connected fan model over a scripted port whose
// responses follow. It mirrors the connect-time state the model would hold after
// a successful handshake + capabilities read (boot_id 12345, the nominal speed
// and RPM limits). The client is closed via t.Cleanup (FAN09).
func newTestFan(t *testing.T, responses ...string) *Fan {
	t.Helper()
	p := newScriptedPort(responses...)
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	return &Fan{
		conn:      c,
		bootID:    12345,
		bootIDSet: true,
		speedMin:  1,
		speedMax:  100,
		rpmMin:    450,
		rpmMax:    2200,
		state:     statecache.New[*fanproto.StateResponse](),
	}
}

// TestStatusAUD03Policy verifies the owner-approved compatibility policy:
// Status.Power and FanView.PowerOK are placeholders (false), Status.Health is the
// reconstructed "ok", and FanView.Power is the actual relay state.
func TestStatusAUD03Policy(t *testing.T) {
	f := newTestFan(t, "2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n")
	st := f.Status()
	if !st.Detected {
		t.Fatal("not detected")
	}
	if st.Power {
		t.Errorf("Status.Power = true, want false (AUD03 placeholder)")
	}
	if st.Health != "ok" {
		t.Errorf("Status.Health = %q, want ok (reconstructed)", st.Health)
	}
	if st.Fan.PowerOK {
		t.Errorf("Fan.PowerOK = true, want false (AUD03 placeholder)")
	}
	if !st.Fan.Power {
		t.Errorf("Fan.Power = false, want true (actual relay state)")
	}
	if st.Fan.Mode != "auto" || st.Fan.Speed != 100 || st.Fan.ManualSpeed != 60 || *st.Fan.RPM != 2200 {
		t.Errorf("bad fan view: %+v", st.Fan)
	}
	if st.Mirror.MirrorC == nil || *st.Mirror.MirrorC != 22.50 {
		t.Errorf("bad mirror view: %+v", st.Mirror)
	}
	if st.BootID != "00003039" { // 12345 = 0x3039, 8-hex
		t.Errorf("BootID = %q, want 00003039", st.BootID)
	}
}

// TestStatusMirrorUnavailable verifies an unavailable mirror temperature is nil,
// never a fabricated zero.
func TestStatusMirrorUnavailable(t *testing.T) {
	f := newTestFan(t, "2,1,0,12345,1,1,100,60,2200,0,0.00,0,0,0,0\n")
	st := f.Status()
	if st.Mirror.MirrorC != nil {
		t.Errorf("MirrorC = %v, want nil (unavailable)", *st.Mirror.MirrorC)
	}
}

// TestMirrorTemperatureDistinguishesValidZero proves a valid 0 °C reading is
// distinguishable from an unavailable measurement.
func TestMirrorTemperatureDistinguishesValidZero(t *testing.T) {
	f := newTestFan(t, "2,1,0,12345,1,1,100,100,2200,1,0.00,1,0,0,0\n")
	v, err := f.MirrorTemperature()
	if err != nil || v != 0 {
		t.Fatalf("valid zero = %v, %v; want 0, nil", v, err)
	}

	f2 := newTestFan(t, "2,1,0,12345,1,1,100,100,2200,0,0.00,0,0,0,0\n")
	if _, err := f2.MirrorTemperature(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unavailable = %v, want ErrUnavailable", err)
	}
}

// TestFetchStateDetectsRestart verifies a changed boot_id invalidates the session.
func TestFetchStateDetectsRestart(t *testing.T) {
	f := newTestFan(t, "2,1,0,99999,1,1,100,100,2200,1,22.50,1,0,0,0\n")
	if _, err := f.FanPower(); !errors.Is(err, statecache.ErrInvalidated) {
		t.Fatalf("want ErrInvalidated on restart, got %v", err)
	}
	if f.IsConnected() {
		t.Fatal("fan still connected after a boot_id change")
	}
}

// TestCapabilityGetters verifies the firmware-declared limits are cached and
// exposed (D6), used by the Alpaca Switch channel bounds.
func TestCapabilityGetters(t *testing.T) {
	f := newTestFan(t)
	if f.SpeedMin() != 1 || f.SpeedMax() != 100 || f.RpmMin() != 450 || f.RpmMax() != 2200 {
		t.Fatalf("bad caps: %d %d %d %d", f.SpeedMin(), f.SpeedMax(), f.RpmMin(), f.RpmMax())
	}
}

// TestFanSpeedVsManualSpeed verifies the effective speed and the configured
// manual speed are kept distinct (AUTO: effective is the AUTO user speed, while
// manual_speed is the remembered value).
func TestFanSpeedVsManualSpeed(t *testing.T) {
	f := newTestFan(t,
		"2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n",
		"2,2,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n",
	)
	eff, err := f.FanSpeed()
	if err != nil || eff != 100 {
		t.Fatalf("effective speed = %d, %v; want 100", eff, err)
	}
	manual, err := f.FanManualSpeed()
	if err != nil || manual != 60 {
		t.Fatalf("manual speed = %d, %v; want 60", manual, err)
	}
}

// FAN07: a speed outside the firmware-declared range is rejected locally as
// OUT_OF_RANGE, without a serial round trip.
func TestSetFanSpeedOutOfRange(t *testing.T) {
	f := newTestFan(t)
	err := f.SetFanSpeed(200)
	var pe *fanproto.Error
	if !errors.As(err, &pe) || pe.Code != fanproto.ResultOutOfRange {
		t.Fatalf("want OUT_OF_RANGE, got %v", err)
	}
}

// FAN07: a valid speed is transmitted.
func TestSetFanSpeedValidTransmitted(t *testing.T) {
	f := newTestFan(t, "5,1,0\n")
	if err := f.SetFanSpeed(80); err != nil {
		t.Fatalf("valid speed rejected: %v", err)
	}
}

// FAN06: HANDSHAKE_REQUIRED invalidates the session. With the shared STATE cache
// the in-flight acquisition is invalidated by the session loss, so the consumer
// receives statecache.ErrInvalidated and the session is gone.
func TestHandshakeRequiredInvalidates(t *testing.T) {
	f := newTestFan(t, "2,1,2\n")
	if _, err := f.FanPower(); !errors.Is(err, statecache.ErrInvalidated) {
		t.Fatalf("want ErrInvalidated on HANDSHAKE_REQUIRED, got %v", err)
	}
	if f.IsConnected() {
		t.Fatal("fan still connected after HANDSHAKE_REQUIRED")
	}
}

// FAN06: disconnecting an obsolete client must not clear the current session.
func TestObsoleteClientDisconnectDoesNotModifySession(t *testing.T) {
	cA := &fanproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	cB := &fanproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	f := &Fan{conn: cB, bootID: 999, bootIDSet: true, speedMin: 1, speedMax: 100, rpmMin: 450, rpmMax: 2200, state: statecache.New[*fanproto.StateResponse]()}
	f.disconnect(cA)
	if f.conn != cB {
		t.Fatal("disconnecting an obsolete client cleared the current session")
	}
	if f.SpeedMax() != 100 {
		t.Fatal("obsolete-client disconnect cleared the current capabilities")
	}
}

// FAN06: a boot_id mismatch clears the session state atomically, including the
// cached capabilities.
func TestFetchStateDetectsRestartClearsCaps(t *testing.T) {
	f := newTestFan(t, "2,1,0,99999,1,1,100,100,2200,1,22.50,1,0,0,0\n")
	if _, err := f.FanPower(); !errors.Is(err, statecache.ErrInvalidated) {
		t.Fatalf("want ErrInvalidated on restart, got %v", err)
	}
	if f.SpeedMax() != 0 || f.RpmMax() != 0 {
		t.Fatalf("caps not cleared on restart: %d %d", f.SpeedMax(), f.RpmMax())
	}
}

// FAN07: a disconnected model returns NotConnected for an otherwise valid speed,
// before any capability or representation check.
func TestSetFanSpeedDisconnected(t *testing.T) {
	f := &Fan{}
	if err := f.SetFanSpeed(80); !errors.Is(err, errNotConnected) {
		t.Fatalf("want errNotConnected, got %v", err)
	}
}

// FAN07: representation and capability-range errors are distinguished, and
// rejected requests are not transmitted.
func TestSetFanSpeedErrorPrecedence(t *testing.T) {
	f := newTestFan(t) // caps speedMin=1, speedMax=100
	var pe *fanproto.Error

	if err := f.SetFanSpeed(-1); !errors.As(err, &pe) || pe.Code != fanproto.ResultInvalidRequest {
		t.Fatalf("negative: want INVALID_REQUEST, got %v", err)
	}
	if err := f.SetFanSpeed(1 << 40); !errors.As(err, &pe) || pe.Code != fanproto.ResultInvalidRequest {
		t.Fatalf("over-u32: want INVALID_REQUEST, got %v", err)
	}
	if err := f.SetFanSpeed(0); !errors.As(err, &pe) || pe.Code != fanproto.ResultOutOfRange {
		t.Fatalf("zero: want OUT_OF_RANGE, got %v", err)
	}
	if err := f.SetFanSpeed(101); !errors.As(err, &pe) || pe.Code != fanproto.ResultOutOfRange {
		t.Fatalf("above max: want OUT_OF_RANGE, got %v", err)
	}
}

// FAN05: the full initialization sequence (CAPABILITIES + CONFIG_GET + STATE)
// publishes a session only when complete and consistent.
func TestInitSession(t *testing.T) {
	p := newScriptedPort(
		"1,1,0,FAN,1,100,450,2200,15\n",              // CAPABILITIES (id 1)
		"3,2,0,0\n",                                  // CONFIG_GET (id 2)
		"2,3,0,0,1,1,100,100,2200,1,22.50,1,0,0,0\n", // STATE (id 3, boot_id 0)
	)
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{}
	if err := f.initSession(c); err != nil {
		t.Fatalf("init: %v", err)
	}
	if f.conn != c || f.bootID != 0 || !f.bootIDSet {
		t.Fatalf("session not published: conn=%p boot=%d set=%v", f.conn, f.bootID, f.bootIDSet)
	}
	if f.SpeedMax() != 100 || f.RpmMax() != 2200 {
		t.Fatalf("caps not cached: %d %d", f.SpeedMax(), f.RpmMax())
	}
}

func TestInitSessionCapabilitiesFailure(t *testing.T) {
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort("1,1,1\n"), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{}
	if err := f.initSession(c); err == nil {
		t.Fatal("want error on capabilities failure")
	}
	if f.conn != nil {
		t.Fatal("session published despite capabilities failure")
	}
}

func TestInitSessionConfigFailure(t *testing.T) {
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort("1,1,0,FAN,1,100,450,2200,15\n", "3,2,1\n"), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{}
	if err := f.initSession(c); err == nil {
		t.Fatal("want error on config failure")
	}
	if f.conn != nil {
		t.Fatal("session published despite config failure")
	}
}

func TestInitSessionBootIDMismatch(t *testing.T) {
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(
		"1,1,0,FAN,1,100,450,2200,15\n", "3,2,0,0\n",
		"2,3,0,999,1,1,100,100,2200,1,22.50,1,0,0,0\n",
	), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{}
	if err := f.initSession(c); err == nil {
		t.Fatal("want error on boot_id mismatch")
	}
	if f.conn != nil {
		t.Fatal("session published despite boot_id mismatch")
	}
}

// FAN06-B: after a restart is detected, a queued request on an already-acquired
// obsolete client must not transmit a new wire request.
func TestRestartPreventsSubsequentTransmit(t *testing.T) {
	p := newScriptedPort("2,1,0,99999,1,1,100,100,2200,1,22.50,1,0,0,0\n")
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{conn: c, bootID: 12345, bootIDSet: true, speedMin: 1, speedMax: 100, rpmMin: 450, rpmMax: 2200, state: statecache.New[*fanproto.StateResponse]()}

	if _, err := f.FanPower(); !errors.Is(err, statecache.ErrInvalidated) {
		t.Fatalf("want ErrInvalidated on restart, got %v", err)
	}

	// The obsolete client must not transmit a new request after invalidation.
	if err := c.SetMode("off"); err == nil {
		t.Fatal("expected an error on the invalidated client")
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("obsolete client transmitted after invalidation: %q", got)
	}
}

// FAN06-B: a STATE read returning a changed boot_id while a write is queued must
// not allow the queued write to transmit a new wire request.
func TestConcurrentBootIDMismatchBlocksQueuedWrite(t *testing.T) {
	p := newDelayedPort("2,1,0,99999,1,1,100,100,2200,1,22.50,1,0,0,0\n")
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{conn: c, bootID: 12345, bootIDSet: true, speedMin: 1, speedMax: 100, rpmMin: 450, rpmMax: 2200, state: statecache.New[*fanproto.StateResponse]()}

	readDone := make(chan error, 1)
	go func() { _, err := f.FanPower(); readDone <- err }()
	<-p.written // STATE request written; fetchState holds opMu

	writeDone := make(chan error, 1)
	go func() { writeDone <- f.SetFanMode("off") }()

	close(p.release) // release the delayed STATE (changed boot_id)

	if err := <-readDone; !errors.Is(err, statecache.ErrInvalidated) {
		t.Fatalf("read: want ErrInvalidated, got %v", err)
	}
	if err := <-writeDone; !errors.Is(err, errNotConnected) {
		t.Fatalf("write: want errNotConnected, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("queued write transmitted after invalidation: %q", got)
	}
}

// FAN06-B: a request returning HANDSHAKE_REQUIRED while a write is queued must
// invalidate the session and not allow the queued write to transmit.
func TestConcurrentHandshakeRequiredBlocksQueuedWrite(t *testing.T) {
	p := newDelayedPort("2,1,2\n")
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{conn: c, bootID: 12345, bootIDSet: true, speedMin: 1, speedMax: 100, rpmMin: 450, rpmMax: 2200, state: statecache.New[*fanproto.StateResponse]()}

	readDone := make(chan error, 1)
	go func() { _, err := f.FanPower(); readDone <- err }()
	<-p.written

	writeDone := make(chan error, 1)
	go func() { writeDone <- f.SetFanMode("off") }()

	close(p.release)

	<-readDone
	if err := <-writeDone; !errors.Is(err, errNotConnected) {
		t.Fatalf("write: want errNotConnected, got %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("queued write transmitted after HANDSHAKE_REQUIRED: %q", got)
	}
}

// FAN05: a recoverable ERROR_STATE during init does not fail the connection, and
// no stale snapshot is published as current.
func TestInitSessionErrorState(t *testing.T) {
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(
		"1,1,0,FAN,1,100,450,2200,15\n", "3,2,0,0\n", "2,3,13\n",
	), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{}
	if err := f.initSession(c); err != nil {
		t.Fatalf("ERROR_STATE should not fail init: %v", err)
	}
	if f.conn != c {
		t.Fatal("session not published despite recoverable ERROR_STATE")
	}
}

// newTestFanWithPort is newTestFan plus the scripted port, so a test can inspect
// the wire requests actually sent (e.g. count STATE reads).
func newTestFanWithPort(t *testing.T, responses ...string) (*Fan, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(responses...)
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	f := &Fan{
		conn:      c,
		bootID:    12345,
		bootIDSet: true,
		speedMin:  1,
		speedMax:  100,
		rpmMin:    450,
		rpmMax:    2200,
		state:     statecache.New[*fanproto.StateResponse](),
	}
	return f, p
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

// PERF01: multiple FAN properties share one cached STATE acquisition, including
// the Web UI status and the EAF temperature derivation (MirrorTemperature).
func TestSharedStateSnapshot(t *testing.T) {
	f, p := newTestFanWithPort(t, "2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n")
	if st := f.Status(); !st.Detected {
		t.Fatal("status not detected")
	}
	for _, read := range []func() error{
		func() error { _, err := f.FanMode(); return err },
		func() error { _, err := f.FanPower(); return err },
		func() error { _, err := f.FanSpeed(); return err },
		func() error { _, err := f.FanManualSpeed(); return err },
		func() error { _, err := f.FanRPM(); return err },
		func() error { _, err := f.MirrorTemperature(); return err },
	} {
		if err := read(); err != nil {
			t.Fatalf("property read failed: %v", err)
		}
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (shared snapshot)", got)
	}
}

// PERF01: the fixed 800 ms freshness reuses a fresh snapshot and renews an
// expired one.
func TestFixedFreshness(t *testing.T) {
	f, p := newTestFanWithPort(t,
		"2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n",
		"2,2,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n",
	)
	if _, err := f.FanMode(); err != nil {
		t.Fatal(err)
	}
	// Within the fixed freshness window the snapshot is reused.
	if _, err := f.FanMode(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (fresh snapshot reused)", got)
	}
	// After the window the snapshot expires and is renewed.
	time.Sleep(850 * time.Millisecond)
	if _, err := f.FanMode(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (expired snapshot renewed)", got)
	}
}

// PERF01: concurrent state consumers coalesce onto one acquisition.
func TestConcurrentStateCoalescing(t *testing.T) {
	f, p := newTestFanWithPort(t, "2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n")
	const n = 8
	start := make(chan struct{})
	vals := make([]bool, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			vals[i], errs[i] = f.FanPower()
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("consumer %d err = %v, want nil", i, errs[i])
		}
		if !vals[i] {
			t.Fatalf("consumer %d value = false, want true", i)
		}
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (coalesced)", got)
	}
}

// PERF01: SET_MODE does not invalidate the cached snapshot.
func TestSetModePreservesSnapshot(t *testing.T) {
	f, p := newTestFanWithPort(t,
		"2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n",
		"4,2,0\n", // SET_MODE OK
	)
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	if err := f.SetFanMode("manual"); err != nil {
		t.Fatalf("SET_MODE: %v", err)
	}
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (SET_MODE must not invalidate)", got)
	}
}

// PERF01: SET_SPEED does not invalidate the cached snapshot.
func TestSetSpeedPreservesSnapshot(t *testing.T) {
	f, p := newTestFanWithPort(t,
		"2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n",
		"5,2,0\n", // SET_SPEED OK
	)
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	if err := f.SetFanSpeed(80); err != nil {
		t.Fatalf("SET_SPEED: %v", err)
	}
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (SET_SPEED must not invalidate)", got)
	}
}

// PERF01: a recoverable command error (ERROR_STATE) preserves the cached snapshot
// while the session remains valid. A genuinely ambiguous outcome (a transport
// timeout) necessarily invalidates the transport — proto.CSVClient's roundTrip
// calls fail on timeout, closing the connection — so it is a session loss, not a
// command-preserving case.
func TestRecoverableCommandErrorPreservesSnapshot(t *testing.T) {
	f, p := newTestFanWithPort(t,
		"2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n",
		"4,2,13\n", // SET_MODE → ERROR_STATE (recoverable, not a session loss)
	)
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	if err := f.SetFanMode("manual"); err == nil {
		t.Fatal("want ERROR_STATE from SET_MODE")
	}
	if !f.IsConnected() {
		t.Fatal("fan disconnected on a recoverable command error")
	}
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (command error must not invalidate)", got)
	}
}

// PERF01: session loss invalidates the cache, so the old snapshot is not reused.
func TestSessionLossInvalidatesCache(t *testing.T) {
	f, _ := newTestFanWithPort(t, "2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n")
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	f.Disconnect()
	if _, err := f.FanPower(); !errors.Is(err, errNotConnected) {
		t.Fatalf("want errNotConnected after disconnect, got %v", err)
	}
}

// PERF01: reconnection must not reuse the previous session's cached snapshot.
func TestReconnectPreventsReuse(t *testing.T) {
	p1 := newScriptedPort("2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n")
	c1 := &fanproto.Client{CSVClient: proto.NewCSVClient(p1, "fake", time.Second)}
	f := &Fan{conn: c1, bootID: 12345, bootIDSet: true, speedMin: 1, speedMax: 100, rpmMin: 450, rpmMax: 2200, state: statecache.New[*fanproto.StateResponse]()}
	t.Cleanup(func() { c1.Close() })
	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	f.Disconnect()

	p2 := newScriptedPort("2,1,0,99999,1,1,100,60,2200,1,22.50,1,0,0,0\n")
	c2 := &fanproto.Client{CSVClient: proto.NewCSVClient(p2, "fake", time.Second)}
	t.Cleanup(func() { c2.Close() })
	f.mu.Lock()
	f.conn = c2
	f.bootID = 99999
	f.bootIDSet = true
	f.speedMin, f.speedMax, f.rpmMin, f.rpmMax = 1, 100, 450, 2200
	f.mu.Unlock()

	if _, err := f.FanPower(); err != nil {
		t.Fatal(err)
	}
	if got := p2.sent(); !strings.HasPrefix(got, "2,1\n") {
		t.Fatalf("reconnect did not trigger a fresh STATE read: %q", got)
	}
}

// PERF01: an in-flight acquisition invalidated by a session loss is not returned.
func TestInFlightInvalidation(t *testing.T) {
	p := newDelayedPort("2,1,0,12345,1,1,100,60,2200,1,22.50,1,0,0,0\n")
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	f := &Fan{conn: c, bootID: 12345, bootIDSet: true, speedMin: 1, speedMax: 100, rpmMin: 450, rpmMax: 2200, state: statecache.New[*fanproto.StateResponse]()}
	t.Cleanup(func() { c.Close() })

	done := make(chan error, 1)
	go func() { _, err := f.FanPower(); done <- err }()
	<-p.written // the STATE request is in flight

	f.disconnect(c) // invalidate the session mid-acquisition

	close(p.release)

	if err := <-done; !errors.Is(err, statecache.ErrInvalidated) {
		t.Fatalf("in-flight invalidation: got %v, want ErrInvalidated", err)
	}
}

// PERF01: a recoverable STATE error propagates without invalidating the session.
func TestAcquisitionErrorPropagation(t *testing.T) {
	f, _ := newTestFanWithPort(t, "2,1,13\n") // STATE → ERROR_STATE
	_, err := f.FanPower()
	var pe *fanproto.Error
	if !errors.As(err, &pe) || pe.Code != fanproto.ResultErrorState {
		t.Fatalf("want ERROR_STATE, got %v", err)
	}
	if !f.IsConnected() {
		t.Fatal("fan disconnected on a recoverable STATE error")
	}
}
