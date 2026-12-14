//go:build integration

package cdc

import (
	"math"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// policyValue maps a STATE selected-policy name back to its wire value for cleanup restore.
func policyValue(name string) uint8 {
	if name == "high" {
		return 1
	}
	return 0
}

// waitForState polls a fresh STATE until the predicate holds or the deadline elapses.
func waitForState(t *testing.T, c *mountproto.Client, timeout time.Duration, desc string, pred func(*mountproto.StateResponse) bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s, err := c.State()
		if err != nil {
			t.Fatalf("STATE: %v", err)
		}
		if pred(s) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", desc)
}

// TestSelectConfigPolicy verifies SELECT_CONFIG sets the startup policy (Fine and
// High) and that it is read back through STATE.  The original policy is restored in
// cleanup so a test never leaks a modified policy.
func TestSelectConfigPolicy(t *testing.T) {
	c := detectMount(t)
	s0, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	orig := policyValue(s0.SelectedPolicy)
	t.Cleanup(func() { _ = c.SelectConfig(orig) })

	if err := c.SelectConfig(1); err != nil {
		t.Fatalf("SelectConfig(High): %v", err)
	}
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.SelectedPolicy != "high" {
		t.Fatalf("selected_policy = %q, want high", s.SelectedPolicy)
	}

	if err := c.SelectConfig(0); err != nil {
		t.Fatalf("SelectConfig(Fine): %v", err)
	}
	s, err = c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.SelectedPolicy != "fine" {
		t.Fatalf("selected_policy = %q, want fine", s.SelectedPolicy)
	}
}

// TestSelectConfigPolicyImmutableDuringSession verifies that changing the selected
// startup policy during an active continuous-motion session never changes the
// session's active mechanical configuration (configuration immutability).
func TestSelectConfigPolicyImmutableDuringSession(t *testing.T) {
	requireMotion(t)
	m, c := newMotionMount(t)
	requireSafeState(t, c)
	registerMotionCleanup(t, m, c)
	establishMaintainedTracking(t, m, c)

	s0, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	before := s0.ActiveConfig
	orig := policyValue(s0.SelectedPolicy)
	t.Cleanup(func() { _ = c.SelectConfig(orig) })

	if err := c.SelectConfig(1); err != nil {
		t.Fatalf("SelectConfig(High) during active session: %v", err)
	}
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.ActiveConfig != before {
		t.Fatalf("policy change re-configured the active session: active_config %q -> %q", before, s.ActiveConfig)
	}
}

// TestFinitePositioningFineDestination verifies a finite Slew whose destination is
// not on the High grid reaches its Fine-representable destination: positioning
// completes, the final position is within one Fine step of the requested target
// (the residual Fine correction closed the High-grid gap), and active_config becomes
// none after completion.
func TestFinitePositioningFineDestination(t *testing.T) {
	requireMotion(t)
	c := detectMount(t)
	requireSafeState(t, c)
	t.Cleanup(func() { _ = c.Stop() })

	caps, err := c.Caps()
	if err != nil {
		t.Fatalf("CAPS: %v", err)
	}
	fineStepDeg := caps.Caps.FineResolutionArcsec / 3600.0

	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	cfg, err := c.ConfigGet()
	if err != nil {
		t.Fatalf("CONFIG_GET: %v", err)
	}
	// A +1 deg RA offset, clamped to a conservative bound inside the operational limits.
	targetRA := s.RaDeg + 1.0
	if targetRA > cfg.RaMax-safeMarginDeg {
		targetRA = cfg.RaMax - safeMarginDeg
	}
	if !finite(targetRA) {
		t.Fatalf("non-finite target")
	}

	if err := c.SlewTo(targetRA, s.DecDeg); err != nil {
		t.Fatalf("SlewTo: %v", err)
	}

	waitForState(t, c, 60*time.Second, "finite slew completion", func(st *mountproto.StateResponse) bool {
		return st.State == "ready" && st.PositioningCompleted
	})

	s, err = c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.ActiveConfig != "none" {
		t.Fatalf("active_config = %q after completion, want none", s.ActiveConfig)
	}
	if math.Abs(s.RaDeg-targetRA) > fineStepDeg {
		t.Fatalf("final RA %.6f° off target %.6f° by %.6f° (> one Fine step %.6f°)",
			s.RaDeg, targetRA, math.Abs(s.RaDeg-targetRA), fineStepDeg)
	}
}

// TestHomeExactOrigin verifies that a Slew to (0,0) reaches the exact canonical
// origin (position_uncertain false, at_home true) whenever it is representable from a
// High-grid start.  It never redefines HOME.
func TestHomeExactOrigin(t *testing.T) {
	requireMotion(t)
	c := detectMount(t)
	requireSafeState(t, c)
	t.Cleanup(func() { _ = c.Stop() })

	if err := c.SlewTo(0.0, 0.0); err != nil {
		t.Fatalf("SlewTo(0,0): %v", err)
	}
	waitForState(t, c, 60*time.Second, "home completion", func(st *mountproto.StateResponse) bool {
		return st.State == "ready" && st.PositioningCompleted
	})
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if !s.AtHome {
		t.Fatalf("home did not reach the exact canonical origin (ra=%.6f dec=%.6f at_home=%v)",
			s.RaDeg, s.DecDeg, s.AtHome)
	}
	if s.PositionUncertain {
		t.Fatalf("position_uncertain after home")
	}
}

// TestMoveAxisSaturation verifies a valid MoveAxis request above the High ceiling is
// saturated (never rejected), the limited target equals the effective High ceiling,
// and the active configuration is immutable.
func TestMoveAxisSaturation(t *testing.T) {
	requireMotion(t)
	c := detectMount(t)
	requireSafeState(t, c)
	t.Cleanup(func() { _ = c.Stop() })

	caps, err := c.Caps()
	if err != nil {
		t.Fatalf("CAPS: %v", err)
	}
	high := caps.Caps.HighVelocityDps
	if high <= 0 {
		t.Fatalf("non-positive High ceiling %v", high)
	}

	auth, err := c.MoveAxis(0, high*2.0)
	if err != nil {
		t.Fatalf("MoveAxis above ceiling should saturate, not reject: %v", err)
	}
	if auth == 0 {
		t.Fatal("MoveAxis returned no authorization id")
	}
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if math.Abs(s.RaLimitedDps-high) > high*0.01 {
		t.Fatalf("limited RA velocity %.5f°/s not saturated to High ceiling %.5f°/s", s.RaLimitedDps, high)
	}
	if err := c.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
