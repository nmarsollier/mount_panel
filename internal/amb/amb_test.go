package amb

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/ambproto"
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

// gatedPort returns scripted lines in order but gates the first Read until gate
// is closed, and signals the first Write. It lets a test deterministically
// overlap two serialized operations without sleeps.
type gatedPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	respCh  chan struct{}
	gate    chan struct{}
	onceW   sync.Once
	firstW  chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newGatedPort(lines ...string) *gatedPort {
	return &gatedPort{
		lines:   lines,
		respCh:  make(chan struct{}, 1),
		gate:    make(chan struct{}),
		firstW:  make(chan struct{}),
		closeCh: make(chan struct{}),
	}
}

func (p *gatedPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
	p.mu.Lock()
	if p.idx == 0 {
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

func (p *gatedPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	p.onceW.Do(func() { close(p.firstW) })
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
func (p *gatedPort) SetMode(*serial.Mode) error         { return nil }
func (p *gatedPort) Drain() error                       { return nil }
func (p *gatedPort) ResetInputBuffer() error            { return nil }
func (p *gatedPort) ResetOutputBuffer() error           { return nil }
func (p *gatedPort) SetDTR(bool) error                  { return nil }
func (p *gatedPort) SetRTS(bool) error                  { return nil }
func (p *gatedPort) SetReadTimeout(time.Duration) error { return nil }
func (p *gatedPort) Break(time.Duration) error          { return nil }
func (p *gatedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// healthy device/environment/vibration/orientation responses for a full Status
// read (ids 1..4, boot_id 12345).
const (
	devResp = "2,1,0,0,0,0,12345\n"
	envResp = "3,2,0,0,1,18.42,55.10,9.31\n"
	vibResp = "4,3,0,0,1,100,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n"
	oriResp = "5,4,0,0,-20.70,41.41,-0.353,0.661,0.662\n"
)

// newTestAmb constructs a connected amb model over a scripted port whose
// responses follow. It mirrors the connect-time state the model would hold after
// a successful handshake + STATE_DEVICE read (boot_id 12345). The client is
// closed via t.Cleanup.
func newTestAmb(t *testing.T, responses ...string) *Amb {
	t.Helper()
	p := newScriptedPort(responses...)
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	return NewForTest(c, 12345)
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// TestStatusMapping verifies a full healthy Status read maps every field to the
// external view: health strings, boot_id 8-hex, nil-vs-value environment,
// velocity µm/s → mm/s, iso_zone letter, and one history sample.
func TestStatusMapping(t *testing.T) {
	a := newTestAmb(t, devResp, envResp, vibResp, oriResp)
	st := a.Status()

	if !st.Detected {
		t.Fatal("not detected")
	}
	if st.BootID != "00003039" { // 12345 = 0x3039
		t.Errorf("BootID = %q, want 00003039", st.BootID)
	}
	if st.Health != "ok" || st.SensorHealth != "ok" {
		t.Errorf("health = %q/%q, want ok/ok", st.Health, st.SensorHealth)
	}

	if st.Environment.Error != nil || *st.Environment.AmbientC != 18.42 ||
		*st.Environment.HumidityPct != 55.10 || *st.Environment.DewPointC != 9.31 {
		t.Errorf("bad environment view: %+v", st.Environment)
	}

	if st.Vibration.Error != nil || *st.Vibration.RmsTotal != 4.130 ||
		*st.Vibration.AccelPeakTotal != 16.300 ||
		!near(*st.Vibration.VelRmsTotal, 0.6809) || !near(*st.Vibration.VelPeakTotal, 2.6008) ||
		st.Vibration.IsoZone == nil || *st.Vibration.IsoZone != "A" {
		t.Errorf("bad vibration view: %+v", st.Vibration)
	}

	if st.Orientation.Error != nil || *st.Orientation.PitchDeg != -20.70 ||
		*st.Orientation.RollDeg != 41.41 || *st.Orientation.AxG != -0.353 {
		t.Errorf("bad orientation view: %+v", st.Orientation)
	}

	if h := a.VibrationHistory(); h.Stats.Count != 1 {
		t.Errorf("history count = %d, want 1", h.Stats.Count)
	}
}

// TestStatusDisconnected verifies a zero snapshot when the module is down.
func TestStatusDisconnected(t *testing.T) {
	a := &Amb{stateDevice: statecache.New[*ambproto.DeviceResponse](), stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](), stateVibration: statecache.New[*ambproto.VibrationResponse](), stateOrientation: statecache.New[*ambproto.OrientationResponse]()}
	st := a.Status()
	if st.Detected || st.Health != "unknown" {
		t.Errorf("disconnected status not zero: %+v", st)
	}
}

// TestStatusAbsentEnvironment verifies an absent sensor maps to nil metrics and
// the "SENSOR_ABSENT" error string, never a fabricated zero.
func TestStatusAbsentEnvironment(t *testing.T) {
	a := newTestAmb(t, devResp, "3,2,0,1,0,0.00,0.00,0.00\n",
		"4,3,0,1,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n", oriResp)
	st := a.Status()
	if st.Environment.Error == nil || *st.Environment.Error != "SENSOR_ABSENT" {
		t.Errorf("env error = %v, want SENSOR_ABSENT", st.Environment.Error)
	}
	if st.Environment.AmbientC != nil || st.Environment.HumidityPct != nil || st.Environment.DewPointC != nil {
		t.Errorf("absent sensor fabricated a reading: %+v", st.Environment)
	}
	if st.Vibration.Error == nil || *st.Vibration.Error != "SENSOR_ABSENT" {
		t.Errorf("vib error = %v, want SENSOR_ABSENT", st.Vibration.Error)
	}
	if st.Vibration.VelRmsTotal != nil {
		t.Errorf("absent accelerometer fabricated a reading: %+v", st.Vibration)
	}
	// No sample appended for an unavailable reading.
	if h := a.VibrationHistory(); h.Stats.Count != 0 {
		t.Errorf("history count = %d, want 0", h.Stats.Count)
	}
}

// TestStatusDetectsRestart verifies a changed boot_id invalidates the session
// and clears the vibration history.
func TestStatusDetectsRestart(t *testing.T) {
	a := newTestAmb(t, "2,1,0,0,0,0,99999\n")
	a.mu.Lock()
	a.history = []VibrationSample{{TsMs: 1000, VelRms: 0.5}}
	a.mu.Unlock()

	st := a.Status()
	if st.Detected {
		t.Fatal("restart not detected")
	}
	if a.IsConnected() {
		t.Fatal("still connected after a boot_id change")
	}
	if h := a.VibrationHistory(); h.Stats.Count != 0 {
		t.Fatalf("history not cleared on restart: %d samples", h.Stats.Count)
	}
}

// TestStatusHandshakeRequiredInvalidates verifies HANDSHAKE_REQUIRED tears the
// session down.
func TestStatusHandshakeRequiredInvalidates(t *testing.T) {
	a := newTestAmb(t, "2,1,2\n")
	st := a.Status()
	if st.Detected {
		t.Fatal("still detected after HANDSHAKE_REQUIRED")
	}
	if a.IsConnected() {
		t.Fatal("still connected after HANDSHAKE_REQUIRED")
	}
}

// TestStaleSnapshotRejected verifies a late success from an obsolete client must
// not publish an obsolete snapshot as current after a replacement session is
// installed.
func TestStaleSnapshotRejected(t *testing.T) {
	pA := newDelayedPort("2,1,0,0,0,0,12345\n")
	cA := &ambproto.Client{CSVClient: proto.NewCSVClient(pA, "fake", time.Second)}
	cB := &ambproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	a := &Amb{conn: cA, bootID: 12345, bootIDSet: true, stateDevice: statecache.New[*ambproto.DeviceResponse](), stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](), stateVibration: statecache.New[*ambproto.VibrationResponse](), stateOrientation: statecache.New[*ambproto.OrientationResponse]()}

	resCh := make(chan Status, 1)
	go func() { resCh <- a.Status() }()

	<-pA.written // STATE_DEVICE written; the read is gated

	a.mu.Lock()
	a.conn = cB
	a.mu.Unlock()

	close(pA.release)

	select {
	case st := <-resCh:
		if st.Detected {
			t.Fatalf("stale snapshot accepted: %+v", st)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read did not return after the stale response")
	}
	if a.conn != cB {
		t.Fatal("replacement session was not preserved")
	}
}

// TestObsoleteClientDisconnectDoesNotModifySession verifies disconnecting an
// obsolete client must not clear the current session.
func TestObsoleteClientDisconnectDoesNotModifySession(t *testing.T) {
	cA := &ambproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	cB := &ambproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close(); cB.Close() })

	a := &Amb{conn: cB, bootID: 999, bootIDSet: true, stateDevice: statecache.New[*ambproto.DeviceResponse](), stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](), stateVibration: statecache.New[*ambproto.VibrationResponse](), stateOrientation: statecache.New[*ambproto.OrientationResponse]()}
	a.disconnect(cA)
	if a.conn != cB {
		t.Fatal("disconnecting an obsolete client cleared the current session")
	}
}

// TestAmbientTemperatureDistinguishesValidZero proves a valid 0 °C reading is
// distinguishable from an unavailable measurement.
func TestAmbientTemperatureDistinguishesValidZero(t *testing.T) {
	a := newTestAmb(t, "3,1,0,0,1,0.00,0.00,0.00\n")
	v, err := a.AmbientTemperature()
	if err != nil || v != 0 {
		t.Fatalf("valid zero = %v, %v; want 0, nil", v, err)
	}

	a2 := newTestAmb(t, "3,1,0,1,0,0.00,0.00,0.00\n")
	if _, err := a2.AmbientTemperature(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unavailable = %v, want ErrUnavailable", err)
	}
}

// TestEnvironmentReadDoesNotReadVibration verifies the Alpaca environment path
// issues only STATE_ENVIRONMENT, never STATE_VIBRATION (AUD04): it cannot
// consume an accumulation window.
func TestEnvironmentReadDoesNotReadVibration(t *testing.T) {
	p := newScriptedPort("3,1,0,0,1,18.42,55.10,9.31\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	if _, err := a.Humidity(); err != nil {
		t.Fatalf("humidity: %v", err)
	}
	if got := p.sent(); got != "3,1\n" {
		t.Fatalf("environment read issued extra reads: %q", got)
	}
}

// TestVibrationHistoryDoesNotReadWire verifies the history getter reads only the
// local buffer and issues no additional wire request.
func TestVibrationHistoryDoesNotReadWire(t *testing.T) {
	p := newScriptedPort(devResp, envResp, vibResp, oriResp)
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	a.Status()
	_ = a.VibrationHistory()
	if got := p.sent(); got != "2,1\n3,2\n4,3\n5,4\n" {
		t.Fatalf("VibrationHistory issued wire reads: %q", got)
	}
}

// TestConcurrentStatusCoalesce (AUD04/PERF01) verifies two concurrent Status
// calls coalesce onto one read cycle: with the shared caches, the second Status
// reuses the first's snapshots and issues no additional wire requests, so the
// read-and-reset STATE_VIBRATION happens once.
func TestConcurrentStatusCoalesce(t *testing.T) {
	p := newGatedPort(devResp, envResp, vibResp, oriResp)
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	resA := make(chan Status, 1)
	go func() { resA <- a.Status() }()
	<-p.firstW // A wrote STATE_DEVICE and holds the cache loader

	resB := make(chan Status, 1)
	go func() { resB <- a.Status() }()

	close(p.gate) // release A's first read

	a1 := <-resA
	b1 := <-resB
	if !a1.Detected || !b1.Detected || a1.Health != "ok" || b1.Health != "ok" {
		t.Fatalf("coalesced status wrong: %+v %+v", a1, b1)
	}

	// One read cycle (ids 1..4); the second Status coalesced and issued no reads.
	want := "2,1\n3,2\n4,3\n5,4\n"
	if got := p.sent(); got != want {
		t.Fatalf("coalesced order = %q, want %q", got, want)
	}
}

// TestDisconnectDuringBlockedRead verifies an explicit disconnect while a Status
// read is blocked unblocks the read and returns a zero snapshot without
// deadlocking or publishing a partial snapshot.
func TestDisconnectDuringBlockedRead(t *testing.T) {
	p := newDelayedPort("2,1,0,0,0,0,12345\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	resCh := make(chan Status, 1)
	go func() { resCh <- a.Status() }()
	<-p.written // STATE_DEVICE written; the read is blocked

	a.Disconnect()

	select {
	case st := <-resCh:
		if st.Detected {
			t.Fatalf("partial snapshot published after disconnect: %+v", st)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Status did not return after disconnect")
	}
	if a.IsConnected() {
		t.Fatal("still connected after disconnect")
	}
}

// TestInitSession verifies the initialization publishes a session only when the
// STATE_DEVICE boot_id agrees with the handshake identity.
func TestInitSession(t *testing.T) {
	p := newScriptedPort("2,1,0,0,0,0,0\n") // STATE_DEVICE boot_id 0
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := &Amb{stateDevice: statecache.New[*ambproto.DeviceResponse](), stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](), stateVibration: statecache.New[*ambproto.VibrationResponse](), stateOrientation: statecache.New[*ambproto.OrientationResponse]()}
	if err := a.initSession(c); err != nil {
		t.Fatalf("init: %v", err)
	}
	if a.conn != c || a.bootID != 0 || !a.bootIDSet {
		t.Fatalf("session not published: %p %d %v", a.conn, a.bootID, a.bootIDSet)
	}
}

func TestInitSessionBootIDMismatch(t *testing.T) {
	p := newScriptedPort("2,1,0,0,0,0,999\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := &Amb{stateDevice: statecache.New[*ambproto.DeviceResponse](), stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](), stateVibration: statecache.New[*ambproto.VibrationResponse](), stateOrientation: statecache.New[*ambproto.OrientationResponse]()}
	if err := a.initSession(c); err == nil {
		t.Fatal("want error on boot_id mismatch")
	}
	if a.conn != nil {
		t.Fatal("session published despite boot_id mismatch")
	}
}

// stagePort returns scripted lines in order; the read at gateIdx blocks until
// gate is closed. Every write signals writes (buffered), so a test can
// deterministically wait for the request that precedes a gated response.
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

// TestStatusHandshakeRequiredAtEveryStage (AMB-G01) verifies HANDSHAKE_REQUIRED
// from any of the four stages invalidates the session and stops the operation:
// no further command is transmitted and no snapshot is published.
func TestStatusHandshakeRequiredAtEveryStage(t *testing.T) {
	cases := []struct {
		name      string
		responses []string
		wantSent  string
	}{
		{"device", []string{"2,1,2\n"}, "2,1\n"},
		{"environment", []string{devResp, "3,2,2\n"}, "2,1\n3,2\n"},
		{"vibration", []string{devResp, envResp, "4,3,2\n"}, "2,1\n3,2\n4,3\n"},
		{"orientation", []string{devResp, envResp, vibResp, "5,4,2\n"}, "2,1\n3,2\n4,3\n5,4\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newScriptedPort(tc.responses...)
			c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
			t.Cleanup(func() { c.Close() })
			a := NewForTest(c, 12345)

			st := a.Status()
			if st.Detected {
				t.Fatalf("snapshot published after HANDSHAKE_REQUIRED at %s: %+v", tc.name, st)
			}
			if a.IsConnected() {
				t.Fatalf("still connected after HANDSHAKE_REQUIRED at %s", tc.name)
			}
			if got := p.sent(); got != tc.wantSent {
				t.Fatalf("sent = %q, want %q (no further requests after invalidation)", got, tc.wantSent)
			}
		})
	}
}

// TestClientReplacementDuringStatus (AMB-G02) verifies a client replacement
// during any later stage does not publish an obsolete snapshot, does not append
// an obsolete sample to the replacement session's history, and preserves the
// replacement session.
func TestClientReplacementDuringStatus(t *testing.T) {
	cases := []struct {
		name    string
		gateIdx int
	}{
		{"environment", 1},
		{"vibration", 2},
		{"orientation", 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newStagePort(tc.gateIdx, devResp, envResp, vibResp, oriResp)
			cA := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
			cB := &ambproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
			t.Cleanup(func() { cA.Close(); cB.Close() })
			a := &Amb{conn: cA, bootID: 12345, bootIDSet: true, stateDevice: statecache.New[*ambproto.DeviceResponse](), stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](), stateVibration: statecache.New[*ambproto.VibrationResponse](), stateOrientation: statecache.New[*ambproto.OrientationResponse]()}
			// Seed one sample to prove the obsolete read does not append on top.
			a.mu.Lock()
			a.history = []VibrationSample{{TsMs: 1000, VelRms: 0.5}}
			a.mu.Unlock()

			resCh := make(chan Status, 1)
			go func() { resCh <- a.Status() }()

			// Wait until the request preceding the gated response has been written.
			for i := 0; i <= tc.gateIdx; i++ {
				<-p.writes
			}

			a.mu.Lock()
			a.conn = cB
			a.mu.Unlock()

			close(p.gate)

			select {
			case st := <-resCh:
				if st.Detected {
					t.Fatalf("obsolete snapshot published: %+v", st)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Status did not return")
			}
			if a.conn != cB {
				t.Fatal("replacement session not preserved")
			}
			if h := a.VibrationHistory(); h.Stats.Count != 1 {
				t.Fatalf("history changed: %d samples, want 1 (obsolete read appended)", h.Stats.Count)
			}
		})
	}
}

// TestQueuedEnvironmentReadAfterRestart (AMB-G06) verifies an environment read
// queued behind a restart-detecting Status observes errNotConnected and does not
// transmit on the invalidated client.
func TestQueuedEnvironmentReadAfterRestart(t *testing.T) {
	p := newDelayedPort("2,1,0,0,0,0,99999\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := &Amb{conn: c, bootID: 12345, bootIDSet: true, stateDevice: statecache.New[*ambproto.DeviceResponse](), stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](), stateVibration: statecache.New[*ambproto.VibrationResponse](), stateOrientation: statecache.New[*ambproto.OrientationResponse]()}

	statusDone := make(chan struct{}, 1)
	go func() { a.Status(); statusDone <- struct{}{} }()
	<-p.written // STATE_DEVICE written; read gated

	envDone := make(chan error, 1)
	go func() { _, err := a.Humidity(); envDone <- err }()

	close(p.release) // release the delayed STATE_DEVICE (changed boot_id)

	<-statusDone
	if err := <-envDone; !errors.Is(err, errNotConnected) {
		t.Fatalf("queued read = %v, want errNotConnected", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("queued read transmitted after invalidation: %q", got)
	}
}

// TestTerminalTransportFailureStopsStatus (AMB-G01-B) verifies a terminal
// transport closure during a later Status stage (the reader errors, closing the
// client) stops the operation: no further command is transmitted, no partial
// snapshot is published, and the dead session is detached immediately rather
// than waiting for the asynchronous watch() teardown.
func TestTerminalTransportFailureStopsStatus(t *testing.T) {
	// The scripted port answers STATE_DEVICE, then errors on STATE_ENVIRONMENT
	// (idx >= len), which terminally closes the CSV client.
	p := newScriptedPort("2,1,0,0,0,0,12345\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	st := a.Status()

	if st.Detected {
		t.Fatalf("partial snapshot published after terminal closure: %+v", st)
	}
	if a.IsConnected() {
		t.Fatal("dead session still attached after terminal closure")
	}
	if got := p.sent(); got != "2,1\n3,2\n" {
		t.Fatalf("sent = %q, want %q (no STATE_VIBRATION/ORIENTATION after closure)", got, "2,1\n3,2\n")
	}
}

// ── PERF01 shared-cache regression tests ────────────────────────────────────

// TestFixedFreshnessAllCaches verifies all four STATE snapshots are reused
// within the fixed 800 ms window and renewed after it.
func TestFixedFreshnessAllCaches(t *testing.T) {
	p := newScriptedPort(
		devResp, envResp, vibResp, oriResp,
		"2,5,0,0,0,0,12345\n",
		"3,6,0,0,1,18.42,55.10,9.31\n",
		"4,7,0,0,1,100,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n",
		"5,8,0,0,-20.70,41.41,-0.353,0.661,0.662\n",
	)
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	if st := a.Status(); !st.Detected {
		t.Fatal("first status not detected")
	}
	if st := a.Status(); !st.Detected {
		t.Fatal("cached status not detected")
	}
	if got := p.sent(); got != "2,1\n3,2\n4,3\n5,4\n" {
		t.Fatalf("fresh window reused: %q", got)
	}

	time.Sleep(850 * time.Millisecond)
	if st := a.Status(); !st.Detected {
		t.Fatal("renewed status not detected")
	}
	want := "2,1\n3,2\n4,3\n5,4\n2,5\n3,6\n4,7\n5,8\n"
	if got := p.sent(); got != want {
		t.Fatalf("expired snapshot not renewed: got %q want %q", got, want)
	}
}

// TestSharedEnvironmentSnapshot verifies the environmental getters share one
// STATE_ENVIRONMENT acquisition.
func TestSharedEnvironmentSnapshot(t *testing.T) {
	p := newScriptedPort("3,1,0,0,1,18.42,55.10,9.31\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	if _, err := a.Humidity(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DewPoint(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AmbientTemperature(); err != nil {
		t.Fatal(err)
	}
	if got := p.sent(); got != "3,1\n" {
		t.Fatalf("environment getters issued extra reads: %q", got)
	}
}

// TestVibrationOneSamplePerAcquisition verifies exactly one history sample per
// valid acquisition and none on a cache hit.
func TestVibrationOneSamplePerAcquisition(t *testing.T) {
	a := newTestAmb(t, devResp, envResp, vibResp, oriResp)
	a.Status() // fresh acquisition: one sample
	if h := a.VibrationHistory(); h.Stats.Count != 1 {
		t.Fatalf("history count = %d, want 1", h.Stats.Count)
	}
	a.Status() // cache hit: no additional sample
	if h := a.VibrationHistory(); h.Stats.Count != 1 {
		t.Fatalf("history count = %d, want 1 (no sample on cache hit)", h.Stats.Count)
	}
}

// TestSessionLossInvalidatesAllCaches verifies a disconnect invalidates all four
// caches so no stale snapshot is reused.
func TestSessionLossInvalidatesAllCaches(t *testing.T) {
	a := newTestAmb(t, devResp, envResp, vibResp, oriResp)
	if st := a.Status(); !st.Detected {
		t.Fatal("status not detected before disconnect")
	}
	a.Disconnect()
	if st := a.Status(); st.Detected {
		t.Fatal("snapshot published after disconnect")
	}
	if a.IsConnected() {
		t.Fatal("still connected after disconnect")
	}
}

// TestReconnectPreventsReuse verifies a reconnection performs a fresh read cycle
// rather than reusing the previous session's cached snapshots.
func TestReconnectPreventsReuse(t *testing.T) {
	p1 := newScriptedPort(devResp, envResp, vibResp, oriResp)
	c1 := &ambproto.Client{CSVClient: proto.NewCSVClient(p1, "fake", time.Second)}
	t.Cleanup(func() { c1.Close() })
	a := NewForTest(c1, 12345)
	if st := a.Status(); !st.Detected {
		t.Fatal("status not detected")
	}
	a.Disconnect()

	p2 := newScriptedPort(devResp, envResp, vibResp, oriResp)
	c2 := &ambproto.Client{CSVClient: proto.NewCSVClient(p2, "fake", time.Second)}
	t.Cleanup(func() { c2.Close() })
	a.mu.Lock()
	a.conn = c2
	a.bootID = 12345
	a.bootIDSet = true
	a.mu.Unlock()

	if st := a.Status(); !st.Detected {
		t.Fatal("reconnected status not detected")
	}
	if got := p2.sent(); got != "2,1\n3,2\n4,3\n5,4\n" {
		t.Fatalf("reconnect did not trigger fresh reads: %q", got)
	}
}

// TestRecoverableErrorPropagation verifies a recoverable STATE_ENVIRONMENT error
// propagates with its specific code without invalidating the session.
func TestRecoverableErrorPropagation(t *testing.T) {
	a := newTestAmb(t, "3,1,4\n") // STATE_ENVIRONMENT → INTERNAL (recoverable)
	_, err := a.Humidity()
	var pe *ambproto.Error
	if !errors.As(err, &pe) || pe.Code != ambproto.ResultInternal {
		t.Fatalf("want INTERNAL, got %v", err)
	}
	if !a.IsConnected() {
		t.Fatal("disconnected on a recoverable INTERNAL error")
	}
}

// TestLoaderBoundToSessionRejectsReplacement (E266) verifies a loader bound to a
// session that has since been replaced returns errNotConnected without
// transmitting against the replacement session. It is deterministic: the loader
// is bound explicitly, so there is no scheduling assumption about a goroutine.
func TestLoaderBoundToSessionRejectsReplacement(t *testing.T) {
	cA := &ambproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	a := NewForTest(cA, 12345)

	pB := newScriptedPort()
	cB := &ambproto.Client{CSVClient: proto.NewCSVClient(pB, "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })
	a.mu.Lock()
	a.conn = cB
	a.mu.Unlock()

	if _, err := a.loadEnvironment(cA); !errors.Is(err, errNotConnected) {
		t.Fatalf("bound loader = %v, want errNotConnected", err)
	}
	if got := pB.sent(); got != "" {
		t.Fatalf("obsolete acquisition transmitted against the replacement: %q", got)
	}
}

// TestVibrationSampleSurvivesOrientationError (E268/E271) verifies a valid
// vibration history sample survives an independent recoverable orientation
// command error: per the partial-status contract the orientation stage is left
// absent (the command error is logged, not surfaced as a sensor error field),
// while environment and vibration remain available and no extra acquisition runs.
func TestVibrationSampleSurvivesOrientationError(t *testing.T) {
	p := newScriptedPort(devResp, envResp, vibResp, "5,4,4\n") // orientation → INTERNAL (recoverable)
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	a := NewForTest(c, 12345)

	st := a.Status()
	if !st.Detected {
		t.Fatal("not detected after a recoverable orientation error")
	}
	if st.Orientation.Error != nil || st.Orientation.PitchDeg != nil || st.Orientation.RollDeg != nil {
		t.Fatal("orientation data should be absent after a recoverable command error")
	}
	if st.Environment.AmbientC == nil || st.Vibration.RmsTotal == nil {
		t.Fatal("environment or vibration data absent")
	}
	if h := a.VibrationHistory(); h.Stats.Count != 1 {
		t.Fatalf("history count = %d, want 1", h.Stats.Count)
	}
	if got := p.sent(); got != "2,1\n3,2\n4,3\n5,4\n" {
		t.Fatalf("wire = %q, want the four STATE commands (no extra acquisition)", got)
	}
}

// TestSessionDetachInvalidatesAndReplacesCaches (E269/E272) verifies session
// detachment invalidates the previous cache instance (an in-flight acquisition is
// rejected) and replaces it with a distinct instance for the next session. The
// rejection is observed through the device API, so the session-loss invalidation
// is surfaced as the device-layer errNotConnected (E270), not the cache error.
func TestSessionDetachInvalidatesAndReplacesCaches(t *testing.T) {
	pA := newDelayedPort("3,1,0,0,1,18.42,55.10,9.31\n")
	cA := &ambproto.Client{CSVClient: proto.NewCSVClient(pA, "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	a := NewForTest(cA, 12345)

	oldEnv := a.stateEnvironment

	done := make(chan error, 1)
	go func() { _, err := a.Humidity(); done <- err }()
	<-pA.written // STATE_ENVIRONMENT in flight on the old instance

	a.Disconnect() // detach: invalidate the old instance + replace it

	if err := <-done; !errors.Is(err, errNotConnected) {
		t.Fatalf("in-flight acquisition = %v, want errNotConnected", err)
	}
	if a.stateEnvironment == oldEnv {
		t.Fatal("environment cache not replaced on detachment")
	}
}

// TestEffectiveConnection verifies the ALP20 effective-connection contract for the
// ambient module: logical intent AND physical CDC availability.
func TestEffectiveConnection(t *testing.T) {
	// Disconnected: no physical provider, no effective connection.
	if dis := NewForTest(nil, 0); dis.Connected() {
		t.Fatal("effective connection true with no provider")
	}

	// Physically connected: NewForTest treats a non-nil transport as logically
	// connected, so the effective connection is true.
	p := newScriptedPort()
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	a := NewForTest(c, 0)
	if !a.Connected() {
		t.Fatal("effective connection false with CDC up")
	}
	if err := a.SetConnected(false); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if a.Connected() {
		t.Fatal("effective connection true after disconnect")
	}
}

// TestConnectRequiresPhysical verifies a connect with no reachable module fails
// while still recording the intent.
func TestConnectRequiresPhysical(t *testing.T) {
	a := NewForTest(nil, 0)
	if err := a.SetConnected(true); err == nil {
		t.Fatal("connect succeeded without a physical provider")
	}
	if !a.connected {
		t.Fatal("intent not recorded on failed connect")
	}
	if a.Connected() {
		t.Fatal("effective connection true without physical provider")
	}
}
