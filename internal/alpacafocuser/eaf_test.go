package alpacafocuser

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	"github.com/nmarsollier/mount_panel/internal/proto"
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

// newConnectedEAF installs a connected focuser model over a scripted port with
// the nominal firmware limits, and restores the previous singleton on cleanup.
func newConnectedEAF(t *testing.T, responses ...string) *scriptedPort {
	t.Helper()
	p := newScriptedPort(responses...)
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })

	prev := eaf.Get()
	eaf.SetInstance(eaf.NewForTest(c, 12345, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prev) })
	return p
}

// do performs a handler call and decodes the Alpaca response envelope. GET
// params travel in the query string; PUT params in the URL-encoded form body.
func do(t *testing.T, method, target string, handler func(*gin.Context)) alpaca.Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	if method == http.MethodPut {
		u, _ := url.Parse(target)
		c.Request = httptest.NewRequest(method, u.Path, strings.NewReader(u.RawQuery))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		c.Request = httptest.NewRequest(method, target, nil)
	}
	handler(c)
	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("handler wrote non-JSON: %v (%s)", err, w.Body.String())
	}
	return r
}

func TestGetMaxStepMaxIncrementConnected(t *testing.T) {
	newConnectedEAF(t)
	if r := do(t, "GET", "/", getMaxStep); r.ErrorNumber != 0 {
		t.Fatalf("MaxStep ErrorNumber=%d, want 0", r.ErrorNumber)
	} else if string(r.Value) != "200000" {
		t.Fatalf("MaxStep Value=%s, want 200000", r.Value)
	}
	if r := do(t, "GET", "/", getMaxIncrement); r.ErrorNumber != 0 {
		t.Fatalf("MaxIncrement ErrorNumber=%d, want 0", r.ErrorNumber)
	} else if string(r.Value) != "200000" {
		t.Fatalf("MaxIncrement Value=%s, want 200000", r.Value)
	}
}

func TestGetPositionConnected(t *testing.T) {
	newConnectedEAF(t, "2,1,0,12345,0,200000,1,1,1,1,0,0,0,0.00,0\n") // STATE: counter 200000
	r := do(t, "GET", "/", getPosition)
	if r.ErrorNumber != 0 {
		t.Fatalf("Position ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if string(r.Value) != "200000" {
		t.Fatalf("Position Value=%s, want 200000", r.Value)
	}
}

func TestGetIsMovingConnected(t *testing.T) {
	newConnectedEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,1,0,0.00,0\n") // state=busy
	r := do(t, "GET", "/", getIsMoving)
	if r.ErrorNumber != 0 {
		t.Fatalf("IsMoving ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if string(r.Value) != "true" {
		t.Fatalf("IsMoving Value=%s, want true", r.Value)
	}
}

func TestPutMoveConnected(t *testing.T) {
	p := newConnectedEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n", // STATE: counter 100000
		"18,2,0\n", // MOVE: OK
	)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != 0 {
		t.Fatalf("Move ErrorNumber=%d, want 0 (%s)", r.ErrorNumber, r.ErrorMessage)
	}
	if got := p.sent(); got != "2,1\n18,2,10000,100000\n" {
		t.Fatalf("Move wire = %q", got)
	}
}

func TestPutMoveOutOfInt32Range(t *testing.T) {
	// 4294967296 = 2^32, representable as int but not as int32; it must be
	// rejected without truncating or wrapping (EAF-G09).
	p := newConnectedEAF(t)
	r := do(t, "PUT", "/?Position=4294967296", putMove)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
	if got := p.sent(); got != "" {
		t.Fatalf("out-of-range Position transmitted a move: %q", got)
	}
}

func TestPutMoveNoReference(t *testing.T) {
	newConnectedEAF(t, "2,1,0,12345,0,100000,0,1,1,1,0,0,0,0.00,0\n") // counter_valid=0
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != alpaca.ErrInvalidOperation {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidOperation)", r.ErrorNumber, alpaca.ErrInvalidOperation)
	}
}

func TestPutMoveNotConnected(t *testing.T) {
	eaf.SetInstance(&eaf.EAF{})
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d (NotConnected)", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

func TestPutHaltNotConnected(t *testing.T) {
	eaf.SetInstance(&eaf.EAF{})
	r := do(t, "PUT", "/", putHalt)
	if r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d (NotConnected)", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

func TestGetPositionNotConnected(t *testing.T) {
	eaf.SetInstance(&eaf.EAF{})
	if r := do(t, "GET", "/", getPosition); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	if r := do(t, "GET", "/", getIsMoving); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

// TestErrorNumber verifies the exact approved error classification (EAF-G10).
func TestErrorNumber(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"no reference", eaf.ErrNoReference, alpaca.ErrInvalidOperation},
		{"motor error", eaf.ErrMotorError, alpaca.ErrDriverError},
		{"not connected", eaf.ErrNotConnected, alpaca.ErrNotConnected},
		{"local position range", eaf.ErrPositionRange, alpaca.ErrInvalidValue},
		{"local counter exhausted", eaf.ErrCounterChanged, alpaca.ErrInvalidValue},
		{"domain out-of-range", &eafproto.Error{Code: eafproto.ResultOutOfRange}, alpaca.ErrInvalidValue},
		{"domain busy", &eafproto.Error{Code: eafproto.ResultBusy}, alpaca.ErrInvalidValue},
		{"domain disabled", &eafproto.Error{Code: eafproto.ResultDisabled}, alpaca.ErrInvalidValue},
		{"domain counter-changed", &eafproto.Error{Code: eafproto.ResultCounterChanged}, alpaca.ErrInvalidValue},
		{"domain error-state", &eafproto.Error{Code: eafproto.ResultErrorState}, alpaca.ErrDriverError},
		{"handshake required", &eafproto.Error{Code: eafproto.ResultHandshakeRequired}, alpaca.ErrNotConnected},
		{"incompatible protocol", &eafproto.Error{Code: eafproto.ResultIncompatibleProtocol}, alpaca.ErrNotConnected},
		{"protocol error", &eafproto.ProtocolError{Msg: "malformed"}, alpaca.ErrInvalidValue},
		{"plain transport error", errors.New("serial connection closed"), alpaca.ErrNotConnected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := errorNumber(tc.err); got != tc.want {
				t.Fatalf("errorNumber(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}

// TestReadErrorNumber verifies read operations surface a local integer-
// representation failure as 1025, never 1027.
func TestReadErrorNumber(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"position range", eaf.ErrPositionRange, alpaca.ErrInvalidValue},
		{"counter exhausted", eaf.ErrCounterChanged, alpaca.ErrInvalidValue},
		{"motor error", eaf.ErrMotorError, alpaca.ErrDriverError},
		{"no reference", eaf.ErrNoReference, alpaca.ErrInvalidOperation},
		{"not connected", eaf.ErrNotConnected, alpaca.ErrNotConnected},
		{"transport error", errors.New("serial connection closed"), alpaca.ErrNotConnected},
		{"domain error", &eafproto.Error{Code: eafproto.ResultInvalidRequest}, alpaca.ErrNotConnected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := readErrorNumber(tc.err); got != tc.want {
				t.Fatalf("readErrorNumber(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}

// TestPutMoveOutOfRange verifies an absolute target outside the session limits
// surfaces as 1025 (InvalidValue) with no MOVE transmitted (EAF-G10-B).
func TestPutMoveOutOfRange(t *testing.T) {
	p := newConnectedEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n")
	r := do(t, "PUT", "/?Position=200001", putMove)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("out-of-range move transmitted: %q", got)
	}
}

// TestPutMoveCounterChangedExhausted verifies an exhausted COUNTER_CHANGED
// reconciliation surfaces as 1025 (InvalidValue), never 1027.
func TestPutMoveCounterChangedExhausted(t *testing.T) {
	p := newConnectedEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
		"18,2,31\n",
		"2,3,0,12345,0,100100,1,1,1,1,0,0,0,0.00,0\n",
		"18,4,31\n",
		"2,5,0,12345,0,100200,1,1,1,1,0,0,0,0.00,0\n",
		"18,6,31\n",
	)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
	if got := p.sent(); got != "2,1\n18,2,10000,100000\n2,3\n18,4,9900,100100\n2,5\n18,6,9800,100200\n" {
		t.Fatalf("wire = %q", got)
	}
}

// TestPutMoveDomainError verifies a firmware domain rejection (BUSY) surfaces as
// 1025 (InvalidValue), not 1027.
func TestPutMoveDomainError(t *testing.T) {
	newConnectedEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
		"18,2,20\n", // BUSY
	)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
}

// TestPutMoveMalformed verifies a malformed MOVE response surfaces as 1025
// (InvalidValue, an unknown outcome) rather than a fabricated success.
func TestPutMoveMalformed(t *testing.T) {
	newConnectedEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0,0,0.00,0\n",
		"18,2,99\n", // unknown result code → ProtocolError
	)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
}

// TestGetPositionUnrepresentableCounter verifies a counter that cannot be
// represented as the external int32 surfaces as 1025 (InvalidValue), never a
// not-connected (EAF-G10-B).
func TestGetPositionUnrepresentableCounter(t *testing.T) {
	// STATE reports a counter (5000000000) beyond the external int32 range, so
	// Position surfaces 1025 (InvalidValue), never a not-connected.
	p := newScriptedPort("2,1,0,0,0,5000000000,1,1,1,1,0,0,0,0.00,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })

	prev := eaf.Get()
	// min=0, max > MaxInt32; the counter from STATE is what is unrepresentable.
	eaf.SetInstance(eaf.NewForTest(c, 0, 0, 5000000000))
	t.Cleanup(func() { eaf.SetInstance(prev) })

	r := do(t, "GET", "/", getPosition)
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
}

// TestGetDeviceStateSharedSnapshot (E275) verifies the aggregate DeviceState
// derives IsMoving and Position from a single STATE acquisition, with the
// temperature omitted when no sensor is available.
func TestGetDeviceStateSharedSnapshot(t *testing.T) {
	// Disconnected ambient/fan singletons (properly initialized via their existing
	// constructors, so the shared caches are non-nil) make the derived temperature
	// fail, so the Temperature entry is omitted and the test focuses on the
	// operational properties.
	prevAmb := amb.Get()
	amb.SetInstance(amb.NewForTest(nil, 0))
	t.Cleanup(func() { amb.SetInstance(prevAmb) })
	prevFan := fan.Get()
	fan.SetInstance(fan.NewForTest(nil, 0, 0, 0, 0, 0))
	t.Cleanup(func() { fan.SetInstance(prevFan) })

	p := newConnectedEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,0,0,0.00,0\n") // state=busy, counter 100000
	r := do(t, "GET", "/", getDeviceState)
	if r.ErrorNumber != 0 {
		t.Fatalf("DeviceState ErrorNumber=%d, want 0", r.ErrorNumber)
	}

	var entries []struct {
		Name  string          `json:"Name"`
		Value json.RawMessage `json:"Value"`
	}
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState value: %v", err)
	}
	got := map[string]string{}
	for _, e := range entries {
		got[e.Name] = string(e.Value)
	}
	if got["IsMoving"] != "true" {
		t.Fatalf("IsMoving = %q, want true (derived from the shared snapshot)", got["IsMoving"])
	}
	if got["Position"] != "100000" {
		t.Fatalf("Position = %q, want 100000 (derived from the shared snapshot)", got["Position"])
	}
	if _, ok := got["Temperature"]; ok {
		t.Fatal("Temperature should be omitted when no sensor is available")
	}
	// One STATE acquisition served both operational properties.
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single STATE read for the aggregate", got)
	}
}

// ── Focuser temperature average (MP07/MP08) ──────────────────────────────────

// setTemperatureSources installs the ambient, fan and focuser singletons with
// the given availability. An available source serves the nominal reading
// (ambient 18, mirror 16, focuser 20) through a scripted port; an unavailable
// source is a disconnected model. Each singleton is restored on cleanup.
func setTemperatureSources(t *testing.T, ambOK, fanOK, eafOK bool) {
	t.Helper()

	prevAmb := amb.Get()
	if ambOK {
		p := newScriptedPort("3,1,0,0,1,18.00,55.10,9.31\n")
		c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
		t.Cleanup(func() { c.Close() })
		amb.SetInstance(amb.NewForTest(c, 0))
	} else {
		amb.SetInstance(amb.NewForTest(nil, 0))
	}
	t.Cleanup(func() { amb.SetInstance(prevAmb) })

	prevFan := fan.Get()
	if fanOK {
		p := newScriptedPort("2,1,0,0,1,1,100,100,2200,1,16.00,1,0,0,0\n")
		c := &fanproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
		t.Cleanup(func() { c.Close() })
		fan.SetInstance(fan.NewForTest(c, 0, 1, 100, 450, 2200))
	} else {
		fan.SetInstance(fan.NewForTest(nil, 0, 1, 100, 450, 2200))
	}
	t.Cleanup(func() { fan.SetInstance(prevFan) })

	prevEAF := eaf.Get()
	if eafOK {
		p := newScriptedPort("2,1,0,0,0,100000,1,1,1,1,0,0,1,20.00,0\n")
		c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
		t.Cleanup(func() { c.Close() })
		eaf.SetInstance(eaf.NewForTest(c, 0, 0, 200000))
	} else {
		eaf.SetInstance(eaf.NewForTest(nil, 0, 0, 200000))
	}
	t.Cleanup(func() { eaf.SetInstance(prevEAF) })
}

// TestReportedTemperatureAverages verifies the average across all eight
// availability combinations of ambient (18), mirror (16) and focuser (20).
func TestReportedTemperatureAverages(t *testing.T) {
	cases := []struct {
		name                string
		ambOK, fanOK, eafOK bool
		want                float64
		wantErr             bool
	}{
		{"amb+fan+eaf", true, true, true, 18.0, false},
		{"amb+fan", true, true, false, 17.0, false},
		{"amb+eaf", true, false, true, 19.0, false},
		{"fan+eaf", false, true, true, 18.0, false},
		{"eaf only", false, false, true, 20.0, false},
		{"fan only", false, true, false, 16.0, false},
		{"amb only", true, false, false, 18.0, false},
		{"none", false, false, false, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setTemperatureSources(t, tc.ambOK, tc.fanOK, tc.eafOK)
			v, err := reportedTemperature()
			if tc.wantErr {
				if !errors.Is(err, errNoTemperature) {
					t.Fatalf("want errNoTemperature, got %v", err)
				}
				return
			}
			if err != nil || v != tc.want {
				t.Fatalf("reportedTemperature() = %v, %v; want %v, nil", v, err, tc.want)
			}
		})
	}
}

// TestReportedTemperatureValidZeroAndNegative verifies a valid zero and negative
// readings participate with their exact values (never treated as unavailable).
func TestReportedTemperatureValidZeroAndNegative(t *testing.T) {
	// Mirror reports a valid 0 °C, focuser 12 °C → (18+0+12)/3 = 10.
	prevAmb := amb.Get()
	pA := newScriptedPort("3,1,0,0,1,18.00,55.10,9.31\n")
	cA := &ambproto.Client{CSVClient: proto.NewCSVClient(pA, "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	amb.SetInstance(amb.NewForTest(cA, 0))
	t.Cleanup(func() { amb.SetInstance(prevAmb) })

	prevFan := fan.Get()
	pF := newScriptedPort("2,1,0,0,1,1,100,100,2200,1,0.00,1,0,0,0\n") // valid 0
	cF := &fanproto.Client{CSVClient: proto.NewCSVClient(pF, "fake", time.Second)}
	t.Cleanup(func() { cF.Close() })
	fan.SetInstance(fan.NewForTest(cF, 0, 1, 100, 450, 2200))
	t.Cleanup(func() { fan.SetInstance(prevFan) })

	prevEAF := eaf.Get()
	pE := newScriptedPort("2,1,0,0,0,100000,1,1,1,1,0,0,1,12.00,0\n")
	cE := &eafproto.Client{CSVClient: proto.NewCSVClient(pE, "fake", time.Second)}
	t.Cleanup(func() { cE.Close() })
	eaf.SetInstance(eaf.NewForTest(cE, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prevEAF) })

	v, err := reportedTemperature()
	if err != nil || v != 10.0 {
		t.Fatalf("reportedTemperature() = %v, %v; want 10 (valid zero + focuser 12), nil", v, err)
	}
}

// TestReportedTemperatureNegativeValues verifies negative readings average
// correctly (the focuser sensor can report below freezing).
func TestReportedTemperatureNegativeValues(t *testing.T) {
	prevAmb := amb.Get()
	amb.SetInstance(amb.NewForTest(nil, 0))
	t.Cleanup(func() { amb.SetInstance(prevAmb) })

	prevFan := fan.Get()
	fan.SetInstance(fan.NewForTest(nil, 0, 1, 100, 450, 2200))
	t.Cleanup(func() { fan.SetInstance(prevFan) })

	prevEAF := eaf.Get()
	pE := newScriptedPort("2,1,0,0,0,100000,1,1,1,1,0,0,1,-10.00,0\n")
	cE := &eafproto.Client{CSVClient: proto.NewCSVClient(pE, "fake", time.Second)}
	t.Cleanup(func() { cE.Close() })
	eaf.SetInstance(eaf.NewForTest(cE, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prevEAF) })

	// Only the focuser is available → the average is its reading, −10.
	v, err := reportedTemperature()
	if err != nil || v != -10.0 {
		t.Fatalf("reportedTemperature() = %v, %v; want -10, nil", v, err)
	}
}

// TestReportedTemperatureDeviceStateConsistency verifies the DeviceState
// Temperature entry and the standalone property derive from the same function,
// so both report the identical value.
func TestReportedTemperatureDeviceStateConsistency(t *testing.T) {
	setTemperatureSources(t, true, true, true) // 18+16+20 → 18

	var standalone float64
	if r := do(t, "GET", "/", getTemperature); r.ErrorNumber != 0 {
		t.Fatalf("getTemperature ErrorNumber=%d, want 0", r.ErrorNumber)
	} else if err := json.Unmarshal(r.Value, &standalone); err != nil || standalone != 18.0 {
		t.Fatalf("getTemperature Value=%s, want 18 (err %v)", r.Value, err)
	}

	r := do(t, "GET", "/", getDeviceState)
	if r.ErrorNumber != 0 {
		t.Fatalf("DeviceState ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var entries []struct {
		Name  string          `json:"Name"`
		Value json.RawMessage `json:"Value"`
	}
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState value: %v", err)
	}

	// The Temperature entry must be present exactly once and agree with the
	// standalone property (both read the same function under the same snapshot).
	var temperatureSeen int
	for _, e := range entries {
		if e.Name != "Temperature" {
			continue
		}
		temperatureSeen++
		var v float64
		if err := json.Unmarshal(e.Value, &v); err != nil || v != 18.0 {
			t.Fatalf("DeviceState Temperature = %s, want 18 (err %v)", e.Value, err)
		}
	}
	if temperatureSeen != 1 {
		t.Fatalf("DeviceState Temperature entries = %d, want exactly 1", temperatureSeen)
	}
	if standalone != 18.0 {
		t.Fatalf("standalone Temperature = %v, want 18", standalone)
	}
}

// TestTempCompUnchanged verifies the temperature-compensation properties keep
// their existing (false) behaviour after the sensor integration.
func TestTempCompUnchanged(t *testing.T) {
	if r := do(t, "GET", "/", getTempComp); r.ErrorNumber != 0 || string(r.Value) != "false" {
		t.Fatalf("TempComp = %s (err %d), want false", r.Value, r.ErrorNumber)
	}
	if r := do(t, "GET", "/", getTempCompAvailable); r.ErrorNumber != 0 || string(r.Value) != "false" {
		t.Fatalf("TempCompAvailable = %s (err %d), want false", r.Value, r.ErrorNumber)
	}
}

// ── Operational fault propagation through the Alpaca handlers (R01–R06) ──────

// motorErrorState is a STATE response with the motor in an error state
// (external power lost): state=error, counter_valid=false, fault=1, op=failed.
const motorErrorState = "2,1,0,12345,3,100000,0,1,0,0,1,4,0,0.00,0\n"

func TestPutMoveMotorError(t *testing.T) {
	p := newConnectedEAF(t, motorErrorState)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != alpaca.ErrDriverError {
		t.Fatalf("ErrorNumber=%d, want %d (driver error)", r.ErrorNumber, alpaca.ErrDriverError)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want only the STATE prerequisite (no MOVE)", got)
	}
}

func TestGetIsMovingMotorError(t *testing.T) {
	newConnectedEAF(t, motorErrorState)
	r := do(t, "GET", "/", getIsMoving)
	if r.ErrorNumber != alpaca.ErrDriverError {
		t.Fatalf("ErrorNumber=%d, want %d (driver error)", r.ErrorNumber, alpaca.ErrDriverError)
	}
}

func TestGetPositionMotorError(t *testing.T) {
	newConnectedEAF(t, motorErrorState)
	r := do(t, "GET", "/", getPosition)
	if r.ErrorNumber != alpaca.ErrDriverError {
		t.Fatalf("ErrorNumber=%d, want %d (driver error)", r.ErrorNumber, alpaca.ErrDriverError)
	}
}

func TestGetPositionInvalidReference(t *testing.T) {
	// state=disabled, counter_valid=false, no motor fault → invalid operation.
	newConnectedEAF(t, "2,1,0,12345,2,100000,0,0,1,1,0,0,0,0.00,0\n")
	r := do(t, "GET", "/", getPosition)
	if r.ErrorNumber != alpaca.ErrInvalidOperation {
		t.Fatalf("ErrorNumber=%d, want %d (invalid reference)", r.ErrorNumber, alpaca.ErrInvalidOperation)
	}
}

func TestPutHaltMotorError(t *testing.T) {
	// The firmware answers ERROR_STATE (13) when the motor is already in error;
	// Halt must surface the hardware error, never InvalidValue.
	newConnectedEAF(t, "10,1,13\n")
	r := do(t, "PUT", "/", putHalt)
	if r.ErrorNumber != alpaca.ErrDriverError {
		t.Fatalf("ErrorNumber=%d, want %d (driver error, not invalid value)", r.ErrorNumber, alpaca.ErrDriverError)
	}
}

func TestGetDeviceStateOmitsOnFault(t *testing.T) {
	prevAmb := amb.Get()
	amb.SetInstance(amb.NewForTest(nil, 0))
	t.Cleanup(func() { amb.SetInstance(prevAmb) })
	prevFan := fan.Get()
	fan.SetInstance(fan.NewForTest(nil, 0, 1, 100, 450, 2200))
	t.Cleanup(func() { fan.SetInstance(prevFan) })

	newConnectedEAF(t, motorErrorState)
	r := do(t, "GET", "/", getDeviceState)
	if r.ErrorNumber != 0 {
		t.Fatalf("DeviceState ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var entries []struct {
		Name  string          `json:"Name"`
		Value json.RawMessage `json:"Value"`
	}
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState value: %v", err)
	}
	for _, e := range entries {
		if e.Name == "IsMoving" || e.Name == "Position" {
			t.Fatalf("DeviceState must omit %s during a motor fault", e.Name)
		}
	}
}

// TestGetTemperatureUnavailable verifies the Temperature property returns the
// driver-specific hardware error (0x500), not NotImplemented, when no temperature
// source has a valid reading (ALP34).
func TestGetTemperatureUnavailable(t *testing.T) {
	// A connected focuser (the gate passes) whose own temperature is invalid, with
	// the ambient and mirror sources disconnected, so no valid temperature source
	// remains → the driver-specific hardware error (0x500), never a fabricated
	// reading and never NotImplemented (ALP34).
	prevAmb := amb.Get()
	amb.SetInstance(amb.NewForTest(nil, 0))
	t.Cleanup(func() { amb.SetInstance(prevAmb) })

	prevFan := fan.Get()
	fan.SetInstance(fan.NewForTest(nil, 0, 1, 100, 450, 2200))
	t.Cleanup(func() { fan.SetInstance(prevFan) })

	prevEAF := eaf.Get()
	p := newScriptedPort("2,1,0,0,0,100000,1,1,1,1,0,0,0,0.00,0\n") // temp_valid=0
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	eaf.SetInstance(eaf.NewForTest(c, 0, 0, 200000))
	t.Cleanup(func() { eaf.SetInstance(prevEAF) })

	r := do(t, "GET", "/", getTemperature)
	if r.ErrorNumber != alpaca.ErrDriverError {
		t.Errorf("ErrorNumber=%d, want %d (DriverError)", r.ErrorNumber, alpaca.ErrDriverError)
	}
}

// TestGetDeviceStateTimeStamp verifies DeviceState includes a UTC TimeStamp
// (ALP23).
func TestGetDeviceStateTimeStamp(t *testing.T) {
	setTemperatureSources(t, true, true, true)
	r := do(t, "GET", "/", getDeviceState)
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var entries []struct {
		Name  string          `json:"Name"`
		Value json.RawMessage `json:"Value"`
	}
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState not an array: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.Name == "TimeStamp" {
			found = true
			var s string
			if err := json.Unmarshal(e.Value, &s); err != nil || s == "" {
				t.Errorf("TimeStamp Value = %s, want a non-empty string", e.Value)
				break
			}
			if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
				t.Errorf("TimeStamp %q is not a valid UTC RFC3339 timestamp: %v", s, err)
			}
		}
	}
	if !found {
		t.Errorf("DeviceState missing TimeStamp")
	}
}

// TestLogicallyDisconnectedBlocksOperations verifies the R01 contract for the
// Focuser: a logically disconnected client (physical CDC still up) cannot Move,
// Halt or read Position/IsMoving, and no physical command is transmitted. The
// physical model stays independently usable.
func TestLogicallyDisconnectedBlocksOperations(t *testing.T) {
	p := newScriptedPort()
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	e := eaf.NewForTest(c, 12345, 0, 200000)
	if err := e.SetConnected(false); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	prev := eaf.Get()
	eaf.SetInstance(e)
	t.Cleanup(func() { eaf.SetInstance(prev) })

	for _, tc := range []struct {
		name    string
		method  string
		target  string
		handler func(*gin.Context)
	}{
		{"move", "PUT", "/?Position=1000", putMove},
		{"halt", "PUT", "/", putHalt},
		{"position", "GET", "/", getPosition},
		{"ismoving", "GET", "/", getIsMoving},
		{"temperature", "GET", "/", getTemperature},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := do(t, tc.method, tc.target, tc.handler)
			if r.ErrorNumber != alpaca.ErrNotConnected {
				t.Errorf("%s ErrorNumber=%d, want %d (Not Connected)", tc.name, r.ErrorNumber, alpaca.ErrNotConnected)
			}
		})
	}
	if p.sent() != "" {
		t.Errorf("disconnected focuser transmitted a command: %q", p.sent())
	}
	if !e.IsConnected() {
		t.Error("physical link should remain available while logically disconnected")
	}
	if e.Connected() {
		t.Error("effective connection should read false while logically disconnected")
	}
}
