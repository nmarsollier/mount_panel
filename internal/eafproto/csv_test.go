package eafproto

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// handshakeResp is a compatible EAF handshake response (id 1): proto 2,
// device_type 1 (accessory), device_id "eaf", firmware 0.1.0, boot_id 12345.
const handshakeResp = "0,1,0,2,1,eaf,0.1.0,12345\n"

// scriptedPort returns the given lines (LF-terminated) on Read, one per Write,
// and records what was written.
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

// newClient performs a handshake against a scripted port whose first response is
// the compatible handshake, then returns the connected client and the port.
// Cleanup is registered before the handshake so a failed handshake still closes
// the client.
func newClient(t *testing.T, responses ...string) (*Client, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(append([]string{handshakeResp}, responses...)...)
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	if err := c.handshake(); err != nil {
		t.Fatalf("handshake: %v", err)
	}
	return c, p
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}

func isProtocolError(err error) bool {
	var pe *ProtocolError
	return errors.As(err, &pe)
}

func isResult(err error, code uint8) bool {
	var pe *Error
	return errors.As(err, &pe) && pe.Code == code
}

func TestHandshakeIdentity(t *testing.T) {
	c, _ := newClient(t)
	ident := c.Identity()
	if ident.Proto != 2 || ident.DeviceType != 1 || ident.DeviceID != "eaf" ||
		ident.FirmwareVersion != "0.1.0" || ident.BootID != 12345 {
		t.Fatalf("bad identity: %+v", ident)
	}
}

func TestHandshakeIncompatibleProto(t *testing.T) {
	p := newScriptedPort("0,1,3,2\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	err := c.handshake()
	if err == nil || !contains(err.Error(), "incompatible protocol") || !contains(err.Error(), "2") {
		t.Fatalf("want incompatible protocol error, got %v", err)
	}
}

func TestHandshakeWrongDeviceType(t *testing.T) {
	p := newScriptedPort("0,1,0,2,0,eaf,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	if err := c.handshake(); err == nil || !contains(err.Error(), "not an accessory") {
		t.Fatalf("want wrong device_type error, got %v", err)
	}
}

func TestHandshakeWrongDeviceID(t *testing.T) {
	p := newScriptedPort("0,1,0,2,1,fan,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	if err := c.handshake(); err == nil || !contains(err.Error(), "not an eaf") {
		t.Fatalf("want wrong device_id error, got %v", err)
	}
}

func TestHandshakeBootIDZero(t *testing.T) {
	p := newScriptedPort("0,1,0,2,1,eaf,0.1.0,0\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	if err := c.handshake(); err != nil {
		t.Fatalf("boot_id 0 rejected: %v", err)
	}
	if c.Identity().BootID != 0 {
		t.Fatalf("boot_id = %d, want 0", c.Identity().BootID)
	}
}

func TestHandshakeMalformed(t *testing.T) {
	for _, line := range []string{"0,1,99\n", "0,1,3\n", "0,1,3,abc\n", "0,1,0,2,1,%00,0.1.0,12345\n", "0,1,0,2,1,eaf,0.1.0,abc\n"} {
		p := newScriptedPort(line)
		c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
		err := c.handshake()
		c.Close()
		if !isProtocolError(err) && err == nil {
			t.Fatalf("%q: want error, got nil", line)
		}
	}
}

// TestCommandWireVectors asserts the exact request bytes and decodes the success
// response for each command. Expected vectors are literal strings from the EAF
// spec §5.9, never generated by the production encoder.
func TestCommandWireVectors(t *testing.T) {
	// CAPABILITIES.
	c, p := newClient(t, "1,2,0,EAF,63,16,1000,100000,100000,0,200000\n")
	caps, err := c.Capabilities()
	if err != nil {
		t.Fatalf("capabilities: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n1,2\n" {
		t.Fatalf("capabilities request = %q", got)
	}
	if caps.Name != "EAF" || caps.Microsteps != 16 || caps.MaxSpeedHz != 1000 ||
		caps.ReferencePosition != 100000 || caps.MaxTravelSteps != 100000 ||
		caps.MinCounter != 0 || caps.MaxCounter != 200000 {
		t.Fatalf("bad capabilities: %+v", caps)
	}
	if !caps.Flags.RelativeMove || !caps.Flags.SignedCounter || !caps.Flags.Stop ||
		!caps.Flags.Enable || !caps.Flags.LocalButtons || !caps.Flags.TMCUART {
		t.Fatalf("bad flags: %+v", caps.Flags)
	}
	c.Close()

	// STATE (ready @ reference).
	c, p = newClient(t, "2,2,0,383890973,0,100000,1,1,1,1,0,0\n")
	s, err := c.State()
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n2,2\n" {
		t.Fatalf("state request = %q", got)
	}
	if s.BootID != 383890973 || s.State != "ready" || s.CounterSteps != 100000 ||
		!s.CounterValid || !s.Enabled || !s.Power || !s.DriverOK ||
		s.Fault != FaultNone || s.OpStatus != "idle" {
		t.Fatalf("bad state: %+v", s)
	}
	c.Close()

	// STATE (disabled, counter invalid, latched fault).
	c, _ = newClient(t, "2,2,0,383890973,2,0,0,0,0,0,2,4\n")
	s, err = c.State()
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if s.State != "disabled" || s.CounterValid || s.Enabled || s.Power || s.DriverOK ||
		s.Fault != FaultLatched || s.OpStatus != "failed" {
		t.Fatalf("bad state: %+v", s)
	}
	c.Close()

	// STOP.
	c, p = newClient(t, "10,2,0\n")
	if err := c.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n10,2\n" {
		t.Fatalf("stop request = %q", got)
	}
	c.Close()

	// RESET.
	c, p = newClient(t, "17,2,0\n")
	if err := c.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n17,2\n" {
		t.Fatalf("reset request = %q", got)
	}
	c.Close()

	// MOVE (negative delta + expected counter).
	c, p = newClient(t, "18,2,0\n")
	if err := c.Move(-320, 100000); err != nil {
		t.Fatalf("move: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n18,2,-320,100000\n" {
		t.Fatalf("move request = %q", got)
	}
	c.Close()

	// ENABLE.
	c, p = newClient(t, "21,2,0\n")
	if err := c.Enable(true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n21,2,1\n" {
		t.Fatalf("enable request = %q", got)
	}
	c.Close()

	// BOOTLOADER.
	c, p = newClient(t, "22,2,0\n")
	if err := c.Bootloader(); err != nil {
		t.Fatalf("bootloader: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n22,2\n" {
		t.Fatalf("bootloader request = %q", got)
	}
	c.Close()
}

func TestResultErrorMapping(t *testing.T) {
	cases := []struct {
		line   string
		result uint8
		cmd    func(c *Client) error
	}{
		{"18,2,18\n", ResultOutOfRange, func(c *Client) error { return c.Move(10, 100) }},
		{"18,2,20\n", ResultBusy, func(c *Client) error { return c.Move(10, 100) }},
		{"18,2,30\n", ResultDisabled, func(c *Client) error { return c.Move(10, 100) }},
		{"18,2,31\n", ResultCounterChanged, func(c *Client) error { return c.Move(10, 100) }},
		{"10,2,13\n", ResultErrorState, func(c *Client) error { return c.Stop() }},
		{"17,2,4\n", ResultInternal, func(c *Client) error { return c.Reset() }},
		{"2,2,2\n", ResultHandshakeRequired, func(c *Client) error { _, e := c.State(); return e }},
	}
	for _, tc := range cases {
		c, _ := newClient(t, tc.line)
		err := tc.cmd(c)
		c.Close()
		if !isResult(err, tc.result) {
			t.Fatalf("line %q: want result %d, got %v", tc.line, tc.result, err)
		}
	}
}

func TestUnknownResultCodeRejected(t *testing.T) {
	c, _ := newClient(t, "2,2,99\n")
	defer c.Close()
	_, err := c.State()
	if !isProtocolError(err) {
		t.Fatalf("want protocol error, got %v", err)
	}
}

func TestMalformedArityRejected(t *testing.T) {
	// Too few STATE fields.
	c, _ := newClient(t, "2,2,0,383890973,0\n")
	_, err := c.State()
	c.Close()
	if !isProtocolError(err) {
		t.Fatalf("STATE wrong arity: want ProtocolError, got %v", err)
	}

	// Too few CAPABILITIES fields.
	c, _ = newClient(t, "1,2,0,EAF,63,16\n")
	_, err = c.Capabilities()
	c.Close()
	if !isProtocolError(err) {
		t.Fatalf("CAPABILITIES wrong arity: want ProtocolError, got %v", err)
	}

	// MOVE error response carrying an unexpected success field.
	c, _ = newClient(t, "18,2,18,extra\n")
	err = c.Move(1, 2)
	c.Close()
	if !isProtocolError(err) {
		t.Fatalf("MOVE error arity: want ProtocolError, got %v", err)
	}
}

// TestCapabilitiesValidation rejects an inconsistent declared range and malformed
// fields; unknown flag bits are forward-compatible.
func TestCapabilitiesValidation(t *testing.T) {
	for _, line := range []string{
		"1,2,0,EAF,63,16,1000,100000,100000,300000,200000\n", // min_counter > max_counter
		"1,2,0,,63,16,1000,100000,100000,0,200000\n",         // empty name
		"1,2,0,EAF,63,16,1000,abc,100000,0,200000\n",         // malformed reference_position
	} {
		c, _ := newClient(t, line)
		_, err := c.Capabilities()
		c.Close()
		if !isProtocolError(err) {
			t.Fatalf("%q: want ProtocolError, got %v", line, err)
		}
	}

	// Unknown flag bits are forward-compatible.
	c, _ := newClient(t, "1,2,0,EAF,1023,16,1000,100000,100000,0,200000\n")
	defer c.Close()
	caps, err := c.Capabilities()
	if err != nil {
		t.Fatalf("unknown flag bits rejected: %v", err)
	}
	if !caps.Flags.TempComp {
		t.Fatalf("bit 8 not decoded: %+v", caps.Flags)
	}
}

// TestCapabilitiesReturnCopy verifies that mutating a returned capability does
// not modify the cached session snapshot.
func TestCapabilitiesReturnCopy(t *testing.T) {
	c, _ := newClient(t, "1,2,0,EAF,63,16,1000,100000,100000,0,200000\n")
	defer c.Close()
	caps, err := c.Capabilities()
	if err != nil {
		t.Fatal(err)
	}
	caps.MaxCounter = 999

	c.capsMu.Lock()
	stored := c.caps
	c.capsMu.Unlock()
	if stored == nil || stored.MaxCounter != 200000 {
		t.Fatalf("cached caps mutated: %+v", stored)
	}
}

// TestStateEnumValidation rejects unknown enum members and out-of-representation
// values (which must not narrow to a valid member).
func TestStateEnumValidation(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"state 4", "2,2,0,12345,4,100000,1,1,1,1,0,0\n"},
		{"state 256", "2,2,0,12345,256,100000,1,1,1,1,0,0\n"},
		{"state -1", "2,2,0,12345,-1,100000,1,1,1,1,0,0\n"},
		{"fault 3", "2,2,0,12345,0,100000,1,1,1,1,3,0\n"},
		{"fault 256", "2,2,0,12345,0,100000,1,1,1,1,256,0\n"},
		{"op_status 5", "2,2,0,12345,0,100000,1,1,1,1,0,5\n"},
		{"counter_valid 2", "2,2,0,12345,0,100000,2,1,1,1,0,0\n"},
		{"counter malformed", "2,2,0,12345,0,abc,1,1,1,1,0,0\n"},
		{"boot_id 25 digits", "2,2,0,9999999999999999999999999,0,100000,1,1,1,1,0,0\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			if _, err := c.State(); !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}
}

// TestStateInt64Counter verifies the full int64 wire representation of the
// counter is preserved exactly.
func TestStateInt64Counter(t *testing.T) {
	c, _ := newClient(t, "2,2,0,12345,0,-9223372036854775808,1,1,1,1,0,0\n")
	defer c.Close()
	s, err := c.State()
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if s.CounterSteps != -9223372036854775808 {
		t.Fatalf("counter = %d, want INT64_MIN", s.CounterSteps)
	}
}

// TestNoRetransmitOnTimeout verifies a side-effecting write whose outcome is
// ambiguous (timeout) is not automatically retransmitted.
func TestNoRetransmitOnTimeout(t *testing.T) {
	p := newScriptedPort() // no scripted response → the round trip times out
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", 20*time.Millisecond)}
	defer c.Close()

	if err := c.Move(10, 100); err == nil {
		t.Fatal("expected a timeout error")
	}
	if got := p.sent(); got != "18,1,10,100\n" {
		t.Fatalf("unexpected writes (auto-retry?): %q", got)
	}
}
