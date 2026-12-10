package mount

import "testing"

// These deterministic regressions exercise the public SetTracking setter's idempotence against
// the scripted transport, without hardware. They verify the intended public result and the
// absence of unintended state transitions (no stray wire command). Under opMu there is no
// INVALID_STATE reconciliation: the fresh STATE short-circuit handles the already-satisfied
// cases, and a genuinely-busy state surfaces its error directly.

// Disable at REST is an idempotent no-op (no TRACKING_STOP).
func TestSetTrackingFalseOnRest(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 0, 0, 0, 0, 0, 0, 0, 1, 42, 0))
	if err := m.SetTracking(false); err != nil {
		t.Fatalf("SetTracking(false): %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single fresh STATE read (no TRACKING_STOP)", got)
	}
}

// Disable at PARKED is an idempotent no-op.
func TestSetTrackingFalseOnParked(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 3, 0, 0, 0, 0, 0, 0, 1, 42, 0))
	if err := m.SetTracking(false); err != nil {
		t.Fatalf("SetTracking(false): %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single fresh STATE read (no TRACKING_STOP)", got)
	}
}

// Disable on a manual-only session (mechanical tracking, no maintained base) is a no-op: the
// manual component is independent of the maintained base.
func TestSetTrackingFalseManualOnly(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 2, 0, 1, 0, 0, 0, 0, 1, 42, 0))
	if err := m.SetTracking(false); err != nil {
		t.Fatalf("SetTracking(false): %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single fresh STATE read (no TRACKING_STOP)", got)
	}
}

// Enable on maintained tracking is an idempotent no-op (no TRACKING).
func TestSetTrackingTrueOnMaintained(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0))
	if err := m.SetTracking(true); err != nil {
		t.Fatalf("SetTracking(true): %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single fresh STATE read (no TRACKING)", got)
	}
}

// Enable from REST issues TRACKING.
func TestSetTrackingTrueFromRest(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 0, 0, 0, 0, 0, 0, 0, 1, 42, 0),
		"6,2,0\n",
	)
	if err := m.SetTracking(true); err != nil {
		t.Fatalf("SetTracking(true): %v", err)
	}
	if got := p.sent(); got != "2,1\n6,2,0.004178074,0\n" {
		t.Fatalf("wire = %q, want fresh STATE then TRACKING", got)
	}
}

// Disable on maintained tracking issues TRACKING_STOP.
func TestSetTrackingFalseOnMaintained(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0),
		"8,2,0\n",
	)
	if err := m.SetTracking(false); err != nil {
		t.Fatalf("SetTracking(false): %v", err)
	}
	if got := p.sent(); got != "2,1\n8,2\n" {
		t.Fatalf("wire = %q, want fresh STATE then TRACKING_STOP", got)
	}
}

// Disable during a finite slew (a SLEW_AND_TRACK positioning phase) must not be silently
// satisfied: the disable is surfaced as an error, not a no-op.
func TestSetTrackingFalseSlewingNotSilent(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 1, 0, 0, 0, 0, 0, 0, 1, 42, 0),
		"8,2,11\n",
	)
	if err := m.SetTracking(false); err == nil {
		t.Fatal("SetTracking(false) silently satisfied a disable during a pending slew")
	}
	if got := p.sent(); got != "2,1\n8,2\n" {
		t.Fatalf("wire = %q, want fresh STATE then TRACKING_STOP (error surfaced)", got)
	}
}

// Enable when a finite op is genuinely busy must not be masked as idempotent success: the
// INVALID_STATE rejection is surfaced directly (no reconciliation re-read).
func TestSetTrackingTrueBusyNotMasked(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 1, 0, 0, 0, 0, 0, 0, 1, 42, 0),
		"6,2,11\n",
	)
	if err := m.SetTracking(true); err == nil {
		t.Fatal("SetTracking(true) masked a genuinely-busy finite op as idempotent success")
	}
	if got := p.sent(); got != "2,1\n6,2,0.004178074,0\n" {
		t.Fatalf("wire = %q", got)
	}
}

// SetTrackingRate at REST stores the setpoint without establishing maintained
// tracking (no TRACKING command).
func TestSetTrackingRateDoesNotEstablishTracking(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 0, 0, 0, 0, 0, 0, 0, 1, 42, 0))
	if err := m.SetTrackingRate(1); err != nil {
		t.Fatalf("SetTrackingRate: %v", err)
	}
	if m.SelectedTrackingRate() != 1 {
		t.Fatalf("SelectedTrackingRate = %d, want 1", m.SelectedTrackingRate())
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single fresh STATE read (no TRACKING)", got)
	}
}

// SetTrackingRate on maintained tracking hot-applies the rate as a TRACKING update.
func TestSetTrackingRateHotUpdatesMaintained(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0),
		"6,2,0\n",
	)
	if err := m.SetTrackingRate(1); err != nil {
		t.Fatalf("SetTrackingRate: %v", err)
	}
	if got := p.sent(); got != "2,1\n6,2,0.004025576,0\n" {
		t.Fatalf("wire = %q, want fresh STATE then TRACKING (lunar rate)", got)
	}
}
