package mount

import (
	"fmt"
	"testing"
)

// unstowState builds a 26-field STATE response with the lifecycle fields the
// UNSTOW admission and completion wait consume. boot_id is fixed at 9999 to match
// the NewForTest session identity used by newStowMount (no restart is detected).
func unstowState(id, state, atHome, uncertain, opID, positioningCompleted, termination, power int, raDeg, decDeg float64) string {
	return fmt.Sprintf("2,%d,0,%d,%.6f,%.6f,0,0,0,0,0,%d,%d,%d,%d,%d,%d,0,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n",
		id, state, raDeg, decDeg, atHome, uncertain, power, opID, positioningCompleted, termination)
}

// TestUnstowRejectsAdmission verifies the admission gates: rest, at_home (which
// already implies a valid reference) and operation_id == 0. A rejection issues no
// movement command.
func TestUnstowRejectsAdmission(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"not ready", unstowState(1, 1, 1, 0, 0, 0, 0, 1, 0, 0)},
		{"not at home", unstowState(1, 0, 0, 0, 0, 0, 0, 1, 0, 0)},
		{"uncertain", unstowState(1, 0, 0, 1, 0, 0, 0, 1, 0, 0)},
		{"movement occurred", unstowState(1, 0, 1, 0, 5, 0, 0, 1, 0, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newScriptedPort(tc.line)
			m := newStowMount(t, p, "H300")
			preStore(m, "H300", 10.0, 20.0)
			if err := m.Unstow(); err == nil {
				t.Error("Unstow should reject this state")
			}
			if got := p.sent(); got != "2,1\n" {
				t.Errorf("wire = %q, want only the admission STATE read", got)
			}
		})
	}
}

// TestUnstowDefaultNoMovement verifies an absent stored position (the default
// (0,0)) needs no inverse movement: UNSTOW applies SET_HOME directly.
func TestUnstowDefaultNoMovement(t *testing.T) {
	p := newScriptedPort(
		unstowState(1, 0, 1, 0, 0, 0, 0, 1, 0, 0), // admission: ready, at_home, opID 0
		"14,2,0\n", // SET_HOME
	)
	m := newStowMount(t, p, "H300")

	if err := m.Unstow(); err != nil {
		t.Fatalf("Unstow: %v", err)
	}
	if got, want := p.sent(), "2,1\n14,2\n"; got != want {
		t.Fatalf("wire = %q, want %q (default (0,0) → SET_HOME only)", got, want)
	}
}

// TestUnstowFullSequence verifies the full flow: SLEW_TO(-stow), wait for the
// captured operation's completed termination, then SET_HOME.
func TestUnstowFullSequence(t *testing.T) {
	p := newScriptedPort(
		unstowState(1, 0, 1, 0, 0, 0, 0, 1, 0, 0),     // admission
		"5,2,0\n",                                     // SLEW_TO
		unstowState(3, 1, 0, 0, 2, 0, 0, 1, -10, -20), // post-slew: slewing, opID 2
		unstowState(4, 0, 0, 0, 2, 1, 1, 1, -10, -20), // poll: completed
		unstowState(5, 0, 0, 0, 2, 1, 1, 1, -10, -20), // final verify: completed
		"14,6,0\n", // SET_HOME
	)
	m := newStowMount(t, p, "H300")
	preStore(m, "H300", 10.0, 20.0)

	if err := m.Unstow(); err != nil {
		t.Fatalf("Unstow: %v", err)
	}
	if got, want := p.sent(), "2,1\n5,2,-10,-20\n2,3\n2,4\n2,5\n14,6\n"; got != want {
		t.Fatalf("wire = %q, want %q", got, want)
	}
}

// TestUnstowPositioningStopped verifies a STOP during the slew (termination
// "stopped") aborts with no SET_HOME.
func TestUnstowPositioningStopped(t *testing.T) {
	p := newScriptedPort(
		unstowState(1, 0, 0, 0, 2, 0, 2, 1, -10, -20), // poll: termination "stopped"
	)
	m := newStowMount(t, p, "H300")
	plan := unstowPlan{cap: m.captureSession(), opID: 2, bootID: 9999, timeout: unstowTimeout(10, 20, 6)}
	if err := m.unstowAwait(plan); err == nil {
		t.Fatal("unstowAwait should abort on a stopped positioning")
	}
	if got := p.sent(); got != "2,1\n" {
		t.Errorf("wire = %q, want only the poll STATE read", got)
	}
}

// TestUnstowStopCancelsSetHome verifies a STOP that arrives after the slew
// completed but before SET_HOME (observed via the STOP epoch) aborts the
// reference establishment.
func TestUnstowStopCancelsSetHome(t *testing.T) {
	p := newScriptedPort(
		unstowState(1, 0, 0, 0, 2, 1, 1, 1, -10, -20), // poll: completed
		unstowState(2, 0, 0, 0, 2, 1, 1, 1, -10, -20), // final verify: completed
	)
	m := newStowMount(t, p, "H300")
	m.mu.Lock()
	m.stopEpoch = 1 // simulate a STOP after the slew completed
	m.mu.Unlock()

	plan := unstowPlan{cap: m.captureSession(), opID: 2, bootID: 9999, epoch: 0, timeout: unstowTimeout(10, 20, 6)}
	if err := m.unstowAwait(plan); err == nil {
		t.Fatal("unstowAwait should abort when STOP arrived before SET_HOME")
	}
	if got := p.sent(); got != "2,1\n2,2\n" {
		t.Errorf("wire = %q, want the two STATE reads and no SET_HOME", got)
	}
}

// TestUnstowPowerLossAborts (R01) verifies a power loss after COMPLETED — which
// the firmware preserves as a "completed" termination — still aborts with no
// SET_HOME.
func TestUnstowPowerLossAborts(t *testing.T) {
	p := newScriptedPort(
		unstowState(1, 0, 0, 0, 2, 1, 1, 0, -10, -20), // completed but power lost
	)
	m := newStowMount(t, p, "H300")
	plan := unstowPlan{cap: m.captureSession(), opID: 2, bootID: 9999, timeout: unstowTimeout(10, 20, 6)}
	if err := m.unstowAwait(plan); err == nil {
		t.Fatal("unstowAwait should abort when power is lost")
	}
	if got := p.sent(); got != "2,1\n" {
		t.Errorf("wire = %q, want only the poll STATE read", got)
	}
}

// TestUnstowUncertainAborts (R01) verifies an uncertain reference during the wait
// aborts with no SET_HOME.
func TestUnstowUncertainAborts(t *testing.T) {
	p := newScriptedPort(
		unstowState(1, 0, 0, 1, 2, 1, 1, 1, -10, -20), // completed but reference uncertain
	)
	m := newStowMount(t, p, "H300")
	plan := unstowPlan{cap: m.captureSession(), opID: 2, bootID: 9999, timeout: unstowTimeout(10, 20, 6)}
	if err := m.unstowAwait(plan); err == nil {
		t.Fatal("unstowAwait should abort when the reference is uncertain")
	}
	if got := p.sent(); got != "2,1\n" {
		t.Errorf("wire = %q, want only the poll STATE read", got)
	}
}
