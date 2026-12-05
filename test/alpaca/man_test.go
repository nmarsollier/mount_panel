//go:build integration

// MAN — Manual centering and movement (MoveAxis).
package alpaca

import (
	"net/url"
	"testing"
	"time"
)

func move(t *testing.T, c *Client, axis int, rate float64) {
	t.Helper()
	c.putOK(t, "moveaxis", url.Values{"Axis": {uitoa(uint32(axis))}, "Rate": {fs(rate)}}, nil)
}

func TestMoveAxisConstantSpeed(t *testing.T) {
	c := newTestClient(t)
	move(t, c, 0, 1.0)
	waitSlewing(t, c)
	move(t, c, 0, 0.0)
	waitNotSlewing(t, c)
	if mustBool(t, c, "slewing") {
		t.Error("slewing not false after stopping")
	}
}

func TestMoveAxisReverse(t *testing.T) {
	t.Skip("requires reading the physical axis position (ra_deg); not observable via Alpaca")
}

func TestMoveTwoAxesStopOne(t *testing.T) {
	t.Skip("requires reading the physical axis position (dec_deg); not observable via Alpaca")
}

func TestReleaseAxisRepeatedly(t *testing.T) {
	c := newTestClient(t)
	move(t, c, 0, 1.0)
	waitSlewing(t, c)
	for i := 0; i < 3; i++ {
		move(t, c, 0, 0.0)
	}
	if mustBool(t, c, "slewing") {
		t.Error("slewing not false after releasing repeatedly")
	}
}

func TestChangeRateWithoutRelease(t *testing.T) {
	c := newTestClient(t)
	move(t, c, 0, 1.0)
	waitSlewing(t, c)
	// Raise the speed within the continuous range (±move_max); the setpoint is
	// replaced, not queued (FUNC-004).
	move(t, c, 0, 1.5)
	time.Sleep(300 * time.Millisecond)
	if !mustBool(t, c, "slewing") {
		t.Error("slewing not true after raising the speed")
	}
	move(t, c, 0, 0.0)
	waitNotSlewing(t, c)
}

// TestMoveAxisRejectsOutOfRangeRate verifies the continuous rate limit: a
// setpoint outside ±move_max (2.0 deg/s, PROTO01 §5.9) is rejected as Alpaca
// InvalidValue (1025), never silently clamped, and does not disturb the state.
func TestMoveAxisRejectsOutOfRangeRate(t *testing.T) {
	for _, rate := range []float64{2.01, -2.01, 3.0} {
		t.Run(fs(rate), func(t *testing.T) {
			c := newTestClient(t)
			r, err := c.put("moveaxis", url.Values{"Axis": {"0"}, "Rate": {fs(rate)}}, nil)
			if err != nil {
				t.Fatalf("moveaxis Rate=%v: %v", rate, err)
			}
			if r.ErrorNumber != 1025 {
				t.Errorf("moveaxis Rate=%v = ErrorNumber %d, want InvalidValue (1025)", rate, r.ErrorNumber)
			}
			if mustBool(t, c, "slewing") {
				t.Error("the rejected rate started slewing")
			}
		})
	}
}

// TestMoveAxisRejectsOutOfRangeDuringSession verifies a rejected setpoint does
// not cancel the accepted movement already in progress on that axis.
func TestMoveAxisRejectsOutOfRangeDuringSession(t *testing.T) {
	c := newTestClient(t)
	move(t, c, 0, 1.0)
	waitSlewing(t, c)

	r, err := c.put("moveaxis", url.Values{"Axis": {"0"}, "Rate": {"3.0"}}, nil)
	if err != nil {
		t.Fatalf("moveaxis Rate=3.0: %v", err)
	}
	if r.ErrorNumber != 1025 {
		t.Errorf("moveaxis Rate=3.0 = ErrorNumber %d, want InvalidValue (1025)", r.ErrorNumber)
	}
	// The accepted 1.0 deg/s session is unaffected by the rejected update.
	if !mustBool(t, c, "slewing") {
		t.Error("the rejected setpoint cancelled the accepted movement")
	}
	move(t, c, 0, 0.0)
	waitNotSlewing(t, c)
}

// TestAxisRatesAdvertiseMoveAxisMax verifies the AxisRates magnitude bound is
// exactly [0, move_max] = [0, 2.0] for both axes, from the continuous MoveAxis
// limit rather than the preset ladder (E163).
func TestAxisRatesAdvertiseMoveAxisMax(t *testing.T) {
	c := newTestClient(t)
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
		if maximum != 2.0 {
			t.Errorf("axisrates(Axis=%d) Maximum = %v, want 2.0 (move_max)", axis, maximum)
		}
	}
}

func TestMoveAxisLimit(t *testing.T) {
	t.Skip("requires reading the physical axis position and limits; not observable via Alpaca")
}
