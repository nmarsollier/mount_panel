package alpaca_amb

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

func callHandler(t *testing.T, h func(*gin.Context)) server.Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	h(c)

	var r server.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("handler wrote non-JSON: %v", err)
	}
	return r
}

// TestObservingConditionsEnvironmentReads verifies the connected handlers return
// the value and, for an absent sensor, map to 1024 (NotImplemented) — never a
// fabricated zero.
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
		{"temperature absent", "3,1,0,1,0,0.00,0.00,0.00\n", getTemperature, server.ErrNotImplemented, 0},
		{"humidity fault", "3,1,0,2,0,0.00,0.00,0.00\n", getHumidity, server.ErrNotImplemented, 0},
		{"dewpoint non-finite", "3,1,0,0,0,20.00,0.00,0.00\n", getDewPoint, server.ErrNotImplemented, 0},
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
			if r.ErrorNumber != server.ErrNotConnected {
				t.Errorf("ErrorNumber=%d, want %d (Not Connected)", r.ErrorNumber, server.ErrNotConnected)
			}
		})
	}
}
