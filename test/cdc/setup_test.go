//go:build integration

// Package cdc holds the direct gateway↔firmware CDC integration tests. They connect
// the production mountproto.Client (and, for the renewal/motion scenarios, a
// production mount.Mount over that client) to a live MOUNT v4 firmware over USB
// CDC-ACM.
//
// These tests must not run concurrently with the Alpaca integration suite
// (`test/alpaca`), which runs the full gateway (`go run .`) and owns the same
// serial port — run the two suites in separate phases.
//
// Real movement is opt-in: set CDC_MOTION=1. Movement tests require a prepared,
// known, safe mechanical state (HOME established by explicit operator action,
// position certain, REST, no active components) and never redefine HOME. When the
// owner explicitly requests hardware validation, set CDC_REQUIRE=1 so a missing or
// mismatched device fails rather than being silently skipped.
package cdc

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// safeMarginDeg is the required operational-limit margin for the bounded movement
// used by the motion scenarios (~0.25 deg/s for ≤ ~1.6 s, plus STOP deceleration).
// It is a conservative buffer, not a guarantee against an unbounded cleanup
// failure — a lost link that prevents termination requires operator intervention.
const safeMarginDeg = 2.0

// detectMount connects to the single live mount via the production detection path.
// Without CDC_REQUIRE=1 a missing mount skips (an optional hardware suite); with it,
// detection failure fails. NRM_TEST_PROFILE (reusing the firmware convention) fails
// the run when the connected device_id does not match.
func detectMount(t *testing.T) *mountproto.Client {
	t.Helper()
	c, err := mountproto.Detect()
	if err != nil {
		if os.Getenv("CDC_REQUIRE") == "1" {
			t.Fatalf("CDC_REQUIRE=1 but no mount detected: %v", err)
		}
		t.Skipf("no mount detected (set CDC_REQUIRE=1 to require hardware): %v", err)
	}
	// Register cleanup before profile verification so a mismatch never leaks the
	// detected serial connection without cleanup ownership.
	t.Cleanup(func() { c.Close() })
	verifyProfile(t, c)
	return c
}

// failOrSkip reports an unmet motion prerequisite: it fails when explicit hardware
// validation was requested (CDC_REQUIRE=1; CDC_MOTION=1 is already established by
// requireMotion before requireSafeState runs), and skips otherwise.
func failOrSkip(t *testing.T, msg string) {
	t.Helper()
	if os.Getenv("CDC_REQUIRE") == "1" {
		t.Fatalf("%s", msg)
	}
	t.Skipf("%s", msg)
}

// verifyProfile confirms the connected device matches the explicitly requested
// profile (NRM_TEST_PROFILE uses the firmware underscore convention).
func verifyProfile(t *testing.T, c *mountproto.Client) {
	t.Helper()
	profile := os.Getenv("NRM_TEST_PROFILE")
	if profile == "" {
		return
	}
	want := profile
	if profile == "nrm_ha" {
		want = "nrm-ha"
	}
	if got := c.Identity().DeviceID; got != want {
		t.Fatalf("profile mismatch: connected device_id %q, expected %q (NRM_TEST_PROFILE=%q)", got, want, profile)
	}
}

// newMotionMount builds a production mount.Mount over a detected client. The renewal
// worker lives in the Mount, so the renewal scenarios exercise it for real.
func newMotionMount(t *testing.T) (*mount.Mount, *mountproto.Client) {
	t.Helper()
	c := detectMount(t)
	caps, err := c.Caps()
	if err != nil {
		t.Fatalf("CAPS: %v", err)
	}
	m := mount.NewForTest(c, caps.BootID, caps.Caps.Geometry == "german", caps)
	t.Cleanup(func() { m.Disconnect() })
	return m, c
}

// requireMotion gates real-movement tests behind CDC_MOTION=1.
func requireMotion(t *testing.T) {
	t.Helper()
	if os.Getenv("CDC_MOTION") != "1" {
		t.Skip("CDC_MOTION=1 not set; real-movement tests are opt-in")
	}
}

// establishMaintainedTracking enables maintained tracking and confirms it, for the
// tracking-during-motion scenarios. The caller must first call requireSafeState and
// registerMotionCleanup (so STOP cleanup is registered before the first
// movement-capable request, in case a later STATE acquisition fails). It never
// weakens requireSafeState.
func establishMaintainedTracking(t *testing.T, m *mount.Mount, c *mountproto.Client) {
	t.Helper()
	if err := m.SetTracking(true); err != nil {
		t.Fatalf("SetTracking(true): %v", err)
	}
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if !s.TrackingMaintained || s.State != "tracking" {
		t.Fatalf("maintained tracking not established: state=%q maintained=%v", s.State, s.TrackingMaintained)
	}
}

// requireSafeState enforces a clean, safe mechanical precondition for movement: REST,
// no maintained tracking, no manual component, no pulse-guide component, certain
// position, and sufficient operational-limit margin. It refuses (skips) an unsafe
// state rather than automatically recovering it.
func requireSafeState(t *testing.T, c *mountproto.Client) {
	t.Helper()
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.State != "ready" {
		failOrSkip(t, "state "+s.State+", want ready (prepare the mount; no auto-recovery)")
	}
	if s.TrackingMaintained {
		failOrSkip(t, "maintained tracking active; disable it first")
	}
	if s.MoveAxisRaActive || s.MoveAxisDecActive {
		failOrSkip(t, "manual correction already active; cancel it first")
	}
	if s.PulseGuideRaActive || s.PulseGuideDecActive {
		failOrSkip(t, "pulse guide active; wait for it to finish")
	}
	if s.PositionUncertain {
		failOrSkip(t, "position_uncertain: establish HOME by explicit operator action first")
	}
	if !s.Power {
		failOrSkip(t, "power not reported OK; do not move without valid power")
	}
	cfg, err := c.ConfigGet()
	if err != nil {
		t.Fatalf("CONFIG_GET: %v", err)
	}
	// Numeric validity for the margin computation: a non-finite position or limit
	// would make the comparison meaningless and must not pass silently.
	if !finite(s.RaDeg) || !finite(s.DecDeg) ||
		!finite(cfg.RaMin) || !finite(cfg.RaMax) || !finite(cfg.DecMin) || !finite(cfg.DecMax) {
		failOrSkip(t, "non-finite position or operational limit")
	}
	if s.RaDeg < cfg.RaMin+safeMarginDeg || s.RaDeg > cfg.RaMax-safeMarginDeg {
		failOrSkip(t, "RA position too close to the operational limits (insufficient margin)")
	}
	if s.DecDeg < cfg.DecMin+safeMarginDeg || s.DecDeg > cfg.DecMax-safeMarginDeg {
		failOrSkip(t, "DEC position too close to the operational limits (insufficient margin)")
	}
}

// finite reports whether v is neither NaN nor ±Inf.
func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// registerMotionCleanup registers a cleanup that attempts global STOP before the
// session is disconnected, and confirms a clean REST via fresh STATE. It is
// registered before the first movement request. It never redefines HOME, resets
// uncertainty, restores movement or changes persistent configuration; a failure is
// reported as requiring operator intervention.
func registerMotionCleanup(t *testing.T, m *mount.Mount, c *mountproto.Client) {
	t.Helper()
	t.Cleanup(func() {
		if err := m.Stop(); err != nil {
			t.Errorf("cleanup STOP failed: %v — operator intervention may be required", err)
			return
		}
		s, err := c.State()
		if err != nil {
			t.Errorf("cleanup STATE after STOP failed: %v — operator intervention may be required", err)
			return
		}
		if s.MoveAxisRaActive || s.MoveAxisDecActive ||
			s.TrackingMaintained ||
			s.PulseGuideRaActive || s.PulseGuideDecActive ||
			s.State != "ready" {
			t.Errorf("cleanup STOP did not reach clean REST (state=%q ra=%v dec=%v tracking=%v pg_ra=%v pg_dec=%v) — operator intervention may be required",
				s.State, s.MoveAxisRaActive, s.MoveAxisDecActive,
				s.TrackingMaintained, s.PulseGuideRaActive, s.PulseGuideDecActive)
		}
	})
}

// waitMoveAxisActive polls a fresh (uncached) STATE until the given axis's manual
// correction flag reaches want, or the deadline elapses.
func waitMoveAxisActive(t *testing.T, c *mountproto.Client, dec bool, want bool, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s, err := c.State()
		if err != nil {
			t.Fatalf("STATE: %v", err)
		}
		active := s.MoveAxisRaActive
		if dec {
			active = s.MoveAxisDecActive
		}
		if active == want {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}
