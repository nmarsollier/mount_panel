package alpacatelescope

import (
	"encoding/json"
	"errors"
	"math"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// blockPort is a close-aware serial.Port: Read blocks until Close, keeping the
// client's read loop alive without leaking a permanently blocked goroutine.
type blockPort struct {
	done chan struct{}
}

func newBlockPort() *blockPort { return &blockPort{done: make(chan struct{})} }

func (p *blockPort) Read([]byte) (int, error) {
	<-p.done
	return 0, errors.New("closed")
}
func (p *blockPort) Write(b []byte) (int, error) { return len(b), nil }
func (p *blockPort) Close() error {
	select {
	case <-p.done:
	default:
		close(p.done)
	}
	return nil
}
func (p *blockPort) SetMode(*serial.Mode) error { return nil }
func (p *blockPort) Drain() error               { return nil }
func (p *blockPort) ResetInputBuffer() error    { return nil }
func (p *blockPort) ResetOutputBuffer() error   { return nil }
func (p *blockPort) SetDTR(bool) error          { return nil }
func (p *blockPort) SetRTS(bool) error          { return nil }
func (p *blockPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *blockPort) SetReadTimeout(time.Duration) error { return nil }
func (p *blockPort) Break(time.Duration) error          { return nil }

// setCapableMount installs a connected mount with a coherent synthetic capability
// (the continuous ceiling is at least the manual capability) and returns the fake
// client so the caller can close it.
func setCapableMount(maxManual float64) *mountproto.Client {
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(newBlockPort(), "fake", time.Second)}
	caps := &mountproto.CapabilitiesResponse{
		Proto:           5,
		DeviceType:      "mount",
		DeviceID:        "H300",
		Name:            "H300",
		FirmwareVersion: "0.1.0",
		Caps: mountproto.MountCaps{
			Geometry:         "german",
			MaxContinuousDps: math.Max(2.5, maxManual),
			MaxManualDps:     maxManual,
		},
	}
	mount.SetInstance(mount.NewForTest(c, 1, true, caps))
	return c
}

// restoreInstance restores the previous mount singleton and closes the fake client,
// unblocking its read loop so no goroutine leaks.
func restoreInstance(prev *mount.Mount, c *mountproto.Client) {
	c.Close()
	mount.SetInstance(prev)
}

func runHandler(t *testing.T, h gin.HandlerFunc, query string) *alpaca.Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest("GET", "/?"+query, nil)
	h(ctx)
	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("handler returned malformed JSON: %v (body=%q)", err, w.Body.String())
	}
	return &r
}

// TestAxisRatesUnavailableReturnsEmpty verifies a zero static effective manual
// capability is advertised as an empty AxisRates collection (MoveAxis unsupported),
// never as a positive or [0,0] range.
func TestAxisRatesUnavailableReturnsEmpty(t *testing.T) {
	prev := mount.Get()
	c := setCapableMount(0.0)
	t.Cleanup(func() { restoreInstance(prev, c) })

	r := runHandler(t, getAxisRates, "Axis=0")
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if string(r.Value) != "[]" {
		t.Fatalf("AxisRates Value = %s, want []", string(r.Value))
	}
}

// TestAxisRatesAvailablePublishesCapability verifies a positive capability is
// advertised as a [0, cap] range with the reported value (below, at and above the
// historical 2.0 constant).
func TestAxisRatesAvailablePublishesCapability(t *testing.T) {
	for _, cap := range []float64{1.0, 2.0, 3.0} {
		prev := mount.Get()
		c := setCapableMount(cap)
		t.Cleanup(func() { restoreInstance(prev, c) })

		r := runHandler(t, getAxisRates, "Axis=0")
		if r.ErrorNumber != 0 {
			t.Errorf("ErrorNumber=%d, want 0 (cap %v)", r.ErrorNumber, cap)
			continue
		}
		want := `[{"Minimum":0,"Maximum":` + strconv.FormatFloat(cap, 'f', -1, 64) + `}]`
		if string(r.Value) != want {
			t.Errorf("AxisRates Value = %s, want %s (cap %v)", string(r.Value), want, cap)
		}
	}
}

// TestCanMoveAxisZeroCapability verifies CanMoveAxis is a successful false when the
// firmware reports zero manual capability (MoveAxis unsupported).
func TestCanMoveAxisZeroCapability(t *testing.T) {
	prev := mount.Get()
	c := setCapableMount(0.0)
	t.Cleanup(func() { restoreInstance(prev, c) })

	r := runHandler(t, getCanMoveAxis, "Axis=0")
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var ok bool
	if err := json.Unmarshal(r.Value, &ok); err != nil {
		t.Fatalf("Value not a bool: %v", err)
	}
	if ok {
		t.Fatal("CanMoveAxis = true, want false for zero manual capability")
	}
}

// TestCanMoveAxisPositiveCapability verifies CanMoveAxis is a successful true for a
// positive capability when the mount is not in ERROR.
func TestCanMoveAxisPositiveCapability(t *testing.T) {
	prev := mount.Get()
	c := setCapableMount(2.0)
	t.Cleanup(func() { restoreInstance(prev, c) })

	r := runHandler(t, getCanMoveAxis, "Axis=0")
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var ok bool
	if err := json.Unmarshal(r.Value, &ok); err != nil {
		t.Fatalf("Value not a bool: %v", err)
	}
	if !ok {
		t.Fatal("CanMoveAxis = false, want true for positive manual capability")
	}
}

// TestStaticCapabilityFlags verifies the capability flags are static: they report
// the implemented contract, not the mount's operational/connection state (ALP11/
// ALP13). The mount is disconnected to prove the flags do not depend on it.
func TestStaticCapabilityFlags(t *testing.T) {
	prev := mount.Get()
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(prev) })

	cases := []struct {
		name string
		h    gin.HandlerFunc
		want bool
	}{
		{"CanSlew", getCanSlew, true}, // owner-approved NINA interoperability exception (ALP11 → ACCEPTED)
		{"CanSlewAsync", getCanSlewAsync, true},
		{"CanSlewAltAz", getCanSlewAltAz, false},
		{"CanSlewAltAzAsync", getCanSlewAltAzAsync, false},
		{"CanFindHome", getCanFindHome, true},
		{"CanPark", getCanPark, true},
		{"CanUnpark", getCanUnpark, true},
		{"CanSync", getCanSync, true},
		{"CanSyncAltAz", getCanSyncAltAz, false},
		{"CanSetTracking", getCanSetTracking, true},
		{"CanSetPark", getCanSetPark, false},
		{"CanSetPierSide", getCanSetPierSide, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runHandler(t, tc.h, "")
			if r.ErrorNumber != 0 {
				t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
			}
			var v bool
			if err := json.Unmarshal(r.Value, &v); err != nil {
				t.Fatalf("Value not a bool: %v", err)
			}
			if v != tc.want {
				t.Errorf("%s = %v, want %v", tc.name, v, tc.want)
			}
		})
	}
}

// TestTrackingRateValidation verifies TrackingRate rejects malformed, missing and
// out-of-range values instead of silently selecting sidereal (ALP14).
func TestTrackingRateValidation(t *testing.T) {
	prev := mount.Get()
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(prev) })

	cases := []struct {
		name string
		q    string
		want int
	}{
		{"valid sidereal", "TrackingRate=0", 0},
		{"valid lunar", "TrackingRate=1", 0},
		{"valid solar", "TrackingRate=2", 0},
		{"malformed", "TrackingRate=abc", alpaca.ErrInvalidValue},
		{"missing", "", alpaca.ErrInvalidValue},
		{"out of range high", "TrackingRate=3", alpaca.ErrInvalidValue},
		{"out of range low", "TrackingRate=-1", alpaca.ErrInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runHandler(t, putTrackingRate, tc.q)
			if r.ErrorNumber != tc.want {
				t.Errorf("ErrorNumber=%d, want %d", r.ErrorNumber, tc.want)
			}
		})
	}
}

// TestTrackingRateRejectionPreservesRate verifies a rejected TrackingRate request
// does not modify the previously selected valid rate (R03).
func TestTrackingRateRejectionPreservesRate(t *testing.T) {
	prev := mount.Get()
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(prev) })

	if r := runHandler(t, putTrackingRate, "TrackingRate=2"); r.ErrorNumber != 0 {
		t.Fatalf("set valid rate: ErrorNumber=%d", r.ErrorNumber)
	}
	for _, q := range []string{"TrackingRate=abc", "TrackingRate=3", ""} {
		if r := runHandler(t, putTrackingRate, q); r.ErrorNumber != alpaca.ErrInvalidValue {
			t.Errorf("TrackingRate(%q) ErrorNumber=%d, want %d", q, r.ErrorNumber, alpaca.ErrInvalidValue)
		}
	}
	if got := mount.Get().SelectedTrackingRate(); got != 2 {
		t.Errorf("selected rate = %d, want 2 (unchanged after rejection)", got)
	}
}

// TestAxisRatesInvalidAxis verifies AxisRates rejects an invalid axis identifier
// (missing, negative, or beyond the TelescopeAxes enumeration) (ALP17/R01).
func TestAxisRatesInvalidAxis(t *testing.T) {
	prev := mount.Get()
	c := setCapableMount(2.0)
	t.Cleanup(func() { restoreInstance(prev, c) })

	for _, q := range []string{"", "Axis=-1", "Axis=3", "Axis=abc"} {
		r := runHandler(t, getAxisRates, q)
		if r.ErrorNumber != alpaca.ErrInvalidValue {
			t.Errorf("AxisRates(%q) ErrorNumber=%d, want %d", q, r.ErrorNumber, alpaca.ErrInvalidValue)
		}
	}
}

// TestAxisRatesTertiaryAxis verifies the valid-but-unsupported tertiary axis (2)
// returns an empty rate collection, not an error (R01).
func TestAxisRatesTertiaryAxis(t *testing.T) {
	prev := mount.Get()
	c := setCapableMount(2.0)
	t.Cleanup(func() { restoreInstance(prev, c) })

	r := runHandler(t, getAxisRates, "Axis=2")
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	if string(r.Value) != "[]" {
		t.Errorf("AxisRates(2) Value = %s, want []", string(r.Value))
	}
}

// TestCanMoveAxisTertiaryAxis verifies the tertiary axis reports false (not an
// error) (R01).
func TestCanMoveAxisTertiaryAxis(t *testing.T) {
	prev := mount.Get()
	c := setCapableMount(2.0)
	t.Cleanup(func() { restoreInstance(prev, c) })

	r := runHandler(t, getCanMoveAxis, "Axis=2")
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var v bool
	if err := json.Unmarshal(r.Value, &v); err != nil {
		t.Fatalf("Value not a bool: %v", err)
	}
	if v {
		t.Errorf("CanMoveAxis(2) = true, want false")
	}
}

// TestMoveAxisTertiaryAxis verifies the tertiary axis never generates a movement
// command and returns NotImplemented (R01).
func TestMoveAxisTertiaryAxis(t *testing.T) {
	prev := mount.Get()
	c := setCapableMount(2.0)
	t.Cleanup(func() { restoreInstance(prev, c) })

	r := runHandler(t, putMoveAxis, "Axis=2&Rate=1")
	if r.ErrorNumber != alpaca.ErrNotImplemented {
		t.Errorf("MoveAxis(2) ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotImplemented)
	}
}
