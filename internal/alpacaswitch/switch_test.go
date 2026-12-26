package alpacaswitch

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/ambproto"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/fan"
	"github.com/nmarsollier/mount_panel/internal/fanproto"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// scriptedPort returns one scripted line on Read (after a Write), then blocks.
type scriptedPort struct {
	mu      sync.Mutex
	line    string
	written []byte
	respCh  chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newScriptedPort(line string) *scriptedPort {
	return &scriptedPort{line: line, respCh: make(chan struct{}, 1), closeCh: make(chan struct{})}
}

func (p *scriptedPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
		return copy(buf, p.line), nil
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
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

func (p *scriptedPort) writtenBytes() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.written...)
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

// scriptedFan builds a fan client over a scripted port and installs it as the
// fan singleton (restored on cleanup). Default capabilities speed 1..100,
// rpm 450..2200.
func scriptedFan(t *testing.T, line string) (*fanproto.Client, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(line)
	c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	prev := fan.Get()
	fan.SetInstance(fan.NewForTest(c, 0, 1, 100, 450, 2200))
	t.Cleanup(func() { fan.SetInstance(prev) })
	return c, p
}

// setEAFForSwitch installs a focuser singleton over a scripted port serving the
// given STATE response.
func setEAFForSwitch(t *testing.T, stateLine string) *scriptedPort {
	t.Helper()
	p := newScriptedPort(stateLine)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	prev := eaf.Get()
	eaf.SetInstance(eaf.NewForTest(c, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prev) })
	return p
}

// setAmbForSwitch installs an ambient singleton over a scripted port serving the
// given STATE_ENVIRONMENT response.
func setAmbForSwitch(t *testing.T, envLine string) *scriptedPort {
	t.Helper()
	p := newScriptedPort(envLine)
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	prev := amb.Get()
	amb.SetInstance(amb.NewForTest(c, 0))
	t.Cleanup(func() { amb.SetInstance(prev) })
	return p
}

// setMountForSwitch installs a mount singleton over a scripted port serving the
// given response (STATE for reads, SELECT_CONFIG for writes), for the Fine/High
// policy channel.
func setMountForSwitch(t *testing.T, line string) *scriptedPort {
	t.Helper()
	p := newScriptedPort(line)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	prev := mount.Get()
	mount.SetInstance(mount.NewForTest(c, 9999, true, nil))
	t.Cleanup(func() { mount.SetInstance(prev) })
	return p
}

// mountStateLine builds a 26-field STATE (rest, boot 9999) with the given
// selected_policy (0=Fine, 1=High) and active_config none (2).
func mountStateLine(policy int) string {
	return fmt.Sprintf("2,1,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,%d,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n", policy)
}

// setNoMount installs a disconnected mount singleton so the Fine/High policy
// channel reports unavailable (not connected) instead of crashing on a nil model.
func setNoMount(t *testing.T) {
	t.Helper()
	prev := mount.Get()
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(prev) })
}

// runHandler drives h with the given params and returns the parsed envelope.
// GET params travel in the query string; PUT params in the URL-encoded form body.
func runHandler(t *testing.T, method, query string, h gin.HandlerFunc) alpaca.Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	var req *http.Request
	if method == http.MethodGet {
		req = httptest.NewRequest(method, "/?"+query, nil)
	} else {
		req = httptest.NewRequest(method, "/", strings.NewReader(query))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	h(c)
	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("handler wrote non-JSON: %v", err)
	}
	return r
}

func floatValue(t *testing.T, raw json.RawMessage) float64 {
	t.Helper()
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("Value is not a float: %s (err %v)", raw, err)
	}
	return v
}

// connectSwitch sets the logical Switch connection for a physical-operation test
// and restores the disconnected state on cleanup (ALP20).
func connectSwitch(t *testing.T) {
	t.Helper()
	switchConnected.Store(true)
	t.Cleanup(func() { switchConnected.Store(false) })
}

// ── Static inventory ────────────────────────────────────────────────────────

func TestSwitchStaticInventory(t *testing.T) {
	if maxSwitch != 8 {
		t.Fatalf("maxSwitch = %d, want 8", maxSwitch)
	}
	names := map[int]string{
		0: "Fan Mode", 1: "Manual Fan Speed", 2: "Fan RPM", 3: "Mirror Temperature",
		4: "Ambient Temperature", 5: "Focuser Temperature", 6: "Focuser Enable",
		7: "High Motion Policy",
	}
	for id, name := range names {
		if switchName(id) != name {
			t.Errorf("switchName(%d) = %q, want %q", id, switchName(id), name)
		}
	}
	// Writable channels are the four controls; the sensor channels are read-only.
	for id, writable := range map[int]bool{0: true, 1: true, 2: false, 3: false, 4: false, 5: false, 6: true, 7: true} {
		r := runHandler(t, "GET", fmt.Sprintf("Id=%d", id), getCanWrite)
		if r.ErrorNumber != 0 {
			t.Fatalf("CanWrite(%d) ErrorNumber=%d", id, r.ErrorNumber)
		}
		if string(r.Value) == "true" != writable {
			t.Errorf("CanWrite(%d) = %s, want %v", id, r.Value, writable)
		}
	}
	// Mode and enable bounds are fixed; temperature bounds are fixed physical ranges.
	max0, err0 := switchMax(0)
	if switchMin(0) != 0 || err0 != nil || max0 != 2 || switchStep(0) != 1 {
		t.Errorf("mode bounds = [%v,%v] step %v", switchMin(0), max0, switchStep(0))
	}
	max6, err6 := switchMax(6)
	if switchMin(6) != 0 || err6 != nil || max6 != 1 || switchStep(6) != 1 {
		t.Errorf("enable bounds = [%v,%v] step %v", switchMin(6), max6, switchStep(6))
	}
	// The Fine/High policy channel is a boolean 0..1 control.
	max7, err7 := switchMax(switchHighPolicy)
	if switchMin(switchHighPolicy) != 0 || err7 != nil || max7 != 1 || switchStep(switchHighPolicy) != 1 {
		t.Errorf("policy bounds = [%v,%v] step %v", switchMin(switchHighPolicy), max7, switchStep(switchHighPolicy))
	}
	// The manual-speed range is the static percent contract (1..100), independent
	// of provider connection (ALP29).
	if switchMin(switchManualSpeed) != 1 {
		t.Errorf("manual speed min = %v, want 1", switchMin(switchManualSpeed))
	}
	max1, err1 := switchMax(switchManualSpeed)
	if err1 != nil || max1 != 100 {
		t.Errorf("manual speed max = %v (err %v), want 100", max1, err1)
	}
}

func TestFanModeNameValue(t *testing.T) {
	for v, name := range map[int]string{0: "off", 1: "auto", 2: "manual"} {
		got, ok := fanModeName(v)
		if !ok || got != name {
			t.Errorf("fanModeName(%d) = %q,%v, want %q", v, got, ok, name)
		}
		back, ok := fanModeValue(name)
		if !ok || back != float64(v) {
			t.Errorf("fanModeValue(%q) = %v,%v, want %d", name, back, ok, v)
		}
	}
	if _, ok := fanModeName(3); ok {
		t.Errorf("fanModeName(3) should be invalid")
	}
	if _, ok := fanModeValue("bogus"); ok {
		t.Errorf("fanModeValue(bogus) should be invalid")
	}
}

func TestSwitchInvalidID(t *testing.T) {
	connectSwitch(t)
	r := runHandler(t, "GET", "Id=8", getSwitchValue)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("id 8 ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
	r = runHandler(t, "GET", "Id=-1", getSwitchValue)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("id -1 ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
}

// ── Fan Mode (channel 0) ────────────────────────────────────────────────────

func TestSwitchFanModeReadback(t *testing.T) {
	connectSwitch(t)
	cases := []struct {
		name string
		line string
		want float64
	}{
		{"off", "2,1,0,0,0,0,0,50,0,1,20.00,1,0,0,0\n", 0},
		{"auto", "2,1,0,0,1,1,100,50,2200,1,20.00,1,0,0,0\n", 1},
		{"manual", "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scriptedFan(t, tc.line)
			r := runHandler(t, "GET", "Id=0", getSwitchValue)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if got := floatValue(t, r.Value); got != tc.want {
				t.Errorf("Value=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestSwitchFanModeBoolean(t *testing.T) {
	connectSwitch(t)
	// GetSwitch is true when not at the declared minimum (mode != 0, i.e. AUTO or
	// MANUAL) — never "true means AUTO" or a remembered mode.
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"off", "2,1,0,0,0,0,0,50,0,1,20.00,1,0,0,0\n", false},
		{"auto", "2,1,0,0,1,1,100,50,2200,1,20.00,1,0,0,0\n", true},
		{"manual", "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scriptedFan(t, tc.line)
			r := runHandler(t, "GET", "Id=0", getSwitch)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if string(r.Value) == "true" != tc.want {
				t.Errorf("GetSwitch(0) = %s, want %v", r.Value, tc.want)
			}
		})
	}
}

func TestSwitchSetFanMode(t *testing.T) {
	connectSwitch(t)
	cases := []struct {
		name  string
		value float64
	}{
		{"off", 0}, {"auto", 1}, {"manual", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := scriptedFan(t, "4,1,0\n") // MODE response
			r := runHandler(t, "PUT", fmt.Sprintf("Id=0&Value=%v", tc.value), setSwitchValue)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if len(p.writtenBytes()) == 0 {
				t.Errorf("expected a MODE command to be transmitted")
			}
		})
	}
}

func TestSwitchSetFanModeRejectsInvalid(t *testing.T) {
	connectSwitch(t)
	cases := []struct {
		name  string
		value string
	}{
		{"out of range", "3"},
		{"fractional", "1.5"},
		{"negative", "-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := scriptedFan(t, "4,1,0\n")
			r := runHandler(t, "PUT", fmt.Sprintf("Id=0&Value=%s", tc.value), setSwitchValue)
			if r.ErrorNumber != alpaca.ErrInvalidValue {
				t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
			}
			if len(p.writtenBytes()) != 0 {
				t.Errorf("rejected request transmitted a hardware command: %q", p.writtenBytes())
			}
		})
	}
}

// SetSwitch(true) selects MANUAL (max), SetSwitch(false) selects OFF (min).
func TestSwitchSetFanModeBoolean(t *testing.T) {
	connectSwitch(t)
	for _, tc := range []struct {
		name  string
		state string
	}{
		{"true→manual", "true"},
		{"false→off", "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, p := scriptedFan(t, "4,1,0\n")
			r := runHandler(t, "PUT", fmt.Sprintf("Id=0&State=%s", tc.state), setSwitch)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if len(p.writtenBytes()) == 0 {
				t.Errorf("expected a MODE command to be transmitted")
			}
		})
	}
}

// ── Manual Fan Speed (channel 1) ────────────────────────────────────────────

func TestSwitchManualSpeedReadback(t *testing.T) {
	connectSwitch(t)
	// manual_speed is reported in all three modes, never zero merely because the
	// fan is OFF.
	cases := []struct {
		name string
		line string
		want float64
	}{
		{"off", "2,1,0,0,0,0,0,50,0,1,20.00,1,0,0,0\n", 50},
		{"auto", "2,1,0,0,1,1,100,50,2200,1,20.00,1,0,0,0\n", 50},
		{"manual", "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n", 50},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scriptedFan(t, tc.line)
			r := runHandler(t, "GET", "Id=1", getSwitchValue)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if got := floatValue(t, r.Value); got != tc.want {
				t.Errorf("Value=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestSwitchSetManualSpeed(t *testing.T) {
	connectSwitch(t)
	// A manual-speed write sends only the SPEED command; it never selects a mode.
	_, p := scriptedFan(t, "5,1,0\n") // SPEED response
	r := runHandler(t, "PUT", "Id=1&Value=60", setSwitchValue)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if len(p.writtenBytes()) == 0 {
		t.Errorf("expected a SPEED command to be transmitted")
	}
}

func TestSwitchSetManualSpeedRejectsInvalid(t *testing.T) {
	connectSwitch(t)
	cases := []struct {
		name  string
		value string
	}{
		{"fractional", "60.5"},
		{"zero", "0"},
		{"negative", "-10"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := scriptedFan(t, "5,1,0\n")
			r := runHandler(t, "PUT", fmt.Sprintf("Id=1&Value=%s", tc.value), setSwitchValue)
			if r.ErrorNumber != alpaca.ErrInvalidValue {
				t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
			}
			if len(p.writtenBytes()) != 0 {
				t.Errorf("rejected request transmitted a hardware command")
			}
		})
	}
}

// ── Focuser Enable (channel 6) ──────────────────────────────────────────────

func TestSwitchEnableReadback(t *testing.T) {
	connectSwitch(t)
	cases := []struct {
		name string
		line string
		want float64
	}{
		{"enabled", "2,1,0,0,0,100000,1,1,1,1,0,0,1,20.50,0\n", 1},
		{"disabled", "2,1,0,0,0,100000,1,0,1,1,0,0,1,20.50,0\n", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setEAFForSwitch(t, tc.line)
			r := runHandler(t, "GET", "Id=6", getSwitchValue)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if got := floatValue(t, r.Value); got != tc.want {
				t.Errorf("Value=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestSwitchSetEnable(t *testing.T) {
	connectSwitch(t)
	for _, tc := range []struct {
		name  string
		value string
	}{
		{"enable", "1"},
		{"disable", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := setEAFForSwitch(t, "21,1,0\n") // ENABLE response
			r := runHandler(t, "PUT", fmt.Sprintf("Id=6&Value=%s", tc.value), setSwitchValue)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if len(p.writtenBytes()) == 0 {
				t.Errorf("expected an ENABLE command to be transmitted")
			}
		})
	}
}

func TestSwitchSetEnableRejectsInvalid(t *testing.T) {
	connectSwitch(t)
	for _, tc := range []struct {
		name  string
		value string
	}{
		{"out of range", "2"},
		{"fractional", "0.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := setEAFForSwitch(t, "21,1,0\n")
			r := runHandler(t, "PUT", fmt.Sprintf("Id=6&Value=%s", tc.value), setSwitchValue)
			if r.ErrorNumber != alpaca.ErrInvalidValue {
				t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
			}
			if len(p.writtenBytes()) != 0 {
				t.Errorf("rejected request transmitted a hardware command")
			}
		})
	}
}

func TestSwitchEnableDisconnected(t *testing.T) {
	connectSwitch(t)
	// A disconnected provider surfaces as NotConnected (1031), never a fabricated
	// success or a zero readback.
	prev := eaf.Get()
	eaf.SetInstance(eaf.NewForTest(nil, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prev) })

	r := runHandler(t, "GET", "Id=6", getSwitchValue)
	if r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("read ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	r = runHandler(t, "PUT", "Id=6&Value=1", setSwitchValue)
	if r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("write ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

// ── Read-only channels (2–5) ────────────────────────────────────────────────

func TestSwitchReadOnlyChannelsWriteRejected(t *testing.T) {
	connectSwitch(t)
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n")
	for _, id := range []int{2, 3, 4, 5} {
		r := runHandler(t, "PUT", fmt.Sprintf("Id=%d&Value=1", id), setSwitchValue)
		if r.ErrorNumber != alpaca.ErrNotImplemented {
			t.Errorf("setSwitchValue(%d) ErrorNumber=%d, want %d", id, r.ErrorNumber, alpaca.ErrNotImplemented)
		}
	}
}

func TestSwitchMirrorTemperatureUnavailable(t *testing.T) {
	connectSwitch(t)
	// An unavailable mirror reading maps to InvalidOperation (1035) — a temporary
	// condition preventing the value being returned — never a fabricated value and
	// never NotImplemented (ALP27/ALP34).
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,0,0.00,0,0,0,0\n")
	r := runHandler(t, "GET", "Id=3", getSwitchValue)
	if r.ErrorNumber != alpaca.ErrInvalidOperation {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidOperation)
	}
}

func TestSwitchMirrorTemperatureValidZero(t *testing.T) {
	connectSwitch(t)
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,0.00,1,0,0,0\n")
	r := runHandler(t, "GET", "Id=3", getSwitchValue)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if got := floatValue(t, r.Value); got != 0 {
		t.Errorf("Value=%v, want 0", got)
	}
}

func TestSwitchAmbientTemperature(t *testing.T) {
	connectSwitch(t)
	setAmbForSwitch(t, "3,1,0,0,1,21.50,45.00,10.00\n")
	r := runHandler(t, "GET", "Id=4", getSwitchValue)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if got := floatValue(t, r.Value); got != 21.50 {
		t.Errorf("Value=%v, want 21.50", got)
	}
}

func TestSwitchFocuserTemperatureReadOnly(t *testing.T) {
	connectSwitch(t)
	setEAFForSwitch(t, "2,1,0,0,0,100000,1,1,1,1,0,0,1,20.50,0\n")
	r := runHandler(t, "GET", "Id=5", getSwitchValue)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if got := floatValue(t, r.Value); got != 20.50 {
		t.Errorf("Value=%v, want 20.50", got)
	}
}

// ── Provider independence ───────────────────────────────────────────────────

func TestSwitchProviderIndependence(t *testing.T) {
	connectSwitch(t)
	// Fan and EAF are disconnected; only AMB is available. Channel 4 still
	// resolves, and the other channels surface their own provider errors without
	// cross-provider propagation.
	setAmbForSwitch(t, "3,1,0,0,1,21.50,45.00,10.00\n")
	prevFan := fan.Get()
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	t.Cleanup(func() { fan.SetInstance(prevFan) })
	prevEAF := eaf.Get()
	eaf.SetInstance(eaf.NewForTest(nil, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prevEAF) })

	if r := runHandler(t, "GET", "Id=4", getSwitchValue); r.ErrorNumber != 0 {
		t.Fatalf("ambient ErrorNumber=%d, want 0 (independent)", r.ErrorNumber)
	}
	if r := runHandler(t, "GET", "Id=0", getSwitchValue); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("fan mode ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	if r := runHandler(t, "GET", "Id=6", getSwitchValue); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("enable ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	// The inventory is unchanged by provider availability.
	if maxSwitch != 8 {
		t.Fatalf("maxSwitch changed to %d", maxSwitch)
	}
}

// ── Async identifier validation (ALP28) ─────────────────────────────────────

func TestSwitchAsyncIdentifierValidation(t *testing.T) {
	r := runHandler(t, "GET", "Id=8", getCanAsync)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("CanAsync(8) ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
	r = runHandler(t, "GET", "Id=0", getCanAsync)
	if r.ErrorNumber != 0 || string(r.Value) != "false" {
		t.Fatalf("CanAsync(0) = %s (err %d), want false/0", r.Value, r.ErrorNumber)
	}
}

// ── SetSwitchName (ALP26) ───────────────────────────────────────────────────

func TestSwitchSetSwitchNameUnsupported(t *testing.T) {
	r := runHandler(t, "PUT", "Id=0&Name=Foo", setSwitchName)
	if r.ErrorNumber != alpaca.ErrNotImplemented {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotImplemented)
	}
}

// ── DeviceState consistency ─────────────────────────────────────────────────

func TestSwitchDeviceState(t *testing.T) {
	connectSwitch(t)
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n")
	setEAFForSwitch(t, "2,1,0,0,0,100000,1,1,1,1,0,0,1,20.50,0\n")
	setAmbForSwitch(t, "3,1,0,0,1,21.50,45.00,10.00\n")
	setNoMount(t)

	r := runHandler(t, "GET", "", getDeviceState)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}

	var entries []alpaca.StateEntry
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState Value is not an array: %v", err)
	}
	byName := map[string]float64{}
	byBool := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name, "GetSwitchValue") {
			var f float64
			if err := json.Unmarshal(e.Value, &f); err == nil {
				byName[e.Name] = f
			}
		} else {
			var b bool
			if err := json.Unmarshal(e.Value, &b); err == nil {
				byBool[e.Name] = b
			}
		}
	}
	// Manual speed is 50 (not zero in MANUAL); boolean state = value != min.
	if byName["GetSwitchValue1"] != 50 {
		t.Errorf("GetSwitchValue1 = %v, want 50", byName["GetSwitchValue1"])
	}
	// Fan Mode (channel 0) is MANUAL=2; its boolean state is true (2 != min 0).
	if byName["GetSwitchValue0"] != 2 {
		t.Errorf("GetSwitchValue0 = %v, want 2", byName["GetSwitchValue0"])
	}
	if byBool["GetSwitch0"] != true {
		t.Errorf("GetSwitch0 = %v, want true", byBool["GetSwitch0"])
	}
}

// ── R01: numeric validation before integer conversion ──────────────────────

// TestSwitchSetValueRejectsOverflow verifies that missing, malformed, fractional,
// non-finite and out-of-range values are rejected as InvalidValue before any
// integer conversion or hardware command (R01). Disconnected providers confirm
// the rejection happens before the model is reached.
func TestSwitchSetValueRejectsOverflow(t *testing.T) {
	connectSwitch(t)
	cases := []struct {
		name  string
		query string
	}{
		{"mode missing value", "Id=0"},
		{"mode malformed", "Id=0&Value=abc"},
		{"mode huge finite", "Id=0&Value=1e20"},
		{"mode huge finite 2", "Id=0&Value=1e300"},
		{"mode NaN", "Id=0&Value=NaN"},
		{"mode Inf", "Id=0&Value=Inf"},
		{"speed huge finite", "Id=1&Value=1e20"},
		{"speed above range", "Id=1&Value=101"},
		{"speed below range", "Id=1&Value=0"},
		{"enable huge finite", "Id=6&Value=1e20"},
		{"enable above range", "Id=6&Value=2"},
		{"enable below range", "Id=6&Value=-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
			t.Cleanup(func() { fan.SetInstance(nil) })
			prevEAF := eaf.Get()
			eaf.SetInstance(eaf.NewForTest(nil, 0, 0, 200000))
			t.Cleanup(func() { eaf.SetInstance(prevEAF) })

			r := runHandler(t, "PUT", tc.query, setSwitchValue)
			if r.ErrorNumber != alpaca.ErrInvalidValue {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
			}
		})
	}
}

// TestSwitchSetManualSpeedBoundaries verifies the manual-speed channel accepts
// its declared boundary values (1 and 100).
func TestSwitchSetManualSpeedBoundaries(t *testing.T) {
	connectSwitch(t)
	for _, v := range []string{"1", "100"} {
		t.Run(v, func(t *testing.T) {
			_, p := scriptedFan(t, "5,1,0\n")
			r := runHandler(t, "PUT", "Id=1&Value="+v, setSwitchValue)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if len(p.writtenBytes()) == 0 {
				t.Errorf("expected a SPEED command")
			}
		})
	}
}

// ── R02: logical Switch connection ownership ───────────────────────────────

func TestSwitchLogicalConnectionIndependentOfFan(t *testing.T) {
	switchConnected.Store(false)
	// FAN is physically disconnected; the logical Switch connection is its own.
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	t.Cleanup(func() { fan.SetInstance(nil) })

	if r := runHandler(t, "PUT", "Connected=true", putConnected); r.ErrorNumber != 0 {
		t.Fatalf("putConnected ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, "GET", "", getConnected); string(r.Value) != "true" {
		t.Fatalf("getConnected = %s, want true", r.Value)
	}
	if r := runHandler(t, "PUT", "Connected=false", putConnected); r.ErrorNumber != 0 {
		t.Fatalf("putDisconnect ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, "GET", "", getConnected); string(r.Value) != "false" {
		t.Fatalf("getConnected = %s, want false", r.Value)
	}
}

// ── R03: EAF enable during operational faults ──────────────────────────────

func TestSwitchEnableDuringFault(t *testing.T) {
	connectSwitch(t)
	cases := []struct {
		name string
		line string
		want int
	}{
		{"motor error state", "21,1,13\n", alpaca.ErrDriverError},
		{"lost session", "21,1,2\n", alpaca.ErrNotConnected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setEAFForSwitch(t, tc.line)
			r := runHandler(t, "PUT", "Id=6&Value=1", setSwitchValue)
			if r.ErrorNumber != tc.want {
				t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, tc.want)
			}
		})
	}
}

// ── R06: availability, DeviceState and identifier coverage ─────────────────

func TestSwitchDeviceStatePartialAvailability(t *testing.T) {
	connectSwitch(t)
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n")
	prevEAF := eaf.Get()
	eaf.SetInstance(eaf.NewForTest(nil, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prevEAF) })
	prevAmb := amb.Get()
	amb.SetInstance(amb.NewForTest(nil, 0))
	t.Cleanup(func() { amb.SetInstance(prevAmb) })
	setNoMount(t)

	r := runHandler(t, "GET", "", getDeviceState)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var entries []alpaca.StateEntry
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState Value is not an array: %v", err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	if !names["GetSwitchValue1"] {
		t.Errorf("Fan Manual Speed missing from DeviceState")
	}
	if names["GetSwitchValue4"] || names["GetSwitchValue6"] {
		t.Errorf("unavailable provider channels should be omitted, got %v", names)
	}
}

func TestSwitchAllProvidersUnavailable(t *testing.T) {
	connectSwitch(t)
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	t.Cleanup(func() { fan.SetInstance(nil) })
	prevEAF := eaf.Get()
	eaf.SetInstance(eaf.NewForTest(nil, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prevEAF) })
	prevAmb := amb.Get()
	amb.SetInstance(amb.NewForTest(nil, 0))
	t.Cleanup(func() { amb.SetInstance(prevAmb) })
	setNoMount(t)

	if maxSwitch != 8 {
		t.Fatalf("maxSwitch = %d, want 8", maxSwitch)
	}
	for id := 0; id < maxSwitch; id++ {
		if switchName(id) == "" {
			t.Errorf("switchName(%d) is empty", id)
		}
	}
	for id := 0; id < maxSwitch; id++ {
		r := runHandler(t, "GET", fmt.Sprintf("Id=%d", id), getSwitchValue)
		if r.ErrorNumber == 0 {
			t.Errorf("channel %d returned a value with all providers unavailable", id)
		}
	}
}

func TestSwitchInvalidIDAllMembers(t *testing.T) {
	connectSwitch(t)
	members := []struct {
		name    string
		method  string
		query   string
		handler gin.HandlerFunc
	}{
		{"getSwitch", "GET", "Id=8", getSwitch},
		{"getSwitchValue", "GET", "Id=8", getSwitchValue},
		{"getCanWrite", "GET", "Id=8", getCanWrite},
		{"getSwitchName", "GET", "Id=8", getSwitchName},
		{"getSwitchDescription", "GET", "Id=8", getSwitchDescription},
		{"setSwitchName", "PUT", "Id=8&Name=X", setSwitchName},
		{"getMinSwitchValue", "GET", "Id=8", getMinSwitchValue},
		{"getMaxSwitchValue", "GET", "Id=8", getMaxSwitchValue},
		{"getSwitchStep", "GET", "Id=8", getSwitchStep},
		{"setSwitch", "PUT", "Id=8&State=true", setSwitch},
		{"setSwitchValue", "PUT", "Id=8&Value=1", setSwitchValue},
		{"getCanAsync", "GET", "Id=8", getCanAsync},
		{"setAsync", "PUT", "Id=8&State=true", setAsync},
		{"setAsyncValue", "PUT", "Id=8&Value=1", setAsyncValue},
		{"getStateChangeComplete", "GET", "Id=8", getStateChangeComplete},
		{"cancelAsync", "PUT", "Id=8", cancelAsync},
	}
	for _, m := range members {
		t.Run(m.name, func(t *testing.T) {
			r := runHandler(t, m.method, m.query, m.handler)
			if r.ErrorNumber != alpaca.ErrInvalidValue {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
			}
		})
	}
}

// ── ALP34: unavailable-measurement classification ───────────────────────────

// TestSwitchUnavailableReadConsistent verifies that GetSwitch and GetSwitchValue
// report the same InvalidOperation error (1035) for the same unavailable channel
// — the ISwitchV3 "temporary condition that prevents the value being returned"
// exception — never a fabricated value and never NotImplemented.
func TestSwitchUnavailableReadConsistent(t *testing.T) {
	connectSwitch(t)
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,0,0.00,0,0,0,0\n") // mirror invalid
	for _, tc := range []struct {
		name    string
		handler gin.HandlerFunc
	}{
		{"getSwitchValue", getSwitchValue},
		{"getSwitch", getSwitch},
	} {
		r := runHandler(t, "GET", "Id=3", tc.handler)
		if r.ErrorNumber != alpaca.ErrInvalidOperation {
			t.Errorf("%s(3) ErrorNumber=%d, want %d", tc.name, r.ErrorNumber, alpaca.ErrInvalidOperation)
		}
	}
}

// TestSwitchAmbientUnavailable maps an absent ambient reading to the
// InvalidOperation error (temporary condition), consistent with the mirror channel.
func TestSwitchAmbientUnavailable(t *testing.T) {
	connectSwitch(t)
	setAmbForSwitch(t, "3,1,0,1,0,0.00,0.00,0.00\n") // SENSOR_ABSENT → all readings nil
	r := runHandler(t, "GET", "Id=4", getSwitchValue)
	if r.ErrorNumber != alpaca.ErrInvalidOperation {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidOperation)
	}
}

// ── ALP29: channel metadata ──────────────────────────────────────────────────

// TestSwitchManualSpeedMetadataStatic verifies the manual-speed range is the
// static percent contract (1..100) before connection and after disconnection —
// never fabricated from a zero-initialised model field.
func TestSwitchManualSpeedMetadataStatic(t *testing.T) {
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0)) // disconnected: capabilities zeroed
	t.Cleanup(func() { fan.SetInstance(nil) })

	if r := runHandler(t, "GET", "Id=1", getMinSwitchValue); r.ErrorNumber != 0 || floatValue(t, r.Value) != 1 {
		t.Errorf("MinSwitchValue(1) = %s (err %d), want 1", r.Value, r.ErrorNumber)
	}
	if r := runHandler(t, "GET", "Id=1", getMaxSwitchValue); r.ErrorNumber != 0 || floatValue(t, r.Value) != 100 {
		t.Errorf("MaxSwitchValue(1) = %s (err %d), want 100", r.Value, r.ErrorNumber)
	}
}

// TestSwitchRPMMetadataCapabilityDerived verifies the RPM range: min 0 (off) is
// static, the max is firmware-declared (2200) and is reported as NotConnected —
// not a fabricated zero — while the FAN provider is disconnected.
func TestSwitchRPMMetadataCapabilityDerived(t *testing.T) {
	// Disconnected: capability unknown → NotConnected, never 0.
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	t.Cleanup(func() { fan.SetInstance(nil) })

	if r := runHandler(t, "GET", "Id=2", getMinSwitchValue); r.ErrorNumber != 0 || floatValue(t, r.Value) != 0 {
		t.Errorf("MinSwitchValue(2) = %s (err %d), want 0", r.Value, r.ErrorNumber)
	}
	if r := runHandler(t, "GET", "Id=2", getMaxSwitchValue); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("MaxSwitchValue(2) ErrorNumber=%d, want %d (not connected)", r.ErrorNumber, alpaca.ErrNotConnected)
	}

	// Connected: capability 2200, then disconnected again → NotConnected (recovery
	// path without replaying a fabricated range).
	_, _ = scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n")
	if r := runHandler(t, "GET", "Id=2", getMaxSwitchValue); r.ErrorNumber != 0 || floatValue(t, r.Value) != 2200 {
		t.Errorf("MaxSwitchValue(2) = %s (err %d), want 2200", r.Value, r.ErrorNumber)
	}
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	if r := runHandler(t, "GET", "Id=2", getMaxSwitchValue); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("MaxSwitchValue(2) after disconnect ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

// ── Boolean semantics (ALP24): nonzero minimum ───────────────────────────────

// TestSwitchManualSpeedBoolean verifies GetSwitch for a channel with a nonzero
// minimum (manual speed, min 1): false at the minimum, true above it.
func TestSwitchManualSpeedBoolean(t *testing.T) {
	connectSwitch(t)
	// manual_speed = 1 (the minimum) → false.
	scriptedFan(t, "2,1,0,0,2,1,1,1,500,1,20.00,1,0,0,0\n")
	if r := runHandler(t, "GET", "Id=1", getSwitch); r.ErrorNumber != 0 || string(r.Value) != "false" {
		t.Errorf("GetSwitch(1) at min = %s (err %d), want false", r.Value, r.ErrorNumber)
	}

	// manual_speed = 50 (above minimum) → true.
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n")
	if r := runHandler(t, "GET", "Id=1", getSwitch); r.ErrorNumber != 0 || string(r.Value) != "true" {
		t.Errorf("GetSwitch(1) above min = %s (err %d), want true", r.Value, r.ErrorNumber)
	}
}

// TestSwitchNegativeTemperature verifies a valid negative mirror reading is
// returned exactly (the min is -55, so a negative value is valid and not
// treated as an unavailable measurement).
func TestSwitchNegativeTemperature(t *testing.T) {
	connectSwitch(t)
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,-10.00,1,0,0,0\n")
	r := runHandler(t, "GET", "Id=3", getSwitchValue)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if got := floatValue(t, r.Value); got != -10 {
		t.Errorf("Value=%v, want -10", got)
	}
	// GetSwitch for a negative-min channel: -10 != -55 → true (not at minimum).
	if r := runHandler(t, "GET", "Id=3", getSwitch); r.ErrorNumber != 0 || string(r.Value) != "true" {
		t.Errorf("GetSwitch(3) = %s (err %d), want true", r.Value, r.ErrorNumber)
	}
}

// ── DeviceState TimeStamp ────────────────────────────────────────────────────

func TestSwitchDeviceStateTimeStamp(t *testing.T) {
	connectSwitch(t)
	scriptedFan(t, "2,1,0,0,2,1,50,50,1200,1,20.00,1,0,0,0\n")
	setEAFForSwitch(t, "2,1,0,0,0,100000,1,1,1,1,0,0,1,20.50,0\n")
	setAmbForSwitch(t, "3,1,0,0,1,21.50,45.00,10.00\n")
	setNoMount(t)
	r := runHandler(t, "GET", "", getDeviceState)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var entries []alpaca.StateEntry
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState Value is not an array: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.Name == "TimeStamp" {
			found = true
			var s string
			if err := json.Unmarshal(e.Value, &s); err != nil || s == "" {
				t.Errorf("TimeStamp Value is not a non-empty string: %s", e.Value)
			}
		}
	}
	if !found {
		t.Errorf("DeviceState does not include a TimeStamp entry")
	}
}

// ── ALP27 residual: error classification (ISwitchV3 CP4.7) ──────────────────

// TestSwitchErrorClassification locks in the ISwitchV3 GetSwitch/GetSwitchValue
// exception mapping: a temporary condition (unavailable measurement, missing or
// in-flux position reference) is InvalidOperation; a hardware/driver fault is the
// driver error; a domain rejection / out-of-range representation is InvalidValue;
// a lost session or plain disconnect is NotConnected.
func TestSwitchErrorClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"mirror unavailable", fan.ErrUnavailable, alpaca.ErrInvalidOperation},
		{"ambient unavailable", amb.ErrUnavailable, alpaca.ErrInvalidOperation},
		{"focuser temperature unavailable", eaf.ErrUnavailable, alpaca.ErrInvalidOperation},
		{"motor error", eaf.ErrMotorError, alpaca.ErrDriverError},
		{"no reference", eaf.ErrNoReference, alpaca.ErrInvalidOperation},
		{"counter changed", eaf.ErrCounterChanged, alpaca.ErrInvalidOperation},
		{"position range", eaf.ErrPositionRange, alpaca.ErrInvalidValue},
		{"eaf error state", &eafproto.Error{Code: eafproto.ResultErrorState}, alpaca.ErrDriverError},
		{"eaf handshake required", &eafproto.Error{Code: eafproto.ResultHandshakeRequired}, alpaca.ErrNotConnected},
		{"eaf out of range", &eafproto.Error{Code: eafproto.ResultOutOfRange}, alpaca.ErrInvalidValue},
		{"fan error state", &fanproto.Error{Code: fanproto.ResultErrorState}, alpaca.ErrDriverError},
		{"fan handshake required", &fanproto.Error{Code: fanproto.ResultHandshakeRequired}, alpaca.ErrNotConnected},
		{"plain disconnect", errors.New("disconnected"), alpaca.ErrNotConnected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := switchErrorNumber(tc.err); got != tc.want {
				t.Errorf("switchErrorNumber(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}

// TestSwitchOperationsRequireConnection verifies both the physical operations and
// the operational reads are rejected with NotConnected when the logical Switch is
// disconnected, and that no command is transmitted (ALP20/R01).
func TestSwitchOperationsRequireConnection(t *testing.T) {
	switchConnected.Store(false)
	t.Cleanup(func() { switchConnected.Store(false) })
	_, p := scriptedFan(t, "4,1,0\n") // MODE response

	r := runHandler(t, "PUT", "Id=0&Value=0", setSwitchValue)
	if r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("write ErrorNumber=%d, want %d (Not Connected)", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	if len(p.writtenBytes()) != 0 {
		t.Errorf("disconnected Switch transmitted a command: %q", p.writtenBytes())
	}

	// Operational reads are gated too, without touching the provider.
	if r := runHandler(t, "GET", "Id=0", getSwitchValue); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("read ErrorNumber=%d, want %d (Not Connected)", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	if r := runHandler(t, "GET", "", getDeviceState); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("devicestate ErrorNumber=%d, want %d (Not Connected)", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

// ── Fine/High motion policy channel (MOUNT v6) ─────────────────────────────

func TestSwitchHighPolicyReadback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy int
		want   float64
		wantB  string
	}{
		{"fine", 0, 0, "false"},
		{"high", 1, 1, "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setMountForSwitch(t, mountStateLine(tc.policy))
			connectSwitch(t)

			r := runHandler(t, "GET", "Id=7", getSwitchValue)
			if r.ErrorNumber != 0 || floatValue(t, r.Value) != tc.want {
				t.Fatalf("value ErrorNumber=%d value=%s, want %v", r.ErrorNumber, r.Value, tc.want)
			}
			rb := runHandler(t, "GET", "Id=7", getSwitch)
			if rb.ErrorNumber != 0 || string(rb.Value) != tc.wantB {
				t.Fatalf("bool ErrorNumber=%d value=%s, want %s", rb.ErrorNumber, rb.Value, tc.wantB)
			}
		})
	}
}

func TestSwitchSetHighPolicy(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		want  string
	}{
		{"fine", "0", "18,1,0\n"},
		{"high", "1", "18,1,1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := setMountForSwitch(t, "18,1,0\n")
			connectSwitch(t)
			r := runHandler(t, "PUT", "Id=7&Value="+tc.value, setSwitchValue)
			if r.ErrorNumber != 0 {
				t.Fatalf("write ErrorNumber=%d", r.ErrorNumber)
			}
			if got := string(p.writtenBytes()); got != tc.want {
				t.Fatalf("wire = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSwitchSetHighPolicyBoolean(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state string
		want  string
	}{
		{"fine", "false", "18,1,0\n"},
		{"high", "true", "18,1,1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := setMountForSwitch(t, "18,1,0\n")
			connectSwitch(t)
			r := runHandler(t, "PUT", "Id=7&State="+tc.state, setSwitch)
			if r.ErrorNumber != 0 {
				t.Fatalf("write ErrorNumber=%d", r.ErrorNumber)
			}
			if got := string(p.writtenBytes()); got != tc.want {
				t.Fatalf("wire = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSwitchSetHighPolicyRejectsInvalid(t *testing.T) {
	setMountForSwitch(t, "18,1,0\n")
	connectSwitch(t)
	for _, v := range []string{"2", "-1", "1.5"} {
		r := runHandler(t, "PUT", "Id=7&Value="+v, setSwitchValue)
		if r.ErrorNumber != alpaca.ErrInvalidValue {
			t.Errorf("Value=%s ErrorNumber=%d, want InvalidValue", v, r.ErrorNumber)
		}
	}
}

func TestSwitchHighPolicyDisconnected(t *testing.T) {
	prev := mount.Get()
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(prev) })
	connectSwitch(t)

	if r := runHandler(t, "GET", "Id=7", getSwitchValue); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("read ErrorNumber=%d, want NotConnected", r.ErrorNumber)
	}
	if r := runHandler(t, "PUT", "Id=7&Value=1", setSwitchValue); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("write ErrorNumber=%d, want NotConnected", r.ErrorNumber)
	}
}
