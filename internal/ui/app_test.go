package ui

import (
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mount"
)

// TestAppBindingDelegation verifies the Wails binding delegates to the mount model.
// It uses a disconnected Mount (no hardware), so only the delegation — not the
// firmware behaviour — is exercised. This is a binding-contract test, not a
// frontend-to-backend integration test.
func TestAppBindingDelegation(t *testing.T) {
	m := mount.NewForTest(nil, 0, true, nil)
	mount.SetInstance(m)
	defer func() { mount.SetInstance(nil) }()

	a := NewApp()

	// Status delegates: a disconnected mount reports "disconnected".
	if st := a.Status(); st.Status != "disconnected" {
		t.Fatalf("Status() status = %q, want disconnected", st.Status)
	}

	// MoveAxisSpeed delegates: a disconnected mount returns errNotConnected.
	if err := a.MoveAxisSpeed(0.5, 0.5); err == nil {
		t.Fatal("MoveAxisSpeed() = nil, want errNotConnected on a disconnected mount")
	}

	// SetTracking("none") delegates to SetTracking(false): errNotConnected.
	if err := a.SetTracking("none"); err == nil {
		t.Fatal("SetTracking(none) = nil, want errNotConnected on a disconnected mount")
	}
}

// TestTemperatureHistoryThreeSeries verifies the rolling temperature window
// carries the three sensors (ambient, mirror, focuser) with nil preserved for
// unavailable readings, and that samples are pruned to the window.
func TestTemperatureHistoryThreeSeries(t *testing.T) {
	a := NewApp()
	ambient := 18.0
	mirror := 16.0
	eafC := 20.0

	// First sample: all three present.
	a.temperatureAppend(TemperatureSample{TsMs: 1000, Ambient: &ambient, Mirror: &mirror, EAFC: &eafC})
	// Second sample: mirror absent (nil), focuser present.
	a.temperatureAppend(TemperatureSample{TsMs: 2000, Ambient: &ambient, EAFC: &eafC})

	h := a.TemperatureHistory()
	if len(h.Samples) != 2 {
		t.Fatalf("samples = %d, want 2", len(h.Samples))
	}
	if h.Samples[0].EAFC == nil || *h.Samples[0].EAFC != 20.0 {
		t.Fatalf("sample 0 eaf_c = %v, want 20.0", h.Samples[0].EAFC)
	}
	if h.Samples[1].Mirror != nil {
		t.Fatalf("sample 1 mirror = %v, want nil", *h.Samples[1].Mirror)
	}
	if h.Samples[1].EAFC == nil || *h.Samples[1].EAFC != 20.0 {
		t.Fatalf("sample 1 eaf_c = %v, want 20.0", h.Samples[1].EAFC)
	}
}

// TestTemperatureHistoryPrunes verifies samples older than temperatureWindow are
// dropped, keeping the buffer bounded.
func TestTemperatureHistoryPrunes(t *testing.T) {
	a := NewApp()
	now := time.Now().UnixMilli()
	old := now - temperatureWindow.Milliseconds() - 1
	fresh := now

	v := 1.0
	a.temperatureAppend(TemperatureSample{TsMs: old, Ambient: &v})
	a.temperatureAppend(TemperatureSample{TsMs: fresh, Ambient: &v})

	h := a.TemperatureHistory()
	if len(h.Samples) != 1 || h.Samples[0].TsMs != fresh {
		t.Fatalf("samples = %+v, want only the fresh sample", h.Samples)
	}
}
