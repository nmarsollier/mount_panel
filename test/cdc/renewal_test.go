//go:build integration

package cdc

import (
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// These tests exercise the production renewal worker against the live firmware's
// renewable MoveAxis authorization. They are functional: they verify the manual
// component remains active across many authorization lifetimes (no spurious expiry)
// and is removed on explicit cancellation or STOP. They do not assert a fixed
// cadence — the timing measurement is owner-side (full gateway + events log + STATE
// flags; see the analysis §11).

// TestMoveAxisDuringMaintainedTracking verifies a manual correction composes with the
// maintained base (B+M): the mechanical RA advances at the combined velocity, in the expected
// direction, across several authorization lifetimes, and cancellation removes the manual
// velocity contribution (not merely the active flag) while preserving the base tracking.
func TestMoveAxisDuringMaintainedTracking(t *testing.T) {
	requireMotion(t)
	m, c := newMotionMount(t)
	requireSafeState(t, c)
	registerMotionCleanup(t, m, c)
	establishMaintainedTracking(t, m, c)

	// M is 10% of max_continuous_dps (2.5 deg/s), so the bounded travel stays well inside the
	// safe margin required by requireSafeState. B is the maintained sidereal base velocity,
	// read fresh from STATE before any manual correction.
	const M = 0.25
	var s *mountproto.StateResponse
	s0, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	B := s0.RaVelocityDps
	ra0 := s0.RaDeg
	if !finite(ra0) || !finite(B) {
		t.Fatalf("non-finite initial position or base velocity: ra=%v B=%v", ra0, B)
	}
	// Independently verify B is a plausible maintained sidereal RA rate (≈0.004 deg/s), rather
	// than trusting the reported B as the only oracle.
	if B < 0.001 || B > 0.02 {
		t.Fatalf("base RA velocity %.5f °/s outside the sidereal range [0.001, 0.02]", B)
	}

	if err := m.MoveAxis(0, M); err != nil {
		t.Fatalf("MoveAxis: %v", err)
	}

	// Observe several ~200 ms intervals — spanning ~6 of the 250 ms authorization lifetimes,
	// so the renewal worker must keep the correction alive. The +M manual rate must advance the
	// mechanical RA in the +RA direction for every profile (German/fork): the firmware
	// integrates the signed manual rate into the executed RA position. Each sample must be
	// finite, the RA must progress monotonically, and the velocity must stay near B+M.
	const intervals = 8
	const step = 200 * time.Millisecond
	prev := ra0
	start := time.Now()
	for i := 0; i < intervals; i++ {
		time.Sleep(step)
		s, err = c.State()
		if err != nil {
			t.Fatalf("STATE: %v", err)
		}
		if !s.TrackingMaintained {
			t.Fatal("MoveAxis lost maintained tracking")
		}
		if !s.MoveAxisRaActive {
			t.Fatalf("RA manual correction expired after ~%dms (renewal worker failed)", (i+1)*200)
		}
		if !finite(s.RaDeg) || !finite(s.RaVelocityDps) {
			t.Fatalf("non-finite position or velocity after ~%dms", (i+1)*200)
		}
		if s.RaDeg <= prev {
			t.Fatalf("mechanical RA did not progress monotonically: %.6f → %.6f° (interval %d)", prev, s.RaDeg, i)
		}
		if s.RaVelocityDps < 0.5*(B+M) || s.RaVelocityDps > 1.5*(B+M) {
			t.Fatalf("RA velocity %.5f °/s outside [%.5f, %.5f] (B+M=%.5f)", s.RaVelocityDps, 0.5*(B+M), 1.5*(B+M), B+M)
		}
		prev = s.RaDeg
	}
	elapsed := time.Since(start)

	// Displacement between 50% and 150% of the (B+M) oracle. This is a coarse functional
	// movement bound (a still axis, a wrong direction, or a runaway all fail), not a precision
	// guarantee of the exact velocity.
	delta := prev - ra0
	expected := (B + M) * elapsed.Seconds()
	if delta < 0.5*expected || delta > 1.5*expected {
		t.Fatalf("mechanical RA displacement %.4f° over %v outside [%.4f, %.4f] (B+M=%.5f °/s)", delta, elapsed, 0.5*expected, 1.5*expected, B+M)
	}

	// Cancel: the manual velocity contribution is removed — the RA returns to the base B,
	// not merely to a cleared flag — while maintained tracking is preserved.
	if err := m.MoveAxis(0, 0); err != nil {
		t.Fatalf("cancel RA: %v", err)
	}
	s, err = c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if !s.TrackingMaintained {
		t.Fatal("cancelling RA lost maintained tracking")
	}
	if s.MoveAxisRaActive {
		t.Fatal("RA manual component still active after cancellation")
	}
	if s.RaVelocityDps < 0.5*B || s.RaVelocityDps > 1.5*B {
		t.Fatalf("RA velocity after cancel %.5f °/s not back to base B=%.5f (manual not removed)", s.RaVelocityDps, B)
	}
	// Establish M is removed by position too: over a window the RA advances only at the base B.
	// The bound is coarse and quantization-aware — a correct quantized sidereal trajectory may
	// advance zero or one step (e.g. ~0.0035° on a 4:1 / 1.8° Monturita at MRES128) over this
	// window, while a still-active manual M=0.25°/s would advance ~0.1°. The velocity check
	// above is the precise evidence; this position check is a coarse confirmation.
	post0 := s.RaDeg
	postStart := time.Now()
	time.Sleep(2 * step)
	spost, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	postElapsed := time.Since(postStart).Seconds()
	if !spost.TrackingMaintained {
		t.Fatal("tracking lost after cancel")
	}
	postDelta := spost.RaDeg - post0
	if !finite(postDelta) {
		t.Fatalf("non-finite post-cancel RA displacement")
	}
	if postDelta < 0 {
		t.Fatalf("post-cancel RA regressed: Δ=%.6f° over %.3fs", postDelta, postElapsed)
	}
	if postDelta > 0.1*M*postElapsed {
		t.Fatalf("post-cancel RA advanced %.6f° over %.3fs — manual M not removed (bound %.6f°)", postDelta, postElapsed, 0.1*M*postElapsed)
	}
}

// TestMoveAxisSustainedRenewal sustains a manual RA correction across multiple
// 250 ms authorization lifetimes and verifies it is removed by explicit
// cancellation. A failed renewal worker would let the authorization lapse and the
// firmware would remove the manual component within ~250 ms + its 50 ms coordinator
// poll.
func TestMoveAxisSustainedRenewal(t *testing.T) {
	requireMotion(t)
	m, c := newMotionMount(t)
	requireSafeState(t, c)
	registerMotionCleanup(t, m, c)

	if err := m.MoveAxis(0, 0.25); err != nil {
		t.Fatalf("MoveAxis: %v", err)
	}
	// Sustain for ~1.6 s wall-clock (8 × 200 ms waits; this is not exactly eight
	// 250 ms authorization lifetimes — the actual elapsed duration also includes
	// each STATE round-trip). Poll fresh STATE.
	for i := 0; i < 8; i++ {
		time.Sleep(200 * time.Millisecond)
		s, err := c.State()
		if err != nil {
			t.Fatalf("STATE: %v", err)
		}
		if !s.MoveAxisRaActive {
			t.Fatalf("RA manual correction expired after ~%dms (renewal worker failed)", (i+1)*200)
		}
	}
	// Explicit cancellation removes it.
	if err := m.MoveAxis(0, 0); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !waitMoveAxisActive(t, c, false, false, 2*time.Second) {
		t.Fatal("RA manual correction not removed after cancellation")
	}
}

// TestMoveAxisIndependentAxes establishes manual corrections on both axes, sustains
// both across lifetimes, cancels RA only, sustains DEC alone across further
// lifetimes, then cancels DEC — and verifies neither authorization is automatically
// recreated.
func TestMoveAxisIndependentAxes(t *testing.T) {
	requireMotion(t)
	m, c := newMotionMount(t)
	requireSafeState(t, c)
	registerMotionCleanup(t, m, c)

	if err := m.MoveAxisSpeed(0.25, 0.25); err != nil {
		t.Fatalf("MoveAxisSpeed: %v", err)
	}
	// Both axes survive multiple lifetimes.
	for i := 0; i < 4; i++ {
		time.Sleep(200 * time.Millisecond)
		s, err := c.State()
		if err != nil {
			t.Fatalf("STATE: %v", err)
		}
		if !s.MoveAxisRaActive || !s.MoveAxisDecActive {
			t.Fatalf("both axes should stay active, got ra=%v dec=%v after ~%dms",
				s.MoveAxisRaActive, s.MoveAxisDecActive, (i+1)*200)
		}
	}

	// Cancel RA only; DEC must survive and RA must not be recreated.
	if err := m.MoveAxis(0, 0); err != nil {
		t.Fatalf("cancel RA: %v", err)
	}
	if !waitMoveAxisActive(t, c, false, false, 2*time.Second) {
		t.Fatal("RA manual correction not removed")
	}
	for i := 0; i < 4; i++ {
		time.Sleep(200 * time.Millisecond)
		s, err := c.State()
		if err != nil {
			t.Fatalf("STATE: %v", err)
		}
		if s.MoveAxisRaActive {
			t.Fatalf("RA authorization recreated after cancellation (auto-reauthorization)")
		}
		if !s.MoveAxisDecActive {
			t.Fatalf("DEC correction lost after RA cancellation after ~%dms", (i+1)*200)
		}
	}

	// Cancel DEC.
	if err := m.MoveAxis(1, 0); err != nil {
		t.Fatalf("cancel DEC: %v", err)
	}
	if !waitMoveAxisActive(t, c, true, false, 2*time.Second) {
		t.Fatal("DEC manual correction not removed")
	}
	// Neither axis auto-recreated.
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.MoveAxisRaActive || s.MoveAxisDecActive {
		t.Fatalf("authorization auto-recreated after cancellation: ra=%v dec=%v",
			s.MoveAxisRaActive, s.MoveAxisDecActive)
	}
}

// TestStopClearsManual establishes manual corrections on both axes, confirms both
// are active, executes a global STOP, confirms both are inactive with a REST
// terminal state, and verifies neither authorization is recreated across subsequent
// nominal renewal intervals.
func TestStopClearsManual(t *testing.T) {
	requireMotion(t)
	m, c := newMotionMount(t)
	requireSafeState(t, c)
	registerMotionCleanup(t, m, c)

	if err := m.MoveAxisSpeed(0.25, 0.25); err != nil {
		t.Fatalf("MoveAxisSpeed: %v", err)
	}
	// Both components active before STOP.
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if !s.MoveAxisRaActive || !s.MoveAxisDecActive {
		t.Fatalf("both axes should be active before STOP, got ra=%v dec=%v",
			s.MoveAxisRaActive, s.MoveAxisDecActive)
	}

	// Global STOP.
	if err := m.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	s, err = c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.MoveAxisRaActive || s.MoveAxisDecActive {
		t.Fatalf("manual correction still active after STOP: ra=%v dec=%v",
			s.MoveAxisRaActive, s.MoveAxisDecActive)
	}
	if s.State != "ready" {
		t.Fatalf("state = %q, want ready after STOP", s.State)
	}

	// No reauthorization across subsequent nominal renewal intervals.
	for i := 0; i < 4; i++ {
		time.Sleep(200 * time.Millisecond)
		s, err = c.State()
		if err != nil {
			t.Fatalf("STATE: %v", err)
		}
		if s.MoveAxisRaActive || s.MoveAxisDecActive {
			t.Fatalf("authorization recreated after STOP: ra=%v dec=%v",
				s.MoveAxisRaActive, s.MoveAxisDecActive)
		}
	}
}
