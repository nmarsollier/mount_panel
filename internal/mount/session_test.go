package mount

import (
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

// csvPort returns one scripted CSV response line after each Write, then blocks
// until Close.
type csvPort struct {
	response  string
	written   string
	mu        sync.Mutex
	respCh    chan struct{}
	closeCh   chan struct{}
	closeOnce sync.Once
}

func newCSVPort(response string) *csvPort {
	return &csvPort{response: response, respCh: make(chan struct{}, 1), closeCh: make(chan struct{})}
}

func (p *csvPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
		return copy(buf, p.response), nil
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
}

func (p *csvPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = string(b)
	p.mu.Unlock()
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *csvPort) Close() error {
	p.closeOnce.Do(func() { close(p.closeCh) })
	return nil
}
func (p *csvPort) SetMode(*serial.Mode) error { return nil }
func (p *csvPort) Drain() error               { return nil }
func (p *csvPort) ResetInputBuffer() error    { return nil }
func (p *csvPort) ResetOutputBuffer() error   { return nil }
func (p *csvPort) SetDTR(bool) error          { return nil }
func (p *csvPort) SetRTS(bool) error          { return nil }
func (p *csvPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *csvPort) SetReadTimeout(time.Duration) error { return nil }
func (p *csvPort) Break(time.Duration) error          { return nil }

// newMountClient builds a mountproto client over a scripted port without a
// handshake.
func newMountClient(response string) (*mountproto.Client, *csvPort) {
	p := newCSVPort(response)
	return &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}, p
}

// queuePort serves a scripted sequence of CSV responses in order.
type queuePort struct {
	responses []string
	idx       int
	respCh    chan struct{}
	closeCh   chan struct{}
	closeOnce sync.Once
}

func newQueuePort(responses ...string) *queuePort {
	return &queuePort{
		responses: responses,
		respCh:    make(chan struct{}, len(responses)),
		closeCh:   make(chan struct{}),
	}
}

func (p *queuePort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
		resp := p.responses[p.idx]
		p.idx++
		return copy(buf, resp), nil
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
}

func (p *queuePort) Write(b []byte) (int, error) {
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}
func (p *queuePort) Close() error {
	p.closeOnce.Do(func() { close(p.closeCh) })
	return nil
}
func (p *queuePort) SetMode(*serial.Mode) error { return nil }
func (p *queuePort) Drain() error               { return nil }
func (p *queuePort) ResetInputBuffer() error    { return nil }
func (p *queuePort) ResetOutputBuffer() error   { return nil }
func (p *queuePort) SetDTR(bool) error          { return nil }
func (p *queuePort) SetRTS(bool) error          { return nil }
func (p *queuePort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *queuePort) SetReadTimeout(time.Duration) error { return nil }
func (p *queuePort) Break(time.Duration) error          { return nil }

// newQueueMountClient builds a mountproto client over a queue port.
func newQueueMountClient(responses ...string) (*mountproto.Client, *queuePort) {
	p := newQueuePort(responses...)
	return &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}, p
}

// delayedPort returns one scripted response only after the test releases it.
type delayedPort struct {
	response  string
	written   chan struct{}
	release   chan struct{}
	closeCh   chan struct{}
	once      sync.Once
	writeOnce sync.Once
	mu        sync.Mutex
	sent      bool
}

func newDelayedPort(response string) *delayedPort {
	return &delayedPort{
		response: response,
		written:  make(chan struct{}),
		release:  make(chan struct{}),
		closeCh:  make(chan struct{}),
	}
}

func (p *delayedPort) Read(buf []byte) (int, error) {
	select {
	case <-p.release:
		p.mu.Lock()
		if !p.sent {
			p.sent = true
			p.mu.Unlock()
			return copy(buf, p.response), nil
		}
		p.mu.Unlock()
		<-p.closeCh
		return 0, errors.New("port closed")
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
}

func (p *delayedPort) Write(b []byte) (int, error) {
	p.writeOnce.Do(func() { close(p.written) })
	return len(b), nil
}

func (p *delayedPort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}
func (p *delayedPort) SetMode(*serial.Mode) error { return nil }
func (p *delayedPort) Drain() error               { return nil }
func (p *delayedPort) ResetInputBuffer() error    { return nil }
func (p *delayedPort) ResetOutputBuffer() error   { return nil }
func (p *delayedPort) SetDTR(bool) error          { return nil }
func (p *delayedPort) SetRTS(bool) error          { return nil }
func (p *delayedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *delayedPort) SetReadTimeout(time.Duration) error { return nil }
func (p *delayedPort) Break(time.Duration) error          { return nil }

func TestIsHandshakeRequired(t *testing.T) {
	if !isHandshakeRequired(&mountproto.Error{Code: mountproto.ResultHandshakeRequired}) {
		t.Fatal("HANDSHAKE_REQUIRED not recognised")
	}
	if isHandshakeRequired(errors.New("not connected")) {
		t.Fatal("a plain error recognised as HANDSHAKE_REQUIRED")
	}
	if isHandshakeRequired(&mountproto.Error{Code: mountproto.ResultInvalidState}) {
		t.Fatal("INVALID_STATE recognised as HANDSHAKE_REQUIRED")
	}
}

func TestOnSessionErrorDisconnectsOnHandshakeRequired(t *testing.T) {
	c, _ := newMountClient("")
	m := &Mount{conn: c,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}
	m.onSessionError(c, &mountproto.Error{Code: mountproto.ResultHandshakeRequired})
	if m.conn != nil {
		t.Fatal("session not invalidated on HANDSHAKE_REQUIRED")
	}
}

func TestOnSessionErrorIgnoresDomainError(t *testing.T) {
	c, _ := newMountClient("")
	m := &Mount{conn: c,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}
	m.onSessionError(c, &mountproto.Error{Code: mountproto.ResultInvalidState})
	if m.conn == nil {
		t.Fatal("session invalidated on a non-handshake rejection")
	}
	c.Close()
}

func TestFetchStateDetectsRestart(t *testing.T) {
	c, _ := newMountClient(stateResp(1, 0, 0, 3)) // boot 9999
	m := &Mount{conn: c, bootID: 12345, bootIDSet: true, targetRa: 5.0, targetDec: -33.0,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	s, err := m.fetchState()
	if err == nil {
		t.Fatal("fetchState returned a successful snapshot after a restart")
	}
	if s != nil {
		t.Fatalf("fetchState returned a state after a restart: %+v", s)
	}
	if m.conn != nil {
		t.Fatal("session not invalidated after a boot_id change")
	}
	if m.connected {
		t.Fatal("logical Alpaca connectivity not revoked after a boot_id change")
	}
	if m.targetRa != 0 || m.targetDec != 0 {
		t.Fatalf("stale target not cleared: %v,%v", m.targetRa, m.targetDec)
	}
}

func TestMoveAxisMaxConsumesReportedCapability(t *testing.T) {
	cases := []struct {
		name    string
		highVel string
		want    float64
	}{
		{"below_2", "1.000000000", 1.0},
		{"at_2", "2.000000000", 2.0},
		// A capability above the historical 2.0 constant proves the duplicated Go
		// ceiling is gone: MoveAxisMax returns the firmware-reported value verbatim.
		{"above_2", "3.000000000", 3.0},
		{"zero", "0.000000000", 0.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps := "1,1,0,H300,0,90.000000,-180.000000,180.000000,-180.000000,180.000000,-100.000000,100.000000,-150.000000,150.000000,1.600000000," + tc.highVel + ",0.337500,2.700000,5.000000\n"
			c, _ := newMountClient(caps)
			defer c.Close()
			parsed, err := c.Caps()
			if err != nil {
				t.Fatalf("Caps: %v", err)
			}
			m := &Mount{conn: c, caps: parsed,
				stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

			got, err := m.MoveAxisMax()
			if err != nil {
				t.Fatalf("MoveAxisMax: %v", err)
			}
			if got != tc.want {
				t.Fatalf("MoveAxisMax = %v, want %v (the firmware-reported High velocity)", got, tc.want)
			}
		})
	}
}

func TestMoveAxisSpeedsFiltersToCapability(t *testing.T) {
	// The fourteen-preset ladder (2x..4096x sidereal ≈ 0.008..17.11 deg/s plus the
	// fixed 2/2.5/3/3.5/4 deg/s rates) is filtered to the reported High velocity.
	// The nominal profile ceilings admit 12 presets (BFT 6 deg/s, through 1024x),
	// 13 (H300 10 deg/s, through 2048x) or all 14 (Monturita 20 deg/s, through
	// 4096x); a zero capability yields an empty ladder. A preset exactly at the
	// ceiling is accepted (<=).
	cases := []struct {
		name    string
		highVel string
		wantLen int
	}{
		{"bft_nominal", "6.000000000", 12},
		{"h300_nominal", "10.000000000", 13},
		{"monturita_nominal", "20.000000000", 14},
		{"zero", "0.000000000", 0},
		{"exact_preset", strconv.FormatFloat(siderealDps*256, 'f', -1, 64), 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps := "1,1,0,H300,0,90.000000,-180.000000,180.000000,-180.000000,180.000000,-100.000000,100.000000,-150.000000,150.000000,1.600000000," + tc.highVel + ",0.337500,2.700000,5.000000\n"
			c, _ := newMountClient(caps)
			defer c.Close()
			parsed, err := c.Caps()
			if err != nil {
				t.Fatalf("Caps: %v", err)
			}
			m := &Mount{conn: c, caps: parsed,
				stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

			speeds, err := m.MoveAxisSpeeds()
			if err != nil {
				t.Fatalf("MoveAxisSpeeds: %v", err)
			}
			if len(speeds) != tc.wantLen {
				t.Fatalf("MoveAxisSpeeds len = %d, want %d (High velocity %s)", len(speeds), tc.wantLen, tc.highVel)
			}
		})
	}
}

func TestDisconnectClearsTransientState(t *testing.T) {
	c, _ := newMountClient("")
	m := &Mount{conn: c, connected: true, targetRa: 5.0, targetDec: -33.0,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	m.disconnect(c)

	// A physical disconnect clears the connection but preserves the logical intent
	// (ALP20): the effective connection reads false, and the intent survives so it
	// auto-restores when the provider recovers.
	if m.conn != nil {
		t.Fatal("physical connection not cleared")
	}
	if !m.connected {
		t.Fatal("logical connection intent cleared (must survive physical loss)")
	}
	if m.Connected() {
		t.Fatal("effective connection should read false after physical loss")
	}
	if m.targetRa != 0 || m.targetDec != 0 {
		t.Fatalf("target not cleared: %v,%v", m.targetRa, m.targetDec)
	}
}

func TestObsoleteClientDoesNotModifySession(t *testing.T) {
	current, _ := newMountClient("")
	obsolete, _ := newMountClient("")
	m := &Mount{conn: current, connected: true, targetRa: 5.0, targetDec: -33.0,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	m.disconnect(obsolete)

	if m.conn != current || !m.connected {
		t.Fatal("obsolete client modified the current session")
	}
	if m.targetRa != 5.0 || m.targetDec != -33.0 {
		t.Fatalf("obsolete client cleared transient state: %v,%v", m.targetRa, m.targetDec)
	}
}

func TestFetchStateIgnoresObsoleteClient(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 0, 3))
	c1 := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c1.Close()
	m := &Mount{conn: c1, bootID: 100, bootIDSet: true,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	done := make(chan error, 1)
	go func() {
		_, err := m.fetchState()
		done <- err
	}()

	<-p.written
	m.mu.Lock()
	m.conn = nil
	m.mu.Unlock()
	close(p.release)

	select {
	case err := <-done:
		if err != errNotConnected {
			t.Fatalf("want not-connected, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("fetchState did not return")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bootID != 100 || !m.bootIDSet {
		t.Fatalf("boot identity modified by an obsolete client: %d set=%v", m.bootID, m.bootIDSet)
	}
}

// TestEffectiveConnectionSemantics covers the ALP20 effective-connection contract:
// logical intent AND physical availability, intent preserved across physical loss,
// automatic restore on recovery, and intent cleared by an explicit disconnect.
func TestEffectiveConnectionSemantics(t *testing.T) {
	c, _ := newMountClient("")
	defer c.Close()
	m := &Mount{conn: c,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	if m.Connected() {
		t.Fatal("effective connection true with no logical intent")
	}
	if err := m.SetConnected(true); err != nil {
		t.Fatalf("connect with physical up: %v", err)
	}
	if !m.Connected() {
		t.Fatal("effective connection false after connect with physical up")
	}

	// Physical loss: effective false, intent preserved.
	m.disconnect(c)
	if m.Connected() {
		t.Fatal("effective connection true after physical loss")
	}
	if !m.connected {
		t.Fatal("logical intent cleared on physical loss")
	}

	// Recovery restores the effective connection without another Connect.
	c2, _ := newMountClient("")
	defer c2.Close()
	m.mu.Lock()
	m.conn = c2
	m.mu.Unlock()
	if !m.Connected() {
		t.Fatal("effective connection not restored on physical recovery")
	}

	// Explicit disconnect clears the intent and prevents automatic restore.
	if err := m.SetConnected(false); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if m.Connected() {
		t.Fatal("effective connection true after explicit disconnect")
	}
}

// TestConnectRequiresPhysicalProvider verifies a connect without a reachable mount
// fails, while still recording the intent for later automatic restore.
func TestConnectRequiresPhysicalProvider(t *testing.T) {
	m := &Mount{conn: nil,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}
	if err := m.SetConnected(true); err == nil {
		t.Fatal("connect succeeded without a physical provider")
	}
	if !m.connected {
		t.Fatal("intent not recorded on a failed connect (automatic restore broken)")
	}
	if m.Connected() {
		t.Fatal("effective connection true without a physical provider")
	}
}

// TestPhysicalModelIndependentOfLogicalIntent verifies Mount Panel independence:
// a physically-connected mount whose logical Alpaca intent is cleared still serves
// the model's own operations, because the model checks the physical link, not the
// effective Alpaca connection (ALP20/R01).
func TestPhysicalModelIndependentOfLogicalIntent(t *testing.T) {
	c, _ := newMountClient("")
	defer c.Close()
	m := &Mount{conn: c,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	if m.Connected() {
		t.Fatal("effective connection true with no logical intent")
	}
	if !m.IsConnected() {
		t.Fatal("physical link not reported")
	}
	// The model's physical admission path succeeds with the link up, regardless of
	// the logical intent.
	if _, err := m.getConn(); err != nil {
		t.Fatalf("physical model unusable without logical intent: %v", err)
	}
}
