package mount

import (
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/pec"
)

func TestPecObserveExcludesInvalid(t *testing.T) {
	m := NewForTest(nil, 0, true, nil)
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	// A valid observation first.
	m.pecObserve(pec.Observation{Tracking: true, Uncertain: false, SendWallClockMs: 1, PierSide: "west"})
	// Invalid observations are discarded and split the interval.
	m.pecObserve(pec.Observation{Tracking: false, Uncertain: false, SendWallClockMs: 2})
	m.pecObserve(pec.Observation{Tracking: true, Uncertain: true, SendWallClockMs: 3})
	if got := m.PecStatus().Observations; got != 1 {
		t.Fatalf("observations = %d, want 1 (invalid discarded)", got)
	}
	// The next valid observation begins a new interval (the discard split it).
	m.pecObserve(pec.Observation{Tracking: true, Uncertain: false, SendWallClockMs: 4, PierSide: "west"})
	if got := m.PecStatus().Intervals; got != 2 {
		t.Fatalf("intervals = %d, want 2 (invalid discard split)", got)
	}
}

func TestPecSplitFromTransitions(t *testing.T) {
	m := NewForTest(nil, 0, true, nil)
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	m.pecObserve(pec.Observation{Tracking: true, SendWallClockMs: 1, PierSide: "west"})
	m.pecSplit()
	m.pecObserve(pec.Observation{Tracking: true, SendWallClockMs: 2, PierSide: "west"})
	if got := m.PecStatus().Intervals; got != 2 {
		t.Fatalf("intervals after split = %d, want 2", got)
	}
}

func TestExportPecSession(t *testing.T) {
	m := NewForTest(nil, 0, true, nil)
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	m.pecObserve(pec.Observation{
		Tracking: true, Uncertain: false,
		SendWallClockMs: 123, AcceptWallClockMs: 125, PhaseDeg: 12.5, VelocityDps: 0.004,
		DurationMs: 100, PierSide: "west", BootID: 1,
	})
	if err := m.StopPecLearning(); err != nil {
		t.Fatal(err)
	}
	csvOut, err := m.ExportPecSession()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(csvOut, "send_wall_clock_ms") || !strings.Contains(csvOut, "accept_wall_clock_ms") {
		t.Fatalf("CSV missing timestamp headers: %q", csvOut)
	}
	if !strings.Contains(csvOut, "123") || !strings.Contains(csvOut, "125") || !strings.Contains(csvOut, "12.5") {
		t.Fatalf("CSV missing observation values: %q", csvOut)
	}
}

func TestExportOnlyFromStopped(t *testing.T) {
	m := NewForTest(nil, 0, true, nil)
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ExportPecSession(); err == nil {
		t.Fatal("export before stop accepted")
	}
	if err := m.StopPecLearning(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ExportPecSession(); err != nil {
		t.Fatalf("export after stop: %v", err)
	}
}

func TestExportAfterFinalize(t *testing.T) {
	// A disconnected mount (nil client) still holds the finalized capture, so export
	// remains available without reconnecting.
	m := NewForTest(nil, 0, true, nil)
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	m.pecObserve(pec.Observation{Tracking: true, Uncertain: false, SendWallClockMs: 1})
	m.pec.Finalize() // the disconnect path finalizes (preserves) the capture
	if _, err := m.ExportPecSession(); err != nil {
		t.Fatalf("export after finalize: %v", err)
	}
}

func TestMountZeroValuePec(t *testing.T) {
	// A Mount constructed directly (not via NewForTest) has a zero-value pec
	// session, which must behave as idle without a nil-pointer panic.
	var m Mount
	if got := m.PecStatus().State; got != "idle" {
		t.Fatalf("zero-value pec state = %q, want idle", got)
	}
	if err := m.StartPecLearning(); err != nil {
		t.Fatalf("Start on zero-value pec: %v", err)
	}
	m.pecObserve(pec.Observation{Tracking: true, Uncertain: false, SendWallClockMs: 1})
	if err := m.StopPecLearning(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	m.pec.Finalize() // the disconnect path; must not panic on a value field
	if got := m.PecStatus().State; got != "stopped" {
		t.Fatalf("state = %q, want stopped", got)
	}
}
