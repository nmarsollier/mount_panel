package mountproto

import (
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

const handshakeResp = "0,1,0,7,0,H300,0.1.0,12345\n"

type scriptedPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	respCh  chan struct{}
}

func newScriptedPort(lines ...string) *scriptedPort {
	return &scriptedPort{lines: lines, respCh: make(chan struct{}, 1)}
}

func (p *scriptedPort) Read(buf []byte) (int, error) {
	<-p.respCh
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

func (p *scriptedPort) Close() error               { return nil }
func (p *scriptedPort) SetMode(*serial.Mode) error { return nil }
func (p *scriptedPort) Drain() error               { return nil }
func (p *scriptedPort) ResetInputBuffer() error    { return nil }
func (p *scriptedPort) ResetOutputBuffer() error   { return nil }
func (p *scriptedPort) SetDTR(bool) error          { return nil }
func (p *scriptedPort) SetRTS(bool) error          { return nil }
func (p *scriptedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *scriptedPort) SetReadTimeout(time.Duration) error { return nil }
func (p *scriptedPort) Break(time.Duration) error          { return nil }

// newClient opens a client whose handshake is answered by the first scripted line.
func newClient(t *testing.T, responses ...string) (*Client, *scriptedPort) {
	t.Helper()
	lines := append([]string{handshakeResp}, responses...)
	p := newScriptedPort(lines...)
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err != nil {
		t.Fatalf("handshake: %v", err)
	}
	return c, p
}

func TestHandshakeIdentity(t *testing.T) {
	c, _ := newClient(t)
	id := c.Identity()
	if id.Proto != 7 || id.DeviceType != 0 || id.DeviceID != "H300" ||
		id.FirmwareVersion != "0.1.0" || id.BootID != 12345 {
		t.Fatalf("bad identity: %+v", id)
	}
}

func TestHandshakeIncompatibleProto(t *testing.T) {
	// The gateway sends proto 7; the firmware reports a genuinely different proto.
	p := newScriptedPort("0,1,3,2\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	err := c.handshake()
	if err == nil {
		t.Fatal("incompatible protocol accepted")
	}
	if !strings.Contains(err.Error(), "firmware 2") || !strings.Contains(err.Error(), "gateway 7") {
		t.Fatalf("incompatible error does not report both versions: %v", err)
	}
	if got := p.sent(); got != "0,1,7\n" {
		t.Fatalf("wire %q", got)
	}
}

// TestHandshakeRejectsV3Proto verifies a MOUNT v3 firmware that answers the v7
// handshake with result OK but reports proto 3 in the payload is rejected: the
// payload proto is validated independently of the result code.
func TestHandshakeRejectsV3Proto(t *testing.T) {
	p := newScriptedPort("0,1,0,3,0,H300,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	err := c.handshake()
	if err == nil {
		t.Fatal("v3 handshake accepted by the v7 gateway")
	}
	if !strings.Contains(err.Error(), "firmware 3") || !strings.Contains(err.Error(), "gateway 7") {
		t.Fatalf("v3 rejection does not report both versions: %v", err)
	}
	if got := p.sent(); got != "0,1,7\n" {
		t.Fatalf("wire %q", got)
	}
}

// TestHandshakeRejectsV4Proto verifies a MOUNT v4 firmware is rejected at the
// v4→v7 boundary with the same mechanism.
func TestHandshakeRejectsV4Proto(t *testing.T) {
	p := newScriptedPort("0,1,0,4,0,H300,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	err := c.handshake()
	if err == nil {
		t.Fatal("v4 handshake accepted by the v7 gateway")
	}
	if !strings.Contains(err.Error(), "firmware 4") || !strings.Contains(err.Error(), "gateway 7") {
		t.Fatalf("v4 rejection does not report both versions: %v", err)
	}
	if got := p.sent(); got != "0,1,7\n" {
		t.Fatalf("wire %q", got)
	}
}

// TestHandshakeRejectsV5Proto verifies a MOUNT v5 firmware (the immediately-previous
// version) is rejected at the v5→v7 boundary with the same mechanism.
func TestHandshakeRejectsV5Proto(t *testing.T) {
	p := newScriptedPort("0,1,0,5,0,H300,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	err := c.handshake()
	if err == nil {
		t.Fatal("v5 handshake accepted by the v7 gateway")
	}
	if !strings.Contains(err.Error(), "firmware 5") || !strings.Contains(err.Error(), "gateway 7") {
		t.Fatalf("v5 rejection does not report both versions: %v", err)
	}
	if got := p.sent(); got != "0,1,7\n" {
		t.Fatalf("wire %q", got)
	}
}

// TestHandshakeRejectsV6Proto verifies a MOUNT v6 firmware (the immediately-previous
// version) is rejected at the v6→v7 boundary with the same mechanism.
func TestHandshakeRejectsV6Proto(t *testing.T) {
	p := newScriptedPort("0,1,0,6,0,H300,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	err := c.handshake()
	if err == nil {
		t.Fatal("v6 handshake accepted by the v7 gateway")
	}
	if !strings.Contains(err.Error(), "firmware 6") || !strings.Contains(err.Error(), "gateway 7") {
		t.Fatalf("v6 rejection does not report both versions: %v", err)
	}
	if got := p.sent(); got != "0,1,7\n" {
		t.Fatalf("wire %q", got)
	}
}

func TestHandshakeIncompatibleBadArity(t *testing.T) {
	// result=3 must carry exactly one field (the reported proto).
	p := newScriptedPort("0,1,3\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("incompatible handshake with wrong arity accepted")
	}
}

func TestHandshakeIncompatibleBadProtoField(t *testing.T) {
	p := newScriptedPort("0,1,3,abc\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("incompatible handshake with a non-numeric proto accepted")
	}
}

func TestHandshakeWrongDeviceType(t *testing.T) {
	p := newScriptedPort("0,1,0,7,1,H300,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("wrong device_type accepted")
	}
}

func TestHandshakeUnrecognizedDevice(t *testing.T) {
	p := newScriptedPort("0,1,0,7,0,eaf,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("unrecognized device_id accepted")
	}
}

// TestWriteCommandWireContract asserts the exact request line each write command
// emits (the handshake consumed id 1, so these use id 2).
func TestWriteCommandWireContract(t *testing.T) {
	cases := []struct {
		name string
		call func(c *Client) error
		resp string
		want string
	}{
		{"slew_to", func(c *Client) error { return c.SlewTo(90, 0) }, "5,2,0\n", "5,2,90,0\n"},
		{"slew_and_track", func(c *Client) error {
			return c.SlewAndTrack(90, 0, 0.004178074, 0)
		}, "9,2,0\n", "9,2,90,0,0.004178074,0\n"},
		{"tracking", func(c *Client) error {
			return c.Tracking(0.004178074, 0)
		}, "6,2,0\n", "6,2,0.004178074,0\n"},
		{"tracking_stop", func(c *Client) error { return c.TrackingStop() }, "8,2,0\n", "8,2\n"},
		{"move_axis", func(c *Client) error {
			_, err := c.MoveAxis(0, -0.5)
			return err
		}, "10,2,0\n", "10,2,0,-0.5\n"},
		{"move_axis_renew", func(c *Client) error {
			_, _, err := c.MoveAxisRenew(4, 0)
			return err
		}, "11,2,0,0,0\n", "11,2,4,0\n"},
		{"pulse_guide", func(c *Client) error {
			return c.PulseGuide(1, 0.001, 250)
		}, "12,2,0\n", "12,2,1,0.001,250\n"},
		{"stop", func(c *Client) error { return c.Stop() }, "13,2,0\n", "13,2\n"},
		{"set_home", func(c *Client) error { return c.SetHome() }, "14,2,0\n", "14,2\n"},
		{"park", func(c *Client) error { return c.Park() }, "15,2,0\n", "15,2\n"},
		{"unpark", func(c *Client) error { return c.Unpark() }, "16,2,0\n", "16,2\n"},
		{"reset", func(c *Client) error { return c.Reset() }, "17,2,0\n", "17,2\n"},
		{"select_config", func(c *Client) error { return c.SelectConfig(1) }, "18,2,0\n", "18,2,1\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, p := newClient(t, tc.resp)
			if err := tc.call(c); err != nil {
				t.Fatalf("call: %v", err)
			}
			if got := p.sent(); got != "0,1,7\n"+tc.want {
				t.Fatalf("wire:\n got  %q\n want %q", got, "0,1,7\n"+tc.want)
			}
		})
	}
}

func TestConfigLimitsWire(t *testing.T) {
	p := newScriptedPort(handshakeResp, "4,2,0,5\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err != nil {
		t.Fatal(err)
	}
	rev, err := c.ConfigLimits(-100, 100, -150, 150)
	if err != nil {
		t.Fatal(err)
	}
	if rev != 5 {
		t.Fatalf("config_rev = %d, want 5", rev)
	}
	if got := p.sent(); got != "0,1,7\n4,2,-100,100,-150,150\n" {
		t.Fatalf("wire %q", got)
	}
}

func TestCapabilitiesParsing(t *testing.T) {
	c, _ := newClient(t, "1,2,0,H300,0,90.000000,-180.000000,180.000000,-180.000000,180.000000,-100.000000,100.000000,-150.000000,150.000000,1.600000000,10.000000000,0.337500,2.700000,5.000000\n")
	caps, err := c.Caps()
	if err != nil {
		t.Fatal(err)
	}
	if caps.Name != "H300" || caps.Caps.Geometry != "german" ||
		caps.Caps.RaReferenceOffsetDeg != 90 ||
		caps.Caps.FineVelocityDps != 1.6 || caps.Caps.HighVelocityDps != 10 ||
		caps.Caps.FineResolutionArcsec != 0.3375 || caps.Caps.HighResolutionArcsec != 2.7 ||
		caps.Caps.AccelDps2 != 5 ||
		caps.Caps.RaHardMin != -180 || caps.Caps.RaHardMax != 180 ||
		caps.Caps.DecHardMin != -180 || caps.Caps.DecHardMax != 180 {
		t.Fatalf("bad capabilities: %+v", caps.Caps)
	}
}

func TestStateParsing(t *testing.T) {
	c, _ := newClient(t, "2,2,0,0,12.500000,-33.000000,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004178074,0.000000000,1,0,0.004000000,0.000000000,0.003500000,0.000000000,1,0.001000000\n")
	s, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	if s.State != "ready" || s.RaDeg != 12.5 || s.DecDeg != -33 ||
		!s.TrackingMaintained || !s.PulseGuideRaActive || !s.AtHome ||
		!s.Power || s.OperationID != 42 || s.TerminationReason != "stopped" ||
		s.ConfigRev != 3 || s.BootID != 12345 || s.RaVelocityDps != 0.004178074 ||
		s.SelectedPolicy != "high" || s.ActiveConfig != "fine" ||
		s.RaLimitedDps != 0.004 || s.RaExecDps != 0.0035 ||
		!s.PecActive || s.PecVelocityDps != 0.001 {
		t.Fatalf("bad state: %+v", s)
	}
}

// TestStateParsingNegativePecVelocity verifies a signed negative pec_velocity_dps
// is parsed (not treated as a non-negative ceiling).
func TestStateParsingNegativePecVelocity(t *testing.T) {
	c, _ := newClient(t, "2,2,0,0,12.500000,-33.000000,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004178074,0.000000000,1,0,0.004000000,0.000000000,0.003500000,0.000000000,1,-0.500000000\n")
	s, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	if !s.PecActive || s.PecVelocityDps != -0.5 {
		t.Fatalf("negative pec velocity: active=%v velocity=%v, want true/-0.5", s.PecActive, s.PecVelocityDps)
	}
}

// TestStateParsingPecZeroVelocity verifies an enabled PEC with a zero admitted
// velocity (pec_active=1, pec_velocity_dps=0) is a distinct, valid observation.
func TestStateParsingPecZeroVelocity(t *testing.T) {
	c, _ := newClient(t, "2,2,0,0,12.500000,-33.000000,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004178074,0.000000000,1,0,0.004000000,0.000000000,0.003500000,0.000000000,1,0.000000000\n")
	s, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	if !s.PecActive || s.PecVelocityDps != 0 {
		t.Fatalf("enabled zero-velocity pec: active=%v velocity=%v, want true/0", s.PecActive, s.PecVelocityDps)
	}
}

func TestConfigGetParsing(t *testing.T) {
	c, _ := newClient(t, "3,2,0,3,-100.000000,100.000000,-150.000000,150.000000\n")
	cfg, err := c.ConfigGet()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConfigRev != 3 || cfg.RaMin != -100 || cfg.RaMax != 100 || cfg.DecMin != -150 || cfg.DecMax != 150 {
		t.Fatalf("bad config: %+v", cfg)
	}
}

// TestMoveAxisReturnsAuthID verifies MoveAxis exposes the originating transaction
// id, which is the authorization id (D30).
func TestMoveAxisReturnsAuthID(t *testing.T) {
	c, _ := newClient(t, "10,2,0\n")
	id, err := c.MoveAxis(0, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if id != 2 {
		t.Fatalf("auth id = %d, want 2", id)
	}
}

// TestMoveAxisRenewOutcomes verifies both per-axis outcomes decode independently.
func TestMoveAxisRenewOutcomes(t *testing.T) {
	c, _ := newClient(t, "11,2,0,13,0\n")
	ra, dec, err := c.MoveAxisRenew(999, 4)
	if err != nil {
		t.Fatal(err)
	}
	if ra != 13 || dec != 0 {
		t.Fatalf("outcomes = (%d,%d), want (13,0)", ra, dec)
	}
}

// TestMoveAxisRenewInternal distinguishes a command-level INTERNAL from a per-axis 13.
func TestMoveAxisRenewInternal(t *testing.T) {
	c, _ := newClient(t, "11,2,4\n")
	_, _, err := c.MoveAxisRenew(4, 0)
	pe, ok := err.(*Error)
	if !ok || pe.Code != ResultInternal {
		t.Fatalf("want internal, got %v", err)
	}
}

func TestResultErrorMapping(t *testing.T) {
	c, _ := newClient(t, "5,2,12\n")
	err := c.SlewTo(90, 0)
	pe, ok := err.(*Error)
	if !ok || pe.Code != ResultPositionUncertain {
		t.Fatalf("want position_uncertain, got %v", err)
	}
}

// TestNonFiniteRejected verifies non-finite request values are INVALID_REQUEST,
// never serialized.
func TestNonFiniteRejected(t *testing.T) {
	c, _ := newClient(t)
	if _, err := c.MoveAxis(0, math.NaN()); err == nil {
		t.Fatal("NaN velocity accepted")
	} else if pe, ok := err.(*Error); !ok || pe.Code != ResultInvalidRequest {
		t.Fatalf("want invalid_request, got %v", err)
	}
}

// TestInvalidAxisRejected verifies the axis enum is validated locally.
func TestInvalidAxisRejected(t *testing.T) {
	c, _ := newClient(t)
	if _, err := c.MoveAxis(2, 0.5); err == nil {
		t.Fatal("axis 2 accepted")
	} else if pe, ok := err.(*Error); !ok || pe.Code != ResultInvalidRequest {
		t.Fatalf("want invalid_request, got %v", err)
	}
}

// TestSelectConfigInvalidPolicy verifies the startup policy enum is validated
// locally (0 Fine / 1 High).
func TestSelectConfigInvalidPolicy(t *testing.T) {
	c, _ := newClient(t)
	if err := c.SelectConfig(2); err == nil {
		t.Fatal("policy 2 accepted")
	} else if pe, ok := err.(*Error); !ok || pe.Code != ResultInvalidRequest {
		t.Fatalf("want invalid_request, got %v", err)
	}
}

// TestPecConfigWire asserts the exact request line: cmd, id, gain, count, then
// eight amplitude/period/phase triplets — one active, seven canonical zero
// padding (21 zeros) — 28 fields in total.
func TestPecConfigWire(t *testing.T) {
	c, p := newClient(t, "19,2,0\n")
	if err := c.PecConfig(0.5, []PecComponent{{AmplitudeArcsec: 63, PeriodDeg: 3.58}}); err != nil {
		t.Fatal(err)
	}
	want := "0,1,7\n19,2,0.5,1,63,3.58," + strings.Repeat("0,", 21) + "0\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire:\n got  %q\n want %q", got, want)
	}
}

func TestPecEnableWire(t *testing.T) {
	c, p := newClient(t, "20,2,0\n")
	if err := c.PecEnable(true); err != nil {
		t.Fatal(err)
	}
	if got := p.sent(); got != "0,1,7\n20,2,1\n" {
		t.Fatalf("wire %q", got)
	}
}

// TestPecConfigWireZeroComponents asserts count=0 serializes gain, count=0, then
// eight canonical zero triplets (24 zeros) — 28 fields in total.
func TestPecConfigWireZeroComponents(t *testing.T) {
	c, p := newClient(t, "19,2,0\n")
	if err := c.PecConfig(0.5, nil); err != nil {
		t.Fatal(err)
	}
	want := "0,1,7\n19,2,0.5,0," + strings.Repeat("0,", 23) + "0\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire:\n got  %q\n want %q", got, want)
	}
}

// TestPecConfigWireEightComponents asserts count=8 serializes all eight
// amplitude/period/phase triplets.
func TestPecConfigWireEightComponents(t *testing.T) {
	c, p := newClient(t, "19,2,0\n")
	components := make([]PecComponent, 8)
	for i := range components {
		components[i] = PecComponent{AmplitudeArcsec: float64(i + 1), PeriodDeg: 3.58}
	}
	if err := c.PecConfig(0.5, components); err != nil {
		t.Fatal(err)
	}
	want := "0,1,7\n19,2,0.5,8,1,3.58,0,2,3.58,0,3,3.58,0,4,3.58,0,5,3.58,0,6,3.58,0,7,3.58,0,8,3.58,0\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire:\n got  %q\n want %q", got, want)
	}
}

// TestPecEnableWireFalse asserts the deactivation request carries enable=0.
func TestPecEnableWireFalse(t *testing.T) {
	c, p := newClient(t, "20,2,0\n")
	if err := c.PecEnable(false); err != nil {
		t.Fatal(err)
	}
	if got := p.sent(); got != "0,1,7\n20,2,0\n" {
		t.Fatalf("wire %q", got)
	}
}

// TestPecConfigRejectsTooManyComponents verifies the fixed-arity model bound is a
// local INVALID_REQUEST (count > 8).
func TestPecConfigRejectsTooManyComponents(t *testing.T) {
	c, _ := newClient(t)
	if err := c.PecConfig(0.5, make([]PecComponent, 9)); err == nil {
		t.Fatal("9 components accepted")
	} else if pe, ok := err.(*Error); !ok || pe.Code != ResultInvalidRequest {
		t.Fatalf("want invalid_request, got %v", err)
	}
}

// TestPecConfigRejectsNonFinite verifies a non-finite gain is INVALID_REQUEST,
// never serialized.
func TestPecConfigRejectsNonFinite(t *testing.T) {
	c, _ := newClient(t)
	if err := c.PecConfig(math.NaN(), nil); err == nil {
		t.Fatal("NaN gain accepted")
	} else if pe, ok := err.(*Error); !ok || pe.Code != ResultInvalidRequest {
		t.Fatalf("want invalid_request, got %v", err)
	}
}
