package mount

import (
	"errors"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

// csvPort returns one scripted CSV response line after each Write, then blocks
// until Close (so the reader goroutine does not spin).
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
// handshake; the mount model sets bootID directly in the tests.
func newMountClient(response string) (*mountproto.Client, *csvPort) {
	p := newCSVPort(response)
	return &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}, p
}

// queuePort serves a scripted sequence of CSV responses in order, one per
// Write, then blocks until Close. It is used when a mount method makes more
// than one round trip (e.g. DeviceState reads STATE then CONFIG).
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

// newQueueMountClient builds a mountproto client over a scripted port serving a
// fixed sequence of responses.
func newQueueMountClient(responses ...string) (*mountproto.Client, *queuePort) {
	p := newQueuePort(responses...)
	return &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}, p
}

func TestIsHandshakeRequired(t *testing.T) {
	if !isHandshakeRequired(&mountproto.Error{Code: mountproto.ResultHandshakeRequired}) {
		t.Fatal("HANDSHAKE_REQUIRED not recognised")
	}
	if isHandshakeRequired(errors.New("not connected")) {
		t.Fatal("a plain error recognised as HANDSHAKE_REQUIRED")
	}
	if isHandshakeRequired(&mountproto.Error{Code: mountproto.ResultBusy}) {
		t.Fatal("BUSY recognised as HANDSHAKE_REQUIRED")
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
	m.onSessionError(c, &mountproto.Error{Code: mountproto.ResultBusy})
	if m.conn == nil {
		t.Fatal("session invalidated on a non-handshake rejection")
	}
	c.Close()
}

func TestFetchStateDetectsRestart(t *testing.T) {
	// The firmware restarts and reports a new boot_id in a successful STATE.
	state := "2,1,0,2,1,9999,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	c, _ := newMountClient(state)
	m := &Mount{conn: c, bootID: 12345, bootIDSet: true, targetRa: 5.0, targetDec: -33.0,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	s, err := m.fetchState()
	if err == nil {
		t.Fatal("fetchState returned a successful snapshot after a restart")
	}
	if s != nil {
		t.Fatalf("fetchState returned a state after a restart: %+v", s)
	}
	// The session must be invalidated and the stale app state cleared.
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

// TestMoveAxisMaxUsesMoveMaxDps guards E163: the continuous MoveAxis limit
// (AxisRates maximum) is the capabilities' move_max, never the preset ladder.
func TestMoveAxisMaxUsesMoveMaxDps(t *testing.T) {
	caps := "1,1,0,NRM-HA,0,300.0000,0.9000,256,1.000000,3.000000,4.500000,6.000000,0.008356,0.033425,0.133698,0.534793,1.069587,2.000000,2.0000,2.0000,8.0000,-180.0000,180.0000,-180.0000,180.0000,-100.0000,100.0000,-150.0000,150.0000,383\n"
	c, _ := newMountClient(caps)
	defer c.Close()
	parsed, err := c.Capabilities()
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	m := &Mount{conn: c, caps: parsed,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	got, err := m.MoveAxisMax()
	if err != nil {
		t.Fatalf("MoveAxisMax: %v", err)
	}
	if got != 2.0 {
		t.Fatalf("MoveAxisMax = %v, want 2.0 (move_max, not the preset ladder)", got)
	}
}

func TestDisconnectClearsTransientState(t *testing.T) {
	c, _ := newMountClient("")
	utc := "2026-01-01T00:00:00Z"
	m := &Mount{conn: c, connected: true, targetRa: 5.0, targetDec: -33.0, manualUTC: &utc,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	m.disconnect(c)

	if m.conn != nil || m.connected {
		t.Fatal("connection or logical link not cleared")
	}
	if m.targetRa != 0 || m.targetDec != 0 {
		t.Fatalf("target not cleared: %v,%v", m.targetRa, m.targetDec)
	}
	if m.manualUTC != nil {
		t.Fatal("manualUTC not cleared")
	}
}

func TestObsoleteClientDoesNotModifySession(t *testing.T) {
	current, _ := newMountClient("")
	obsolete, _ := newMountClient("")
	m := &Mount{conn: current, connected: true, targetRa: 5.0, targetDec: -33.0,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	// An obsolete client (no longer the current conn) must not modify the
	// current session's connection, logical link or transient state (E201).
	m.disconnect(obsolete)

	if m.conn != current || !m.connected {
		t.Fatal("obsolete client modified the current session")
	}
	if m.targetRa != 5.0 || m.targetDec != -33.0 {
		t.Fatalf("obsolete client cleared transient state: %v,%v", m.targetRa, m.targetDec)
	}
}

// delayedPort returns one scripted response only after the test releases it,
// simulating a slow STATE response that overlaps a session teardown.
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

// TestFetchStateIgnoresObsoleteClient verifies E201: a STATE response that
// arrives after the session has moved on must not touch the newer session's
// boot identity or return a successful snapshot.
func TestFetchStateIgnoresObsoleteClient(t *testing.T) {
	state := "2,1,0,2,1,9999,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	p := newDelayedPort(state)
	c1 := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c1.Close()
	m := &Mount{conn: c1, bootID: 100, bootIDSet: true,
		stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

	done := make(chan error, 1)
	go func() {
		_, err := m.fetchState()
		done <- err
	}()

	// Wait until the STATE request is written, then replace the session while
	// the response is still in flight.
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
