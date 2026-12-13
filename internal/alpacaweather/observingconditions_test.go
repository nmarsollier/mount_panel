package alpacaweather

import (
	"encoding/json"
	"errors"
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

func (p *scriptedPort) writtenBytes() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.written...)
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

// setTestAmb installs the test amb singleton and restores the previous one
// during cleanup (FAN-R04: never leave a test singleton behind).
func setTestAmb(t *testing.T, a *amb.Amb) {
	t.Helper()
	prev := amb.Get()
	amb.SetInstance(a)
	t.Cleanup(func() { amb.SetInstance(prev) })
}

func callHandler(t *testing.T, h func(*gin.Context)) alpaca.Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	h(c)

	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("handler wrote non-JSON: %v", err)
	}
	return r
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

// TestObservingConditionsEnvironmentReads verifies the connected handlers return
// the value and, for an absent/faulted sensor, map to 1280 (driver error) — never
// a fabricated zero and never NotImplemented (ALP34).
func TestObservingConditionsEnvironmentReads(t *testing.T) {
	cases := []struct {
		name      string
		line      string
		handler   func(*gin.Context)
		wantErr   int
		wantValue float64
	}{
		{"temperature", "3,1,0,0,1,18.42,55.10,9.31\n", getTemperature, 0, 18.42},
		{"humidity", "3,1,0,0,1,18.42,55.10,9.31\n", getHumidity, 0, 55.10},
		{"dewpoint", "3,1,0,0,1,18.42,55.10,9.31\n", getDewPoint, 0, 9.31},
		{"temperature valid zero", "3,1,0,0,1,0.00,0.00,0.00\n", getTemperature, 0, 0},
		{"temperature negative", "3,1,0,0,1,-10.00,50.00,5.00\n", getTemperature, 0, -10},
		{"temperature absent", "3,1,0,1,0,0.00,0.00,0.00\n", getTemperature, alpaca.ErrDriverError, 0},
		{"humidity fault", "3,1,0,2,0,0.00,0.00,0.00\n", getHumidity, alpaca.ErrDriverError, 0},
		{"dewpoint non-finite", "3,1,0,0,0,20.00,0.00,0.00\n", getDewPoint, alpaca.ErrDriverError, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newScriptedPort(tc.line)
			c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
			t.Cleanup(func() { c.Close() })
			setTestAmb(t, amb.NewForTest(c, 12345))

			r := callHandler(t, tc.handler)
			if r.ErrorNumber != tc.wantErr {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, tc.wantErr)
			}
			if tc.wantErr == 0 {
				var v float64
				if err := json.Unmarshal(r.Value, &v); err != nil || v != tc.wantValue {
					t.Errorf("Value=%s, want %v (err %v)", r.Value, tc.wantValue, err)
				}
			}
		})
	}
}

// TestObservingConditionsNotConnected verifies a disconnected amb maps the
// environment reads to 1027 (NotConnected), never 1024 and never a fabricated
// reading.
func TestObservingConditionsNotConnected(t *testing.T) {
	setTestAmb(t, amb.NewForTest(nil, 0))

	for _, h := range []struct {
		name    string
		handler func(*gin.Context)
	}{
		{"temperature", getTemperature},
		{"humidity", getHumidity},
		{"dewpoint", getDewPoint},
	} {
		t.Run(h.name, func(t *testing.T) {
			r := callHandler(t, h.handler)
			if r.ErrorNumber != alpaca.ErrNotConnected {
				t.Errorf("ErrorNumber=%d, want %d (Not Connected)", r.ErrorNumber, alpaca.ErrNotConnected)
			}
		})
	}
}

// ── ALP31: AveragePeriod ─────────────────────────────────────────────────────

func TestObservingConditionsAveragePeriod(t *testing.T) {
	// GET always reports instantaneous (0.0).
	if r := runHandler(t, "GET", "", getAveragePeriod); r.ErrorNumber != 0 || floatValue(t, r.Value) != 0 {
		t.Errorf("getAveragePeriod = %s (err %d), want 0", r.Value, r.ErrorNumber)
	}
	// PUT 0.0 is accepted.
	if r := runHandler(t, "PUT", "AveragePeriod=0", putAveragePeriod); r.ErrorNumber != 0 {
		t.Errorf("putAveragePeriod(0) ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	// Any non-zero (positive or negative), missing, malformed or non-finite value
	// is rejected as InvalidValue — averaging is not implemented.
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"positive", "AveragePeriod=0.5"},
		{"negative", "AveragePeriod=-1"},
		{"missing", ""},
		{"malformed", "AveragePeriod=abc"},
		{"NaN", "AveragePeriod=NaN"},
		{"Inf", "AveragePeriod=Inf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if r := runHandler(t, "PUT", tc.query, putAveragePeriod); r.ErrorNumber != alpaca.ErrInvalidValue {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
			}
		})
	}
}

// ── ALP35: SensorName / SensorDescription ────────────────────────────────────

func TestObservingConditionsSensorDescription(t *testing.T) {
	setTestAmb(t, amb.NewForTest(nil, 0))
	cases := []struct {
		name    string
		query   string
		wantErr int
	}{
		{"temperature", "SensorName=temperature", 0},
		{"humidity", "SensorName=humidity", 0},
		{"dewpoint", "SensorName=dewpoint", 0},
		{"case-insensitive", "SensorName=TEMPERATURE", 0},
		{"unimplemented standard", "SensorName=windSpeed", alpaca.ErrNotImplemented},
		{"unimplemented standard 2", "SensorName=CloudCover", alpaca.ErrNotImplemented},
		{"unknown", "SensorName=bogus", alpaca.ErrInvalidValue},
		{"empty", "SensorName=", alpaca.ErrInvalidValue},
		{"missing", "", alpaca.ErrInvalidValue},
		{"not a sensor", "SensorName=averageperiod", alpaca.ErrInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runHandler(t, "GET", tc.query, getSensorDescription)
			if r.ErrorNumber != tc.wantErr {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, tc.wantErr)
			}
		})
	}
}

// ── ALP32: TimeSinceLastUpdate ───────────────────────────────────────────────

func TestObservingConditionsTimeSinceLastUpdate(t *testing.T) {
	// Connected with valid readings: non-negative age for each implemented sensor
	// and for the empty (any-sensor) name.
	p := newScriptedPort("3,1,0,0,1,18.42,55.10,9.31\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	setTestAmb(t, amb.NewForTest(c, 12345))

	for _, tc := range []struct {
		name  string
		query string
	}{
		{"temperature", "SensorName=temperature"},
		{"humidity", "SensorName=humidity"},
		{"dewpoint", "SensorName=dewpoint"},
		{"empty any sensor", "SensorName="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runHandler(t, "GET", tc.query, getTimeSinceLastUpdate)
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			if v := floatValue(t, r.Value); v < 0 {
				t.Errorf("Value=%v, want non-negative", v)
			}
		})
	}

	// Unimplemented standard sensor and unknown names.
	for _, tc := range []struct {
		name    string
		query   string
		wantErr int
	}{
		{"unimplemented standard", "SensorName=windSpeed", alpaca.ErrNotImplemented},
		{"unknown", "SensorName=bogus", alpaca.ErrInvalidValue},
		{"missing", "", alpaca.ErrInvalidValue},
		{"not a sensor", "SensorName=averageperiod", alpaca.ErrInvalidValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runHandler(t, "GET", tc.query, getTimeSinceLastUpdate)
			if r.ErrorNumber != tc.wantErr {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, tc.wantErr)
			}
		})
	}
}

func TestObservingConditionsTimeSinceLastUpdateFaulted(t *testing.T) {
	// Sensor faulted (SENSOR_ABSENT): a negative value for an implemented sensor,
	// never a fabricated zero and never NotImplemented.
	setTestAmb(t, amb.NewForTest(newScriptedPortClient(t, "3,1,0,1,0,0.00,0.00,0.00\n"), 12345))
	for _, q := range []string{"SensorName=temperature", "SensorName=humidity", "SensorName=dewpoint"} {
		r := runHandler(t, "GET", q, getTimeSinceLastUpdate)
		if r.ErrorNumber != 0 {
			t.Fatalf("%s ErrorNumber=%d, want 0", q, r.ErrorNumber)
		}
		if v := floatValue(t, r.Value); v >= 0 {
			t.Errorf("%s Value=%v, want negative (no valid reading)", q, v)
		}
	}
}

func TestObservingConditionsTimeSinceLastUpdateDisconnected(t *testing.T) {
	setTestAmb(t, amb.NewForTest(nil, 0))
	r := runHandler(t, "GET", "SensorName=temperature", getTimeSinceLastUpdate)
	if r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

// ── ALP33/R03: Refresh ───────────────────────────────────────────────────────

// TestObservingConditionsRefreshNotImplemented verifies Refresh is the
// unsupported-operation response: the AMB firmware has no on-demand refresh, so
// IObservingConditionsV2's optional Refresh returns MethodNotImplemented (1024)
// regardless of connection, never a fictitious success (R03).
func TestObservingConditionsRefreshNotImplemented(t *testing.T) {
	setTestAmb(t, amb.NewForTest(nil, 0))
	r := runHandler(t, "PUT", "", putRefresh)
	if r.ErrorNumber != alpaca.ErrNotImplemented {
		t.Fatalf("ErrorNumber=%d, want %d (Not Implemented)", r.ErrorNumber, alpaca.ErrNotImplemented)
	}
}

// ── DeviceState ──────────────────────────────────────────────────────────────

func TestObservingConditionsDeviceStateTimeStamp(t *testing.T) {
	p := newScriptedPort("3,1,0,0,1,18.42,55.10,9.31\n")
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	setTestAmb(t, amb.NewForTest(c, 12345))

	r := callHandler(t, getDeviceState)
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
		if e.Name == "TimeStamp" {
			var s string
			if err := json.Unmarshal(e.Value, &s); err != nil || s == "" {
				t.Errorf("TimeStamp Value is not a non-empty string: %s", e.Value)
			}
		}
	}
	for _, want := range []string{"Temperature", "Humidity", "DewPoint", "TimeStamp"} {
		if !names[want] {
			t.Errorf("DeviceState missing %s", want)
		}
	}
}

// newScriptedPortClient builds an amb client over a scripted port serving one line.
func newScriptedPortClient(t *testing.T, line string) *ambproto.Client {
	t.Helper()
	p := newScriptedPort(line)
	c := &ambproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	return c
}

// TestLogicallyDisconnectedBlocksReadings verifies the R01 contract for
// ObservingConditions: a logically disconnected client (physical CDC still up)
// cannot read the environmental measurements, and the physical model stays
// independently usable.
func TestLogicallyDisconnectedBlocksReadings(t *testing.T) {
	c := newScriptedPortClient(t, "3,1,0,0,1,18.42,55.10,9.31\n")
	a := amb.NewForTest(c, 12345)
	if err := a.SetConnected(false); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	setTestAmb(t, a)

	for _, tc := range []struct {
		name    string
		query   string
		handler func(*gin.Context)
	}{
		{"temperature", "", getTemperature},
		{"humidity", "", getHumidity},
		{"dewpoint", "", getDewPoint},
		{"timesincelastupdate", "SensorName=temperature", getTimeSinceLastUpdate},
		{"devicestate", "", getDeviceState},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runHandler(t, "GET", tc.query, tc.handler)
			if r.ErrorNumber != alpaca.ErrNotConnected {
				t.Errorf("%s ErrorNumber=%d, want %d (Not Connected)", tc.name, r.ErrorNumber, alpaca.ErrNotConnected)
			}
		})
	}
	if !a.IsConnected() {
		t.Error("physical link should remain available while logically disconnected")
	}
	if a.Connected() {
		t.Error("effective connection should read false while logically disconnected")
	}
}
