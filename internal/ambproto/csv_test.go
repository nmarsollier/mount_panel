package ambproto

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// handshakeResp is a compatible AMB handshake response (id 1): proto 2,
// device_type 1 (accessory), device_id "amb", firmware 0.1.0, boot_id 12345.
const handshakeResp = "0,1,0,2,1,amb,0.1.0,12345\n"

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

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func isProtocolError(err error) bool {
	var pe *ProtocolError
	return errors.As(err, &pe)
}

func isDomainError(err error, code uint8) bool {
	var pe *Error
	return errors.As(err, &pe) && pe.Code == code
}

// ── Handshake ────────────────────────────────────────────────────────────────

func TestHandshakeIdentity(t *testing.T) {
	c, _ := newClient(t)
	ident := c.Identity()
	if ident.Proto != 2 || ident.DeviceType != 1 || ident.DeviceID != "amb" ||
		ident.FirmwareVersion != "0.1.0" || ident.BootID != 12345 {
		t.Fatalf("bad identity: %+v", ident)
	}
}

func TestHandshakeIncompatibleProto(t *testing.T) {
	p := newScriptedPort("0,1,3,2\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	err := c.handshake()
	if err == nil || !contains(err.Error(), "incompatible protocol") {
		t.Fatalf("want incompatible protocol error, got %v", err)
	}
}

func TestHandshakeWrongDeviceType(t *testing.T) {
	p := newScriptedPort("0,1,0,2,0,amb,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	if err := c.handshake(); err == nil || !contains(err.Error(), "not an accessory") {
		t.Fatalf("want wrong device_type error, got %v", err)
	}
}

func TestHandshakeWrongDeviceID(t *testing.T) {
	p := newScriptedPort("0,1,0,2,1,eaf,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	if err := c.handshake(); err == nil || !contains(err.Error(), "not an amb") {
		t.Fatalf("want wrong device_id error, got %v", err)
	}
}

func TestHandshakeBootIDZero(t *testing.T) {
	p := newScriptedPort("0,1,0,2,1,amb,0.1.0,0\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	if err := c.handshake(); err != nil {
		t.Fatalf("boot_id 0 rejected: %v", err)
	}
	if c.Identity().BootID != 0 {
		t.Fatalf("boot_id = %d, want 0", c.Identity().BootID)
	}
}

func TestHandshakeUnknownResult(t *testing.T) {
	p := newScriptedPort("0,1,99\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()
	if err := c.handshake(); !isProtocolError(err) {
		t.Fatalf("want ProtocolError, got %v", err)
	}
}

func TestHandshakeIncompatibleMalformed(t *testing.T) {
	for _, line := range []string{"0,1,3\n", "0,1,3,abc\n"} {
		p := newScriptedPort(line)
		c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
		if err := c.handshake(); !isProtocolError(err) {
			t.Fatalf("%q: want ProtocolError, got %v", line, err)
		}
		c.Close()
	}
}

func TestHandshakeInvalidIdentityText(t *testing.T) {
	for _, line := range []string{
		"0,1,0,2,1,%00,0.1.0,12345\n", // bad device_id escape
		"0,1,0,2,1,amb,0.1.0,abc\n",   // bad boot_id
	} {
		p := newScriptedPort(line)
		c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
		if err := c.handshake(); !isProtocolError(err) {
			t.Fatalf("%q: want ProtocolError, got %v", line, err)
		}
		c.Close()
	}
}

// ── Literal wire vectors (AMB spec §5.5) ────────────────────────────────────

func TestCommandWireVectors(t *testing.T) {
	// STATE_DEVICE (healthy).
	c, p := newClient(t, "2,2,0,0,0,0,383890973\n")
	dev, err := c.StateDevice()
	if err != nil {
		t.Fatalf("state_device: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n2,2\n" {
		t.Fatalf("state_device request = %q", got)
	}
	if dev.Health != "ok" || dev.SensorHealth != "ok" || dev.ResetReason != "power_on" || dev.BootID != 383890973 {
		t.Fatalf("bad state_device: %+v", dev)
	}
	c.Close()

	// STATE_ENVIRONMENT (healthy).
	c, p = newClient(t, "3,2,0,0,1,18.42,55.10,9.31\n")
	env, err := c.StateEnvironment()
	if err != nil {
		t.Fatalf("state_environment: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n3,2\n" {
		t.Fatalf("state_environment request = %q", got)
	}
	if env.Error != nil || !env.DewValid || *env.AmbientC != 18.42 || *env.HumidityPct != 55.10 || *env.DewPointC != 9.31 {
		t.Fatalf("bad state_environment: %+v", env)
	}
	c.Close()

	// STATE_ENVIRONMENT (SENSOR_ABSENT): all numeric fields nil.
	c, _ = newClient(t, "3,2,0,1,0,0.00,0.00,0.00\n")
	env, err = c.StateEnvironment()
	if err != nil {
		t.Fatalf("state_environment (absent): %v", err)
	}
	if env.Error == nil || *env.Error != "SENSOR_ABSENT" || env.DewValid ||
		env.AmbientC != nil || env.HumidityPct != nil || env.DewPointC != nil {
		t.Fatalf("bad absent environment: %+v", env)
	}
	c.Close()

	// STATE_ENVIRONMENT (dew non-finite): ambient/humidity valid, dew nil.
	c, _ = newClient(t, "3,2,0,0,0,20.00,0.00,0.00\n")
	env, err = c.StateEnvironment()
	if err != nil {
		t.Fatalf("state_environment (dew non-finite): %v", err)
	}
	if env.Error != nil || env.DewValid || *env.AmbientC != 20.00 || *env.HumidityPct != 0.00 || env.DewPointC != nil {
		t.Fatalf("bad dew-non-finite environment: %+v", env)
	}
	c.Close()

	// STATE_VIBRATION (healthy, 20 success fields).
	c, p = newClient(t, "4,2,0,0,1,100,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n")
	vib, err := c.StateVibration()
	if err != nil {
		t.Fatalf("state_vibration: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n4,2\n" {
		t.Fatalf("state_vibration request = %q", got)
	}
	if vib.Error != nil || !vib.Valid || *vib.SampleRateHz != 100 ||
		*vib.RmsTotal != 4.130 || *vib.AccelPeakTotal != 16.300 ||
		*vib.VelRmsTotal != 680.900 || *vib.VelPeakTotal != 2600.800 ||
		vib.IsoZone == nil || *vib.IsoZone != "A" {
		t.Fatalf("bad vibration: %+v", vib)
	}
	if *vib.VelRmsX != 340.200 || *vib.VelPeakZ != 2100.300 {
		t.Fatalf("per-axis velocity not decoded: %+v", vib)
	}
	c.Close()

	// STATE_ORIENTATION (healthy).
	c, p = newClient(t, "5,2,0,0,-20.70,41.41,-0.353,0.661,0.662\n")
	ori, err := c.StateOrientation()
	if err != nil {
		t.Fatalf("state_orientation: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n5,2\n" {
		t.Fatalf("state_orientation request = %q", got)
	}
	if ori.Error != nil || *ori.PitchDeg != -20.70 || *ori.RollDeg != 41.41 ||
		*ori.AxG != -0.353 || *ori.AyG != 0.661 || *ori.AzG != 0.662 {
		t.Fatalf("bad orientation: %+v", ori)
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

	// BOOTLOADER.
	c, p = newClient(t, "24,2,0\n")
	if err := c.Bootloader(); err != nil {
		t.Fatalf("bootloader: %v", err)
	}
	if got := p.sent(); got != "0,1,2\n24,2\n" {
		t.Fatalf("bootloader request = %q", got)
	}
	c.Close()
}

// ── Result codes and arity ──────────────────────────────────────────────────

func TestResultErrorMapping(t *testing.T) {
	cases := []struct {
		line   string
		result uint8
	}{
		{"2,2,1\n", ResultInvalidRequest},
		{"3,2,2\n", ResultHandshakeRequired},
		{"4,2,4\n", ResultInternal},
	}
	for _, tc := range cases {
		c, _ := newClient(t, tc.line)
		var err error
		switch tc.line[0] {
		case '2':
			_, err = c.StateDevice()
		case '3':
			_, err = c.StateEnvironment()
		case '4':
			_, err = c.StateVibration()
		}
		if !isDomainError(err, tc.result) {
			t.Fatalf("line %q: want result %d, got %v", tc.line, tc.result, err)
		}
		c.Close()
	}
}

func TestUnknownResultCodeRejected(t *testing.T) {
	c, _ := newClient(t, "2,2,99\n")
	defer c.Close()
	_, err := c.StateDevice()
	if !isProtocolError(err) {
		t.Fatalf("want protocol error, got %v", err)
	}
}

func TestMalformedArityRejected(t *testing.T) {
	cases := []struct {
		name string
		line string
		fn   func(*Client) error
	}{
		{"device short", "2,2,0,0,0\n", func(c *Client) error { _, e := c.StateDevice(); return e }},
		{"device long", "2,2,0,0,0,0,12345,9\n", func(c *Client) error { _, e := c.StateDevice(); return e }},
		{"environment short", "3,2,0,0,1,18.42\n", func(c *Client) error { _, e := c.StateEnvironment(); return e }},
		{"vibration 19 fields", "4,2,0,0,1,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n", func(c *Client) error { _, e := c.StateVibration(); return e }},
		{"orientation short", "5,2,0,0,-20.70\n", func(c *Client) error { _, e := c.StateOrientation(); return e }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			if err := tc.fn(c); !isProtocolError(err) {
				t.Fatalf("want ProtocolError for wrong arity, got %v", err)
			}
		})
	}
}

// ── Enum, boolean and numeric grammar ───────────────────────────────────────

func TestStateEnumNarrowingOverflow(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"health 256", "2,2,0,256,0,0,12345\n"},
		{"sensor_health 258", "2,2,0,0,258,0,12345\n"},
		{"reset_reason 256", "2,2,0,0,0,256,12345\n"},
		{"reset_reason 7 unknown", "2,2,0,0,0,7,12345\n"},
		{"env error 256", "3,2,0,256,0,0.00,0.00,0.00\n"},
		{"env error 3 unknown", "3,2,0,3,0,0.00,0.00,0.00\n"},
		{"vib iso_zone 256", "4,2,0,0,1,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,256\n"},
		{"vib iso_zone 4 unknown", "4,2,0,0,1,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,4\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			var err error
			switch tc.line[0] {
			case '2':
				_, err = c.StateDevice()
			case '3':
				_, err = c.StateEnvironment()
			case '4':
				_, err = c.StateVibration()
			}
			if !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}
}

func TestStateInvalidBoolean(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"env dew_valid 2", "3,2,0,0,2,18.42,55.10,9.31\n"},
		{"vib valid 2", "4,2,0,0,2,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			var err error
			if tc.line[0] == '3' {
				_, err = c.StateEnvironment()
			} else {
				_, err = c.StateVibration()
			}
			if !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}
}

func TestMalformedFloatRejected(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"ambient abc", "3,2,0,0,1,abc,55.10,9.31\n"},
		{"dew nan", "3,2,0,0,1,18.42,55.10,nan\n"},
		{"dew inf", "3,2,0,0,1,18.42,55.10,inf\n"},
		{"vib rms nan", "4,2,0,0,1,100,nan,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n"},
		{"pitch nan", "5,2,0,0,nan,41.41,-0.353,0.661,0.662\n"},
		{"boot_id abc", "2,2,0,0,0,0,abc\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			var err error
			switch tc.line[0] {
			case '2':
				_, err = c.StateDevice()
			case '3':
				_, err = c.StateEnvironment()
			case '4':
				_, err = c.StateVibration()
			case '5':
				_, err = c.StateOrientation()
			}
			if !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}
}

// ── Validity-flag invariants and padding ────────────────────────────────────

func TestEnvironmentSemanticValidation(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"error with dew_valid", "3,2,0,1,1,0.00,0.00,0.00\n"},
		{"absent nonzero padding", "3,2,0,1,0,5.00,0.00,0.00\n"},
		{"fault nonzero humidity", "3,2,0,2,0,0.00,50.00,0.00\n"},
		{"dew_valid=0 nonzero dew", "3,2,0,0,0,20.00,0.00,5.00\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			if _, err := c.StateEnvironment(); !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}
}

func TestVibrationSemanticValidation(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"error with valid", "4,2,0,1,1,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n"},
		{"no-samples nonzero rms", "4,2,0,0,0,0,0,0,0,0.001,0,0,0,0,0,0,0,0,0,0,0,0,0\n"},
		{"absent nonzero velocity", "4,2,0,1,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,1.000,0\n"},
		{"no-samples nonzero iso", "4,2,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			if _, err := c.StateVibration(); !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}
}

func TestOrientationSemanticValidation(t *testing.T) {
	c, _ := newClient(t, "5,2,0,1,-20.70,0,0,0,0\n")
	defer c.Close()
	if _, err := c.StateOrientation(); !isProtocolError(err) {
		t.Fatalf("want ProtocolError for nonzero padding with error, got %v", err)
	}
}

// ── Valid zero vs unavailable ───────────────────────────────────────────────

func TestEnvironmentValidZeroDistinguishable(t *testing.T) {
	// ambient 0.00 with error=0 is a valid zero reading, never unavailable.
	c, _ := newClient(t, "3,2,0,0,1,0.00,0.00,0.00\n")
	defer c.Close()
	env, err := c.StateEnvironment()
	if err != nil {
		t.Fatalf("valid zero: %v", err)
	}
	if env.AmbientC == nil || *env.AmbientC != 0 {
		t.Fatalf("ambient valid zero lost: %+v", env)
	}
	if env.HumidityPct == nil || *env.HumidityPct != 0 {
		t.Fatalf("humidity valid zero lost: %+v", env)
	}
	if env.DewPointC == nil || *env.DewPointC != 0 {
		t.Fatalf("dew valid zero lost: %+v", env)
	}
}

func TestVibrationValidZeroDistinguishable(t *testing.T) {
	// All 16 metrics 0.000 with valid=1 is a valid zero reading, not nil.
	c, _ := newClient(t, "4,2,0,0,1,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n")
	defer c.Close()
	vib, err := c.StateVibration()
	if err != nil {
		t.Fatalf("valid zero: %v", err)
	}
	if vib.RmsTotal == nil || *vib.RmsTotal != 0 {
		t.Fatalf("valid zero rms lost: %+v", vib)
	}
	if vib.VelRmsTotal == nil || *vib.VelRmsTotal != 0 {
		t.Fatalf("valid zero velocity lost: %+v", vib)
	}

	// No samples since last read (valid=0) is unavailable, not a fabricated zero.
	c2, _ := newClient(t, "4,2,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n")
	defer c2.Close()
	vib2, err := c2.StateVibration()
	if err != nil {
		t.Fatalf("no-samples: %v", err)
	}
	if vib2.RmsTotal != nil || vib2.VelRmsTotal != nil {
		t.Fatalf("no-samples fabricated a reading: %+v", vib2)
	}
}

// ── No automatic retransmission ─────────────────────────────────────────────

// A side-effecting read-and-reset whose outcome is ambiguous (timeout) is not
// automatically retransmitted: a retry could consume a second accumulation
// window (AMB spec §7).
func TestNoRetransmitOnTimeout(t *testing.T) {
	p := newScriptedPort() // no scripted response → the round trip times out
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", 20*time.Millisecond)}
	defer c.Close()

	if _, err := c.StateVibration(); err == nil {
		t.Fatal("expected a timeout error")
	}
	if got := p.sent(); got != "4,1\n" {
		t.Fatalf("unexpected writes (auto-retry?): %q", got)
	}
}

// ── Semantic range and precision validation (AMB-G03/G04/G05) ───────────────

// TestEnvironmentRangeValidation enforces the exact §9 wire ranges for ambient
// and humidity, and documents that the approximate dew-point bound is not a
// rejection threshold.
func TestEnvironmentRangeValidation(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		wantErr bool
	}{
		{"ambient above max", "3,2,0,0,1,130.01,55.10,9.31\n", true},
		{"ambient below min", "3,2,0,0,1,-45.01,55.10,9.31\n", true},
		{"humidity above max", "3,2,0,0,1,18.42,100.01,9.31\n", true},
		{"humidity below min", "3,2,0,0,1,18.42,-0.01,9.31\n", true},
		{"ambient max boundary", "3,2,0,0,1,130.00,55.10,9.31\n", false},
		{"ambient min boundary", "3,2,0,0,1,-45.00,55.10,9.31\n", false},
		{"humidity max boundary", "3,2,0,0,1,18.42,100.00,9.31\n", false},
		{"humidity min boundary", "3,2,0,0,0,18.42,0.00,0.00\n", false},
		// The dew-point range is approximate (§9 "≈"), not an exact wire bound.
		{"dew above approximate bound accepted", "3,2,0,0,1,18.42,55.10,200.00\n", false},
		{"dew below approximate bound accepted", "3,2,0,0,1,18.42,55.10,-200.00\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			_, err := c.StateEnvironment()
			if tc.wantErr && !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestEnvironmentPrecision enforces the 2-decimal serialization precision for
// ambient/humidity/dew (fewer decimals are accepted).
func TestEnvironmentPrecision(t *testing.T) {
	for _, tc := range []struct {
		name    string
		line    string
		wantErr bool
	}{
		{"ambient 3 decimals", "3,2,0,0,1,18.423,55.10,9.31\n", true},
		{"humidity 3 decimals", "3,2,0,0,1,18.42,55.103,9.31\n", true},
		{"dew 3 decimals", "3,2,0,0,1,18.42,55.10,9.315\n", true},
		{"ambient 1 decimal accepted", "3,2,0,0,1,18.4,55.10,9.31\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			_, err := c.StateEnvironment()
			if tc.wantErr && !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestVibrationNegativeMagnitude rejects negative RMS/peak magnitudes, which are
// non-negative by construction.
func TestVibrationNegativeMagnitude(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"rms_x negative", "4,2,0,0,1,100,-1.000,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n"},
		{"accel_peak_total negative", "4,2,0,0,1,100,2.130,1.870,3.010,4.130,8.400,6.200,12.700,-16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n"},
		{"vel_rms_total negative", "4,2,0,0,1,100,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,-680.900,1240.500,980.100,2100.300,2600.800,0\n"},
		{"vel_peak_x negative", "4,2,0,0,1,100,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,-1240.500,980.100,2100.300,2600.800,0\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			if _, err := c.StateVibration(); !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}

	// All-zero magnitudes with valid=1 are a valid zero, not rejected.
	c, _ := newClient(t, "4,2,0,0,1,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0\n")
	defer c.Close()
	if _, err := c.StateVibration(); err != nil {
		t.Fatalf("valid zero rejected: %v", err)
	}
}

// TestVibrationSampleRate enforces the normative sample rate (100) for a valid
// reading.
func TestVibrationSampleRate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		line    string
		wantErr bool
	}{
		{"sample rate 200", "4,2,0,0,1,200,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n", true},
		{"sample rate 0 with valid", "4,2,0,0,1,0,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n", true},
		{"sample rate 100 accepted", "4,2,0,0,1,100,2.130,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			_, err := c.StateVibration()
			if tc.wantErr && !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestVibrationPrecision enforces the 3-decimal serialization precision for the
// vibration metrics.
func TestVibrationPrecision(t *testing.T) {
	c, _ := newClient(t, "4,2,0,0,1,100,2.1300,1.870,3.010,4.130,8.400,6.200,12.700,16.300,340.200,291.400,512.700,680.900,1240.500,980.100,2100.300,2600.800,0\n")
	defer c.Close()
	if _, err := c.StateVibration(); !isProtocolError(err) {
		t.Fatalf("want ProtocolError for 4-decimal rms, got %v", err)
	}
}

// TestOrientationRangeValidation enforces the exact pitch/roll and gravity
// domains (§9), without requiring the gravity magnitude to equal 1 g.
func TestOrientationRangeValidation(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		wantErr bool
	}{
		{"pitch above max", "5,2,0,0,90.01,41.41,-0.353,0.661,0.662\n", true},
		{"pitch below min", "5,2,0,0,-90.01,41.41,-0.353,0.661,0.662\n", true},
		{"roll above max", "5,2,0,0,-20.70,90.01,-0.353,0.661,0.662\n", true},
		{"ax above max", "5,2,0,0,-20.70,41.41,1.997,0.661,0.662\n", true},
		{"ax below min", "5,2,0,0,-20.70,41.41,-2.001,0.661,0.662\n", true},
		{"boundary accepted", "5,2,0,0,90.00,-90.00,1.996,-2.000,0.662\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			_, err := c.StateOrientation()
			if tc.wantErr && !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestOrientationPrecision enforces the 2-decimal pitch/roll and 3-decimal
// gravity precision.
func TestOrientationPrecision(t *testing.T) {
	for _, tc := range []struct {
		name string
		line string
	}{
		{"pitch 3 decimals", "5,2,0,0,-20.701,41.41,-0.353,0.661,0.662\n"},
		{"ax 4 decimals", "5,2,0,0,-20.70,41.41,-0.3531,0.661,0.662\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newClient(t, tc.line)
			defer c.Close()
			if _, err := c.StateOrientation(); !isProtocolError(err) {
				t.Fatalf("want ProtocolError, got %v", err)
			}
		})
	}
}
