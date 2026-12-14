//go:build integration

// MAN — Manual centering and movement (MoveAxis).
//
// MoveAxis establishes a continuous manual correction on an axis. The public observation of
// "the correction is active / cancelled" uses two state-appropriate signals:
//
//   - celestial drift/stability: during the correction the celestial coordinate drifts at
//     the requested rate; after cancellation it settles. Under maintained sidereal tracking
//     the celestial coordinate returns to ~constant (the base maintains); from REST it
//     returns to the natural sidereal rate (not zero) — so REST and tracking use distinct
//     expectations.
//   - the public Slewing property: per the ASCOM contract Slewing must be True during
//     MoveAxis (motion from a Slew method *or* MoveAxis; only tracking/PulseGuide/rate motion
//     are excluded). The gateway derives Slewing from the firmware state and reports False
//     during a MoveAxis session — confirmed regression E534. TestSlewingDuringMoveAxis is the
//     executable regression: it asserts the correct contract and therefore fails until E534 is
//     fixed in production (separate authorization).
package alpaca

import (
	"net/url"
	"testing"
	"time"
)

// moveAxisObserve is the observation deadline for a single MoveAxis manual-correction
// phase. It covers the whole sequence: the PERF01 STATE cache TTL (800 ms, so the first
// fresh sample is a distinct acquisition), drift accumulation to the displacement
// threshold at the move_max ceiling, and the sustained-movement stabilityWindow (1 s).
const moveAxisObserve = 10 * time.Second

// raRateWindow is the window over which the post-cancel REST RA drift rate is measured. It is
// long enough (5 s) to resolve the manual-vs-residual rate difference above the RA reporting
// resolution.
const raRateWindow = 5 * time.Second

// moveObserveStart positions the mount for a clean MoveAxis observation: a configured
// site/time (valid celestial coordinates) and a pole-away, limit-away position so the
// manual correction produces a well-defined, measurable celestial drift.
func moveObserveStart(t *testing.T, c *Client) {
	t.Helper()
	setupSiteTime(t, c)
	gotoArrival(t, c, 6.0, -60.0)
	requireValidRADec(t, c)
}

// requireManualStopped asserts that, after cancelling a manual correction from REST, the
// celestial-RA drift rate has dropped well below the manual rate — the manual component is
// removed. It is an upper bound only: it does not assert that the residual equals the
// sidereal rate (a frozen coordinate would pass), because sidereal-rate correctness is
// TestTrackingKeepsRAStable's lower-bound concern, not this test's.
func requireManualStopped(t *testing.T, c *Client) {
	t.Helper()
	rate := raDriftRateDegPerS(t, c, raRateWindow)
	if rate > manualStopRateDegPerS {
		t.Fatalf("RA still drifting after cancel: %.5f °/s > %.3f °/s (manual not removed)", rate, manualStopRateDegPerS)
	}
}

func move(t *testing.T, c *Client, axis int, rate float64) {
	t.Helper()
	c.putOK(t, "moveaxis", url.Values{"Axis": {uitoa(uint32(axis))}, "Rate": {fs(rate)}}, nil)
}

// moveAxisMax reads the advertised continuous MoveAxis maximum (the effective High
// velocity) from AxisRates. It is the firmware-reported capability — never a
// hardcoded profile constant — used by the MoveAxis admission tests.
func moveAxisMax(t *testing.T, c *Client) float64 {
	t.Helper()
	r, err := c.get("axisrates", url.Values{"Axis": {"0"}})
	if err != nil {
		t.Fatalf("axisrates(Axis=0): %v", err)
	}
	if r.ErrorNumber != 0 {
		t.Fatalf("axisrates(Axis=0) ErrorNumber=%d", r.ErrorNumber)
	}
	rates, ok := r.Value.([]any)
	if !ok || len(rates) != 1 {
		t.Fatalf("axisrates(Axis=0) = %v, want one range", r.Value)
	}
	rng, ok := rates[0].(map[string]any)
	if !ok {
		t.Fatalf("axisrates(Axis=0) entry is not an object: %v", rates[0])
	}
	maximum, ok := rng["Maximum"].(float64)
	if !ok || !finite(maximum) || maximum <= 0 {
		t.Fatalf("axisrates(Axis=0) Maximum is not a positive finite number: %v", rng["Maximum"])
	}
	return maximum
}

// TestSlewingDuringMoveAxis is the executable E534 regression. The ASCOM contract requires
// Slewing = True while the telescope is moving from a Slew method *or* MoveAxis, and False
// for tracking/PulseGuide/rate motion only. E534 (GO-CP3) fixed the derivation — Slewing now
// reflects finite positioning or an active manual MoveAxis component — so the MoveAxis
// assertions below pass; the tracking-only, finite-slew and PulseGuide assertions document the
// correct boundaries.
func TestSlewingDuringMoveAxis(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	// RA MoveAxis: the axis genuinely moves (celestial drift), yet Slewing must also be True.
	ra0 := mustFloat(t, c, "rightascension")
	move(t, c, 0, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)
	if !mustBool(t, c, "slewing") {
		t.Error("E534: RA axis is moving but Slewing is False (ASCOM requires True during MoveAxis)")
	}

	// DEC MoveAxis.
	dec0 := mustFloat(t, c, "declination")
	move(t, c, 1, 1.0)
	waitDrift(t, c, "declination", dec0, 0.1, false, moveAxisObserve)
	if !mustBool(t, c, "slewing") {
		t.Error("E534: DEC axis is moving but Slewing is False")
	}

	// Cancel RA only: the DEC manual axis remains active → Slewing still True.
	move(t, c, 0, 0.0)
	waitStable(t, c, "rightascension", 0.01, true)
	if !mustBool(t, c, "slewing") {
		t.Error("E534: DEC manual axis still active but Slewing is False")
	}

	// Cancel DEC: only maintained tracking remains → Slewing False (correct boundary).
	move(t, c, 1, 0.0)
	waitStable(t, c, "declination", 0.1, false)
	if mustBool(t, c, "slewing") {
		t.Error("Slewing must be False while only maintained tracking remains")
	}

	// Finite slew from REST → Slewing True during, then False after (correct boundary).
	c.putOK(t, "tracking", url.Values{"Tracking": {"false"}}, nil)
	waitTracking(t, c, false)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"7.0"}, "Declination": {"-55.0"}}, nil)
	waitSlewing(t, c)
	if !mustBool(t, c, "slewing") {
		t.Error("Slewing must be True during a finite slew")
	}
	waitNotSlewing(t, c)

	// PulseGuide during tracking → Slewing False (correct; PulseGuide is excluded). A long
	// pulse (2000 ms) ensures the correction is still active while Slewing is observed.
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)
	c.putOK(t, "pulseguide", url.Values{"Direction": {"0"}, "Duration": {"2000"}}, nil)
	if !mustBool(t, c, "ispulseguiding") {
		t.Error("the guide pulse should be active while Slewing is observed")
	}
	if mustBool(t, c, "slewing") {
		t.Error("Slewing must be False during an active PulseGuide")
	}
}

func TestMoveAxisConstantSpeed(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	move(t, c, 0, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)

	move(t, c, 0, 0.0)
	requireManualStopped(t, c)
}

// TestMoveAxisReverse verifies the manual correction reverses direction when the rate sign
// flips: MoveAxis(DEC, +1) and MoveAxis(DEC, -1) drift the celestial DEC in opposite
// directions. The absolute direction is profile/pier-side dependent, so the assertion is
// on the sign reversal (the DIR wiring responds to the rate sign), not the absolute sign.
func TestMoveAxisReverse(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)

	dec0 := mustFloat(t, c, "declination")
	move(t, c, 1, 1.0)
	decPos := waitDrift(t, c, "declination", dec0, 0.1, false, moveAxisObserve)
	move(t, c, 1, 0.0)
	waitStable(t, c, "declination", 0.1, false)
	decRest := mustFloat(t, c, "declination")

	move(t, c, 1, -1.0)
	decNeg := waitDrift(t, c, "declination", decRest, 0.1, false, moveAxisObserve)
	move(t, c, 1, 0.0)
	waitStable(t, c, "declination", 0.1, false)

	dPos := decPos - dec0
	dNeg := decNeg - decRest
	if dPos == 0 || dNeg == 0 {
		t.Fatalf("no measurable DEC displacement: +1.0 deg/s → %+.4f°, -1.0 deg/s → %+.4f°", dPos, dNeg)
	}
	if (dPos > 0) == (dNeg > 0) {
		t.Errorf("MoveAxis reversal failed: +1.0 and -1.0 moved DEC the same direction (%+.4f, %+.4f)", dPos, dNeg)
	}
}

// TestMoveTwoAxesStopOne verifies per-axis manual corrections are independent from REST:
// stopping RA lets DEC continue, and stopping DEC then settles both (RA to sidereal, DEC to
// stable).
func TestMoveTwoAxesStopOne(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")
	move(t, c, 0, 1.0)
	move(t, c, 1, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)
	waitDrift(t, c, "declination", dec0, 0.1, false, moveAxisObserve)

	// Stop RA only: RA returns to sidereal while DEC keeps drifting.
	move(t, c, 0, 0.0)
	requireManualStopped(t, c)
	dec1 := mustFloat(t, c, "declination")
	waitDrift(t, c, "declination", dec1, 0.1, false, moveAxisObserve)

	// Stop DEC: DEC stabilises, RA stays at the sidereal rate.
	move(t, c, 1, 0.0)
	waitStable(t, c, "declination", 0.1, false)
	requireManualStopped(t, c)
}

func TestReleaseAxisRepeatedly(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	move(t, c, 0, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)
	for i := 0; i < 3; i++ {
		move(t, c, 0, 0.0)
	}
	requireManualStopped(t, c)
}

func TestChangeRateWithoutRelease(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	move(t, c, 0, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)

	// Raise the speed within the continuous range (±move_max); the setpoint is
	// replaced, not queued (FUNC-004). The correction keeps drifting.
	move(t, c, 0, 1.5)
	ra1 := mustFloat(t, c, "rightascension")
	waitDrift(t, c, "rightascension", ra1, 0.01, true, moveAxisObserve)

	move(t, c, 0, 0.0)
	requireManualStopped(t, c)
}

// TestMoveAxisRejectsOutOfRangeRate verifies the continuous rate limit: a setpoint
// beyond the advertised MoveAxis maximum (the effective High velocity) is rejected
// as Alpaca InvalidValue (1025), never silently clamped, and does not disturb the
// state.
func TestMoveAxisRejectsOutOfRangeRate(t *testing.T) {
	c := newTestClient(t)
	max := moveAxisMax(t, c)
	for _, rate := range []float64{max + 1.0, -(max + 1.0), max * 2.0} {
		t.Run(fs(rate), func(t *testing.T) {
			r, err := c.put("moveaxis", url.Values{"Axis": {"0"}, "Rate": {fs(rate)}}, nil)
			if err != nil {
				t.Fatalf("moveaxis Rate=%v: %v", rate, err)
			}
			if r.ErrorNumber != 1025 {
				t.Errorf("moveaxis Rate=%v = ErrorNumber %d, want InvalidValue (1025)", rate, r.ErrorNumber)
			}
		})
	}
}

// TestMoveAxisRejectsOutOfRangeDuringSession verifies a rejected setpoint does
// not cancel the accepted movement already in progress on that axis.
func TestMoveAxisRejectsOutOfRangeDuringSession(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)
	max := moveAxisMax(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	move(t, c, 0, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)

	r, err := c.put("moveaxis", url.Values{"Axis": {"0"}, "Rate": {fs(max + 1.0)}}, nil)
	if err != nil {
		t.Fatalf("moveaxis Rate=%v: %v", max+1.0, err)
	}
	if r.ErrorNumber != 1025 {
		t.Errorf("moveaxis Rate=%v = ErrorNumber %d, want InvalidValue (1025)", max+1.0, r.ErrorNumber)
	}
	// The accepted 1.0 deg/s correction is unaffected by the rejected update.
	ra1 := mustFloat(t, c, "rightascension")
	waitDrift(t, c, "rightascension", ra1, 0.01, true, moveAxisObserve)
	move(t, c, 0, 0.0)
	requireManualStopped(t, c)
}

// TestAxisRatesAdvertiseMoveAxisMax verifies the AxisRates magnitude bound is
// exactly [0, effective High] for both axes, from the firmware-reported capability
// rather than the preset ladder (E163). The advertised Maximum is confirmed as the
// real admission ceiling by an independent MoveAxis rejection just beyond it.
func TestAxisRatesAdvertiseMoveAxisMax(t *testing.T) {
	c := newTestClient(t)
	max := moveAxisMax(t, c)
	for _, axis := range []int{0, 1} {
		r, err := c.get("axisrates", url.Values{"Axis": {uitoa(uint32(axis))}})
		if err != nil {
			t.Fatalf("axisrates(Axis=%d): %v", axis, err)
		}
		if r.ErrorNumber != 0 {
			t.Fatalf("axisrates(Axis=%d) err=%d", axis, r.ErrorNumber)
		}
		rates, ok := r.Value.([]any)
		if !ok || len(rates) != 1 {
			t.Fatalf("axisrates(Axis=%d) = %v, want one range", axis, r.Value)
		}
		rng, ok := rates[0].(map[string]any)
		if !ok {
			t.Fatalf("axisrates(Axis=%d) entry is not an object: %v", axis, rates[0])
		}
		minimum, okMin := rng["Minimum"].(float64)
		if !okMin {
			t.Fatalf("axisrates(Axis=%d) Minimum is not numeric: %v", axis, rng["Minimum"])
		}
		maximum, okMax := rng["Maximum"].(float64)
		if !okMax {
			t.Fatalf("axisrates(Axis=%d) Maximum is not numeric: %v", axis, rng["Maximum"])
		}
		if minimum != 0 {
			t.Errorf("axisrates(Axis=%d) Minimum = %v, want 0", axis, minimum)
		}
		if maximum != max {
			t.Errorf("axisrates(Axis=%d) Maximum = %v, want %v (effective High velocity)", axis, maximum, max)
		}
	}
	// Independent confirmation: MoveAxis admission rejects a rate just beyond the
	// advertised Maximum, so the value is the genuine ceiling, not a fabricated
	// constant.
	r, err := c.put("moveaxis", url.Values{"Axis": {"0"}, "Rate": {fs(max + 1.0)}}, nil)
	if err != nil {
		t.Fatalf("moveaxis Rate=%v: %v", max+1.0, err)
	}
	if r.ErrorNumber != 1025 {
		t.Errorf("moveaxis Rate=%v = ErrorNumber %d, want InvalidValue (1025)", max+1.0, r.ErrorNumber)
	}
}

// TestMoveAxisLimit is firmware-owned: the continuous correction at/near the axis limit is
// covered by the firmware host suite (test/host/test_move_axis_limit.py); the mechanical
// axis limit and position are not exposed through the Alpaca bridge.
func TestMoveAxisLimit(t *testing.T) {
	t.Skip("firmware-owned (test/host/test_move_axis_limit.py); axis limit and position not exposed via Alpaca")
}

// TestMoveAxisDuringMaintainedTracking verifies a manual RA correction is admitted
// while maintained tracking is active, produces observable celestial-RA drift through
// the public Alpaca interface, and that cancelling it restores a stable tracked RA
// while preserving the base. Under maintained sidereal tracking the celestial RA/DEC
// are approximately constant (the base compensates Earth rotation), so the post-cancel
// RA is genuinely ~constant here — unlike REST, where it returns to the sidereal rate.
func TestMoveAxisDuringMaintainedTracking(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	ra0 := mustFloat(t, c, "rightascension")

	move(t, c, 0, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)

	if !mustBool(t, c, "tracking") {
		t.Error("MoveAxis during tracking lost the maintained base")
	}

	// Cancel: the celestial RA returns to ~constant (the base maintains), over an
	// observation window (not a single sample), at a new value.
	move(t, c, 0, 0.0)
	waitStable(t, c, "rightascension", 0.01, true)
	if !mustBool(t, c, "tracking") {
		t.Error("cancelling the manual correction lost the maintained base")
	}
}

// TestMoveTwoAxesDuringMaintainedTracking verifies simultaneous manual corrections on
// both axes produce observable celestial drift, that cancelling RA lets DEC continue
// while RA stabilises, and that cancelling DEC stabilises both — with maintained
// tracking preserved throughout.
func TestMoveTwoAxesDuringMaintainedTracking(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")

	move(t, c, 0, 1.0)
	move(t, c, 1, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)
	waitDrift(t, c, "declination", dec0, 0.1, false, moveAxisObserve)

	if !mustBool(t, c, "tracking") {
		t.Error("two-axis MoveAxis during tracking lost the maintained base")
	}

	// Cancel RA only: RA stabilises over a window, DEC continues to drift.
	move(t, c, 0, 0.0)
	waitStable(t, c, "rightascension", 0.01, true)
	dec1 := mustFloat(t, c, "declination")
	waitDrift(t, c, "declination", dec1, 0.1, false, 5*time.Second)
	if !mustBool(t, c, "tracking") {
		t.Error("cancelling RA lost the maintained base")
	}

	// Cancel DEC: both stabilise over an observation window.
	move(t, c, 1, 0.0)
	waitStable(t, c, "rightascension", 0.01, true)
	waitStable(t, c, "declination", 0.1, false)
	if !mustBool(t, c, "tracking") {
		t.Error("cancelling DEC lost the maintained base")
	}
}
