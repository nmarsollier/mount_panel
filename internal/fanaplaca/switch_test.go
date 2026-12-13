package fanaplaca

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/fan"
	"github.com/nmarsollier/mount_panel/internal/fanproto"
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

// TestSwitchConnectedBounds verifies the Alpaca Switch channel bounds derive from
// the firmware-declared capabilities of a connected session (FAN08-B).
func TestSwitchConnectedBounds(t *testing.T) {
	fan.SetInstance(fan.NewForTest(nil, 0, 10, 90, 100, 900))

	if got := switchMin(switchFanSpeed); got != 10 {
		t.Errorf("speed min = %v, want 10", got)
	}
	if got := switchMax(switchFanSpeed); got != 90 {
		t.Errorf("speed max = %v, want 90", got)
	}
	if got := switchMin(switchFanRPM); got != 0 {
		t.Errorf("rpm min = %v, want 0 (off)", got)
	}
	if got := switchMax(switchFanRPM); got != 900 {
		t.Errorf("rpm max = %v, want 900", got)
	}
}

// TestSwitchConnectedMirrorTemperature verifies a valid zero mirror temperature
// is a successful zero measurement and an unavailable reading maps to 1027.
func TestSwitchConnectedMirrorTemperature(t *testing.T) {
	cases := []struct {
		name      string
		line      string
		want      int // 0 = success, 1027 = not connected
		wantValue float64
	}{
		{"valid zero", "2,1,0,0,1,1,100,100,2200,1,0.00,1,0,0,0\n", 0, 0},
		{"unavailable", "2,1,0,0,1,1,100,100,2200,0,0.00,0,0,0,0\n", alpaca.ErrNotConnected, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newScriptedPort(tc.line)
			c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
			t.Cleanup(func() { c.Close() })
			fan.SetInstance(fan.NewForTest(c, 0, 1, 100, 450, 2200))

			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest("GET", "/?Id=3", nil)
			getSwitchValue(ctx)

			var r alpaca.Response
			if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
				t.Fatalf("non-JSON: %v", err)
			}
			if r.ErrorNumber != tc.want {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, tc.want)
			}
			if tc.want == 0 {
				var v float64
				if err := json.Unmarshal(r.Value, &v); err != nil || v != tc.wantValue {
					t.Errorf("Value=%s, want %v (err %v)", r.Value, tc.wantValue, err)
				}
			}
		})
	}
}

// TestSwitchReadHandlersNotConnected drives the read handlers with the fan
// disconnected and asserts ErrorNumber=1027 (Not Connected), never a fabricated
// reading (FAN08). It covers the mirror-temperature channel (id 3), whose
// unavailable reading must also map to 1027 per FAN spec §6.2.1.
func TestSwitchReadHandlersNotConnected(t *testing.T) {
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))

	for _, id := range []string{"0", "2", "3"} { // power, rpm, mirror temperature
		t.Run("getswitchvalue/"+id, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("GET", "/?Id="+id, nil)
			getSwitchValue(c)

			var r alpaca.Response
			if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
				t.Fatalf("handler wrote non-JSON: %v", err)
			}
			if r.ErrorNumber != alpaca.ErrNotConnected {
				t.Errorf("ErrorNumber=%d, want %d (Not Connected)", r.ErrorNumber, alpaca.ErrNotConnected)
			}
		})
	}
}

// TestSwitchWriteHandlersNotConnected documents the existing write error
// mapping: a write with the fan disconnected surfaces as InvalidValue (1025),
// never NotConnected (FAN08 preserves the existing external mapping).
func TestSwitchWriteHandlersNotConnected(t *testing.T) {
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("PUT", "/?Id=0&State=true", nil)
	setSwitch(c)

	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("handler wrote non-JSON: %v", err)
	}
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Errorf("ErrorNumber=%d, want %d (Invalid Value)", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
}

// TestSwitchBoundsDisconnected verifies the channel bounds are 0 when the fan is
// disconnected (no cached capabilities), so no fabricated bound is advertised.
func TestSwitchBoundsDisconnected(t *testing.T) {
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	if switchMin(switchFanSpeed) != 0 || switchMax(switchFanSpeed) != 0 {
		t.Errorf("speed bounds should be 0 when disconnected, got %v..%v",
			switchMin(switchFanSpeed), switchMax(switchFanSpeed))
	}
	if switchMax(switchFanRPM) != 0 {
		t.Errorf("rpm max should be 0 when disconnected, got %v", switchMax(switchFanRPM))
	}
}

// ── Channel 5: Focuser Temperature (MP09) ────────────────────────────────────

// setEAFForSwitch installs a focuser singleton over a scripted port serving the
// given STATE response, and restores the previous singleton on cleanup.
func setEAFForSwitch(t *testing.T, stateLine string) {
	t.Helper()
	p := newScriptedPort(stateLine)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	prev := eaf.Get()
	eaf.SetInstance(eaf.NewForTest(c, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prev) })
}

func TestSwitchMaxSwitchSix(t *testing.T) {
	if maxSwitch != 6 {
		t.Fatalf("maxSwitch = %d, want 6", maxSwitch)
	}
	if switchName(switchFocuserTemp) != "Focuser Temperature" {
		t.Fatalf("switchName(5) = %q", switchName(switchFocuserTemp))
	}
	// Channel bounds reflect the DS18B20 physical range; step matches the other
	// thermal channels.
	if switchMin(switchFocuserTemp) != -55 || switchMax(switchFocuserTemp) != 125 || switchStep(switchFocuserTemp) != 0.1 {
		t.Fatalf("focuser bounds = [%v,%v] step %v, want [-55,125] step 0.1",
			switchMin(switchFocuserTemp), switchMax(switchFocuserTemp), switchStep(switchFocuserTemp))
	}
}

func TestSwitchFocuserTemperatureChannel(t *testing.T) {
	cases := []struct {
		name      string
		line      string
		want      int // 0 = success, 1031 = not connected (unavailable)
		wantValue float64
	}{
		{"valid", "2,1,0,0,0,100000,1,1,1,1,0,0,1,20.50,0\n", 0, 20.50},
		{"valid zero", "2,1,0,0,0,100000,1,1,1,1,0,0,1,0.00,0\n", 0, 0},
		{"negative", "2,1,0,0,0,100000,1,1,1,1,0,0,1,-10.00,0\n", 0, -10.0},
		{"unavailable", "2,1,0,0,0,100000,1,1,1,1,0,0,0,0.00,0\n", alpaca.ErrNotConnected, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setEAFForSwitch(t, tc.line)

			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest("GET", "/?Id=5", nil)
			getSwitchValue(ctx)

			var r alpaca.Response
			if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
				t.Fatalf("non-JSON: %v", err)
			}
			if r.ErrorNumber != tc.want {
				t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, tc.want)
			}
			if tc.want == 0 {
				var v float64
				if err := json.Unmarshal(r.Value, &v); err != nil || v != tc.wantValue {
					t.Fatalf("Value=%s, want %v (err %v)", r.Value, tc.wantValue, err)
				}
			}
		})
	}
}

func TestSwitchFocuserTemperatureReadOnly(t *testing.T) {
	setEAFForSwitch(t, "2,1,0,0,0,100000,1,1,1,1,0,0,1,20.50,0\n")

	// Channel 5 is read-only: CanWrite=false.
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/?Id=5", nil)
	getCanWrite(c)
	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("non-JSON: %v", err)
	}
	if string(r.Value) != "false" {
		t.Fatalf("CanWrite(5) = %s, want false", r.Value)
	}

	// setSwitch on channel 5 is rejected as not-implemented (read-only).
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest("PUT", "/?Id=5&State=true", nil)
	setSwitch(c2)
	var r2 alpaca.Response
	if err := json.Unmarshal(w2.Body.Bytes(), &r2); err != nil {
		t.Fatalf("non-JSON: %v", err)
	}
	if r2.ErrorNumber != alpaca.ErrNotImplemented {
		t.Fatalf("setSwitch(5) ErrorNumber=%d, want %d (read-only)", r2.ErrorNumber, alpaca.ErrNotImplemented)
	}
}

func TestSwitchInvalidID(t *testing.T) {
	// id 6 is out of range (maxSwitch=6).
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/?Id=6", nil)
	getSwitchValue(c)
	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("non-JSON: %v", err)
	}
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
}

// TestSwitchChannel5Independent verifies channel 5 does not depend on a valid
// FAN or AMB reading: with the fan and amb disconnected, the focuser
// temperature still resolves.
func TestSwitchChannel5Independent(t *testing.T) {
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	t.Cleanup(func() { fan.SetInstance(nil) })
	setEAFForSwitch(t, "2,1,0,0,0,100000,1,1,1,1,0,0,1,20.50,0\n")

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest("GET", "/?Id=5", nil)
	getSwitchValue(ctx)

	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("non-JSON: %v", err)
	}
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0 (independent of fan/amb)", r.ErrorNumber)
	}
	var v float64
	if err := json.Unmarshal(r.Value, &v); err != nil || v != 20.50 {
		t.Fatalf("Value=%s, want 20.50 (err %v)", r.Value, err)
	}
}
