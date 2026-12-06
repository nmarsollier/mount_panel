package mountproto

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

const handshakeResp = "0,1,0,2,0,nrm-ha,0.1.0,12345\n"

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

// newClient opens a client whose handshake is answered by the first scripted
// line, then hands over any remaining lines to the command under test.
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
	if id.Proto != 2 || id.DeviceType != 0 || id.DeviceID != "nrm-ha" ||
		id.FirmwareVersion != "0.1.0" || id.BootID != 12345 {
		t.Fatalf("bad identity: %+v", id)
	}
}

func TestHandshakeIncompatibleProto(t *testing.T) {
	p := newScriptedPort("0,1,3,2\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("incompatible protocol accepted")
	}
}

func TestHandshakeWrongArity(t *testing.T) {
	p := newScriptedPort("0,1,0,2,0,nrm-ha,0.1.0\n") // 7 fields
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("wrong arity accepted")
	}
}

func TestHandshakeUnrecognizedDevice(t *testing.T) {
	p := newScriptedPort("0,1,0,2,0,eaf,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("unrecognized device_id accepted")
	}
}

func TestHandshakeIncompatibleReportsVersions(t *testing.T) {
	p := newScriptedPort("0,1,3,1\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	err := c.handshake()
	if err == nil {
		t.Fatal("incompatible protocol accepted")
	}
	if !strings.Contains(err.Error(), "firmware 1") || !strings.Contains(err.Error(), "gateway 2") {
		t.Fatalf("incompatible error does not report both versions: %v", err)
	}
}

func TestHandshakeIncompatibleBadPayloadArity(t *testing.T) {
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
	p := newScriptedPort("0,1,0,2,1,nrm-ha,0.1.0,12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("wrong device_type accepted")
	}
}

func TestHandshakeBadBootID(t *testing.T) {
	p := newScriptedPort("0,1,0,2,0,nrm-ha,0.1.0,notanumber\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("non-numeric boot_id accepted")
	}
}

func TestHandshakeFirmwareVersionBounded(t *testing.T) {
	p := newScriptedPort("0,1,0,2,0,nrm-ha," + strings.Repeat("v", maxFirmwareVersion+1) + ",12345\n")
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err == nil {
		t.Fatal("over-long firmware_version accepted")
	}
}

// TestControlActionWireContract asserts the exact request line each
// single-request command emits (the handshake consumed id 1, so these use id 2).
func TestControlActionWireContract(t *testing.T) {
	cases := []struct {
		name string
		call func(c *Client) error
		resp string
		want string
	}{
		{"tracking", func(c *Client) error { return c.Control(ControlRequest{Tracking: "sidereal"}) }, "7,2,0\n", "7,2,1\n"},
		{"move_axis_ra", func(c *Client) error {
			r := 1.5
			return c.Control(ControlRequest{ManualRaDps: &r})
		}, "8,2,0\n", "8,2,0,1.5\n"},
		{"move_axis_both", func(c *Client) error {
			ra, dec := 0.5, -0.5
			return c.Control(ControlRequest{ManualRaDps: &ra, ManualDecDps: &dec})
		}, "9,2,0\n", "9,2,0.5,-0.5\n"},
		{"stop", func(c *Client) error { return c.Action(ActionRequest{Action: "stop", Scope: "all"}) }, "10,2,0\n", "10,2,0\n"},
		{"goto", func(c *Client) error {
			ra, dec, sp := 1.5, -33.0, 3
			return c.Action(ActionRequest{Action: "goto", Ra: &ra, Dec: &dec, Speed: &sp})
		}, "11,2,0\n", "11,2,1.5,-33,3,0\n"},
		{"guide", func(c *Client) error {
			d := uint32(500)
			return c.Action(ActionRequest{Action: "guide", Direction: "east", DurationMs: &d})
		}, "12,2,0\n", "12,2,2,500\n"},
		{"home", func(c *Client) error { return c.Action(ActionRequest{Action: "home"}) }, "13,2,0\n", "13,2\n"},
		{"park", func(c *Client) error { return c.Action(ActionRequest{Action: "park"}) }, "14,2,0\n", "14,2\n"},
		{"unpark", func(c *Client) error { return c.Action(ActionRequest{Action: "unpark"}) }, "15,2,0\n", "15,2\n"},
		{"reset", func(c *Client) error { return c.Action(ActionRequest{Action: "reset"}) }, "17,2,0\n", "17,2\n"},
		{"move", func(c *Client) error {
			deg, sp := 5.0, 3
			return c.Action(ActionRequest{Action: "move", Axis: "dec", Degrees: &deg, Speed: &sp})
		}, "18,2,0\n", "18,2,1,5,3\n"},
		{"limits", func(c *Client) error { return c.Action(ActionRequest{Action: "limits", Param: "set_home"}) }, "19,2,0\n", "19,2,0\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, p := newClient(t, tc.resp)
			if err := tc.call(c); err != nil {
				t.Fatalf("call: %v", err)
			}
			if got := p.sent(); got != "0,1,2\n"+tc.want {
				t.Fatalf("wire:\n got  %q\n want %q", got, "0,1,2\n"+tc.want)
			}
		})
	}
}

func TestConfigSetSiteRMW(t *testing.T) {
	p := newScriptedPort(
		handshakeResp,
		"3,2,0,0,-32.890000,-68.830000,750,0.250000,0.250000,2026-01-01T00:00:00Z\n",
		"4,3,0,1\n",
		"3,4,0,1,-32.500000,-68.500000,750,0.250000,0.250000,2026-01-01T00:00:00Z\n",
	)
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err != nil {
		t.Fatal(err)
	}
	lat, lon, elev := -32.5, -68.5, 750
	if _, err := c.ConfigSet(ConfigRequest{Lat: &lat, Lon: &lon, Elevation: &elev}); err != nil {
		t.Fatal(err)
	}
	want := "0,1,2\n3,2\n4,3,-32.5,-68.5,750\n3,4\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire:\n got  %q\n want %q", got, want)
	}
}

func TestConfigSetUTCSingle(t *testing.T) {
	p := newScriptedPort(
		handshakeResp,
		"6,2,0,2026-01-01T00:00:00Z\n",
		"3,3,0,0,-32.890000,-68.830000,750,0.250000,0.250000,2026-01-01T00:00:00Z\n",
	)
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	if err := c.handshake(); err != nil {
		t.Fatal(err)
	}
	utc := "2026-01-01T00:00:00Z"
	if _, err := c.ConfigSet(ConfigRequest{Utc: &utc}); err != nil {
		t.Fatal(err)
	}
	want := "0,1,2\n6,2,2026-01-01T00:00:00Z\n3,3\n"
	if got := p.sent(); got != want {
		t.Fatalf("wire:\n got  %q\n want %q", got, want)
	}
}

func TestSyncRequestRejected(t *testing.T) {
	c, p := newClient(t, "16,2,22\n")
	ra, dec := 1.0, -33.0
	err := c.Action(ActionRequest{Action: "sync", Ra: &ra, Dec: &dec})
	pe, ok := err.(*Error)
	if !ok || pe.Code != ResultSyncUnsupported {
		t.Fatalf("want sync_unsupported, got %v", err)
	}
	if got := p.sent(); got != "0,1,2\n16,2,1,-33\n" {
		t.Fatalf("wire: %q", got)
	}
}

func TestCapabilitiesParsing(t *testing.T) {
	c, _ := newClient(t, "1,2,0,NRM-HA,0,300.0000,0.9000,256,1.000000,3.000000,4.500000,6.000000,0.008356,0.033425,0.133698,0.534793,1.069587,2.000000,2.0000,2.0000,8.0000,-180.0000,180.0000,-180.0000,180.0000,-100.0000,100.0000,-150.0000,150.0000,383\n")
	caps, err := c.Capabilities()
	if err != nil {
		t.Fatal(err)
	}
	if caps.Name != "NRM-HA" || caps.Capabilities.Geometry != "german" ||
		caps.Capabilities.MoveAxisMaxDps != 2.0 ||
		len(caps.Capabilities.MoveAxisSpeedsDps) != 5 ||
		caps.Capabilities.MoveAxisSpeedsDps[0] != 0.008356 ||
		!caps.Capabilities.Caps.MeridianFlip ||
		caps.Capabilities.Caps.Sync {
		t.Fatalf("bad capabilities: %+v", caps.Capabilities)
	}
}

func TestStateParsing(t *testing.T) {
	c, _ := newClient(t, "2,2,0,2,1,12345,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n")
	s, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	if s.State != "tracking" || s.Tracking != "sidereal" || s.BootID != 12345 ||
		s.RaSteps != 10 || s.DecSteps != -20 || s.PierSide != "east" ||
		s.Microsteps != 128 || s.ConfigRev != 3 || s.UptimeMs != 1000 {
		t.Fatalf("bad state: %+v", s)
	}
}

func TestQuerySideParsing(t *testing.T) {
	c, _ := newClient(t, "20,2,0,0\n")
	resp, err := c.DestinationSideOfPier(1.5, -33.0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Side != "east" {
		t.Fatalf("side = %q, want east", resp.Side)
	}
}

func TestResultErrorMapping(t *testing.T) {
	c, _ := newClient(t, "11,2,10\n")
	ra, dec, sp := 1.5, -33.0, 3
	err := c.Action(ActionRequest{Action: "goto", Ra: &ra, Dec: &dec, Speed: &sp})
	pe, ok := err.(*Error)
	if !ok {
		t.Fatalf("want *Error, got %T (%v)", err, err)
	}
	if pe.Code != ResultTimeNotSynced || pe.Name != "time_not_synced" {
		t.Fatalf("bad error: %+v", pe)
	}
}

// E199: a CONFIG_SITE write response payload is validated (uint32 config_rev),
// not just its arity.
func TestConfigSiteResponsePayloadValidated(t *testing.T) {
	c, _ := newClient(t,
		"3,2,0,0,-32.890000,-68.830000,750,0.250000,0.250000,2026-01-01T00:00:00Z\n",
		"4,3,0,notanumber\n")
	defer c.Close()
	lat, lon, elev := -32.5, -68.5, 750
	if _, err := c.ConfigSet(ConfigRequest{Lat: &lat, Lon: &lon, Elevation: &elev}); err == nil {
		t.Fatal("non-numeric config_rev accepted")
	}
}

// E199: a CONFIG_UTC write response payload is validated (valid UTC text).
func TestConfigUTCResponsePayloadValidated(t *testing.T) {
	c, _ := newClient(t, "6,2,0,bad\x01utc\n")
	defer c.Close()
	utc := "2026-01-01T00:00:00Z"
	if _, err := c.ConfigSet(ConfigRequest{Utc: &utc}); err == nil {
		t.Fatal("invalid UTC text accepted")
	}
}

// E201: a HANDSHAKE_REQUIRED invalidates the session, and a fresh handshake on a
// new client recovers the identity.
func TestHandshakeRequiredThenFreshHandshake(t *testing.T) {
	c1, _ := newClient(t, "7,2,2\n")
	defer c1.Close()
	err := c1.Control(ControlRequest{Tracking: "sidereal"})
	pe, ok := err.(*Error)
	if !ok || pe.Code != ResultHandshakeRequired {
		t.Fatalf("want handshake_required, got %v", err)
	}

	c2, _ := newClient(t)
	defer c2.Close()
	if c2.Identity().DeviceID != "nrm-ha" {
		t.Fatalf("fresh handshake lost identity: %+v", c2.Identity())
	}
}
