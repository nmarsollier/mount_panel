package alpaca_eaf

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca_mount/server"
	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/fan"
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

// do performs a handler call and decodes the Alpaca response envelope.
func do(t *testing.T, method, url string, handler func(*gin.Context)) server.Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, url, nil)
	handler(c)
	var r server.Response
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
	newConnectedEAF(t, "2,1,0,12345,0,200000,1,1,1,1,0,0\n") // STATE: counter 200000
	r := do(t, "GET", "/", getPosition)
	if r.ErrorNumber != 0 {
		t.Fatalf("Position ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if string(r.Value) != "200000" {
		t.Fatalf("Position Value=%s, want 200000", r.Value)
	}
}

func TestGetIsMovingConnected(t *testing.T) {
	newConnectedEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,1\n") // state=busy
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
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n", // STATE: counter 100000
		"18,2,0\n",                           // MOVE: OK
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
	if r.ErrorNumber != server.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, server.ErrInvalidValue)
	}
	if got := p.sent(); got != "" {
		t.Fatalf("out-of-range Position transmitted a move: %q", got)
	}
}

func TestPutMoveNoReference(t *testing.T) {
	newConnectedEAF(t, "2,1,0,12345,0,100000,0,1,1,1,0,0\n") // counter_valid=0
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != server.ErrInvalidOperation {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidOperation)", r.ErrorNumber, server.ErrInvalidOperation)
	}
}

func TestPutMoveNotConnected(t *testing.T) {
	eaf.SetInstance(&eaf.EAF{})
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != server.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d (NotConnected)", r.ErrorNumber, server.ErrNotConnected)
	}
}

func TestPutHaltNotConnected(t *testing.T) {
	eaf.SetInstance(&eaf.EAF{})
	r := do(t, "PUT", "/", putHalt)
	if r.ErrorNumber != server.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d (NotConnected)", r.ErrorNumber, server.ErrNotConnected)
	}
}

func TestGetPositionNotConnected(t *testing.T) {
	eaf.SetInstance(&eaf.EAF{})
	if r := do(t, "GET", "/", getPosition); r.ErrorNumber != server.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, server.ErrNotConnected)
	}
	if r := do(t, "GET", "/", getIsMoving); r.ErrorNumber != server.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, server.ErrNotConnected)
	}
}

// TestErrorNumber verifies the exact approved error classification (EAF-G10).
func TestErrorNumber(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"no reference", eaf.ErrNoReference, server.ErrInvalidOperation},
		{"not connected", eaf.ErrNotConnected, server.ErrNotConnected},
		{"local position range", eaf.ErrPositionRange, server.ErrInvalidValue},
		{"local counter exhausted", eaf.ErrCounterChanged, server.ErrInvalidValue},
		{"domain out-of-range", &eafproto.Error{Code: eafproto.ResultOutOfRange}, server.ErrInvalidValue},
		{"domain busy", &eafproto.Error{Code: eafproto.ResultBusy}, server.ErrInvalidValue},
		{"domain disabled", &eafproto.Error{Code: eafproto.ResultDisabled}, server.ErrInvalidValue},
		{"domain counter-changed", &eafproto.Error{Code: eafproto.ResultCounterChanged}, server.ErrInvalidValue},
		{"domain error-state", &eafproto.Error{Code: eafproto.ResultErrorState}, server.ErrInvalidValue},
		{"handshake required", &eafproto.Error{Code: eafproto.ResultHandshakeRequired}, server.ErrNotConnected},
		{"incompatible protocol", &eafproto.Error{Code: eafproto.ResultIncompatibleProtocol}, server.ErrNotConnected},
		{"protocol error", &eafproto.ProtocolError{Msg: "malformed"}, server.ErrInvalidValue},
		{"plain transport error", errors.New("serial connection closed"), server.ErrNotConnected},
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
		{"position range", eaf.ErrPositionRange, server.ErrInvalidValue},
		{"counter exhausted", eaf.ErrCounterChanged, server.ErrInvalidValue},
		{"not connected", eaf.ErrNotConnected, server.ErrNotConnected},
		{"transport error", errors.New("serial connection closed"), server.ErrNotConnected},
		{"domain error", &eafproto.Error{Code: eafproto.ResultInvalidRequest}, server.ErrNotConnected},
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
	p := newConnectedEAF(t, "2,1,0,12345,0,100000,1,1,1,1,0,0\n")
	r := do(t, "PUT", "/?Position=200001", putMove)
	if r.ErrorNumber != server.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, server.ErrInvalidValue)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("out-of-range move transmitted: %q", got)
	}
}

// TestPutMoveCounterChangedExhausted verifies an exhausted COUNTER_CHANGED
// reconciliation surfaces as 1025 (InvalidValue), never 1027.
func TestPutMoveCounterChangedExhausted(t *testing.T) {
	p := newConnectedEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n",
		"18,2,31\n",
		"2,3,0,12345,0,100100,1,1,1,1,0,0\n",
		"18,4,31\n",
		"2,5,0,12345,0,100200,1,1,1,1,0,0\n",
		"18,6,31\n",
	)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != server.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, server.ErrInvalidValue)
	}
	if got := p.sent(); got != "2,1\n18,2,10000,100000\n2,3\n18,4,9900,100100\n2,5\n18,6,9800,100200\n" {
		t.Fatalf("wire = %q", got)
	}
}

// TestPutMoveDomainError verifies a firmware domain rejection (BUSY) surfaces as
// 1025 (InvalidValue), not 1027.
func TestPutMoveDomainError(t *testing.T) {
	newConnectedEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n",
		"18,2,20\n", // BUSY
	)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != server.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, server.ErrInvalidValue)
	}
}

// TestPutMoveMalformed verifies a malformed MOVE response surfaces as 1025
// (InvalidValue, an unknown outcome) rather than a fabricated success.
func TestPutMoveMalformed(t *testing.T) {
	newConnectedEAF(t,
		"2,1,0,12345,0,100000,1,1,1,1,0,0\n",
		"18,2,99\n", // unknown result code → ProtocolError
	)
	r := do(t, "PUT", "/?Position=110000", putMove)
	if r.ErrorNumber != server.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, server.ErrInvalidValue)
	}
}

// TestGetPositionUnrepresentableCounter verifies a counter that cannot be
// represented as the external int32 surfaces as 1025 (InvalidValue), never a
// not-connected (EAF-G10-B).
func TestGetPositionUnrepresentableCounter(t *testing.T) {
	// STATE reports a counter (5000000000) beyond the external int32 range, so
	// Position surfaces 1025 (InvalidValue), never a not-connected.
	p := newScriptedPort("2,1,0,0,0,5000000000,1,1,1,1,0,0\n")
	c := &eafproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })

	prev := eaf.Get()
	// min=0, max > MaxInt32; the counter from STATE is what is unrepresentable.
	eaf.SetInstance(eaf.NewForTest(c, 0, 0, 5000000000))
	t.Cleanup(func() { eaf.SetInstance(prev) })

	r := do(t, "GET", "/", getPosition)
	if r.ErrorNumber != server.ErrInvalidValue {
		t.Fatalf("ErrorNumber=%d, want %d (InvalidValue)", r.ErrorNumber, server.ErrInvalidValue)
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

	p := newConnectedEAF(t, "2,1,0,12345,1,100000,1,1,1,1,0,0\n") // state=busy, counter 100000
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
