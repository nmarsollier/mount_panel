package mount

import "testing"

// TestStopBumpsEpoch verifies a gateway-issued STOP bumps the STOP epoch, which a
// pending UNSTOW SET_HOME observes to cancel its reference establishment.
func TestStopBumpsEpoch(t *testing.T) {
	p := newScriptedPort("13,1,0\n") // STOP response
	m := newStowMount(t, p, "H300")

	if err := m.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if got := m.stopEpochRead(); got != 1 {
		t.Fatalf("stopEpoch = %d, want 1 after a STOP", got)
	}
	if got := p.sent(); got != "13,1\n" {
		t.Fatalf("wire = %q, want %q", got, "13,1\n")
	}
}

// TestStopBumpsEpochOnFailure (R02) verifies a failed STOP still bumps the epoch
// (so it cancels a pending UNSTOW) while preserving the original command error.
func TestStopBumpsEpochOnFailure(t *testing.T) {
	p := newScriptedPort("13,1,4\n") // STOP rejected (INTERNAL)
	m := newStowMount(t, p, "H300")

	if err := m.Stop(); err == nil {
		t.Fatal("Stop should return the firmware error")
	}
	if got := m.stopEpochRead(); got != 1 {
		t.Fatalf("stopEpoch = %d, want 1 even on a failed STOP", got)
	}
}
