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
