//go:build integration

// TRK — Tracking during observation and exposure.
package alpaca

import (
	"math"
	"net/url"
	"testing"
	"time"
)

func raWrapDiff(a, b float64) float64 {
	d := math.Abs(a - b)
	return math.Min(d, 24.0-d)
}

func TestDisableTracking(t *testing.T) {
	c := newTestClient(t)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)
	c.putOK(t, "tracking", url.Values{"Tracking": {"false"}}, nil)
	waitTracking(t, c, false)
	if mustBool(t, c, "tracking") {
		t.Error("tracking not false")
	}
}

func TestReactivateTracking(t *testing.T) {
	c := newTestClient(t)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)
	c.putOK(t, "tracking", url.Values{"Tracking": {"false"}}, nil)
	waitTracking(t, c, false)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)
	if !mustBool(t, c, "tracking") {
		t.Error("tracking not true")
	}
}

func TestChangeTrackingRate(t *testing.T) {
	for _, rate := range []int{0, 1, 2} {
		t.Run(uitoa(uint32(rate)), func(t *testing.T) {
			c := newTestClient(t)
			c.putOK(t, "trackingrate", url.Values{"TrackingRate": {uitoa(uint32(rate))}}, nil)
			if mustInt(t, c, "trackingrate") != rate {
				t.Error("trackingrate does not match")
			}
		})
	}
}

func TestTrackingOrderIdempotent(t *testing.T) {
	c := newTestClient(t)
	for i := 0; i < 5; i++ {
		c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
		waitTracking(t, c, true)
	}
	c.putOK(t, "tracking", url.Values{"Tracking": {"false"}}, nil)
	waitTracking(t, c, false)
}

func TestTrackingKeepsRAStable(t *testing.T) {
	c := newTestClient(t)

	c.putOK(t, "tracking", url.Values{"Tracking": {"false"}}, nil)
	waitTracking(t, c, false)
	ra0 := mustFloat(t, c, "rightascension")
	time.Sleep(3 * time.Second)
	ra1 := mustFloat(t, c, "rightascension")
	driftOff := raWrapDiff(ra0, ra1)

	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)
	ra2 := mustFloat(t, c, "rightascension")
	time.Sleep(3 * time.Second)
	ra3 := mustFloat(t, c, "rightascension")
	driftOn := raWrapDiff(ra2, ra3)

	if driftOff <= 0.0003 {
		t.Errorf("baseline drift too small to measure: %f h", driftOff)
	}
	if driftOn >= driftOff*0.25 {
		t.Errorf("tracking no mantuvo RA: off=%f h on=%f h", driftOff, driftOn)
	}
}

func TestTrackingProlongedWithQueries(t *testing.T) {
	c := newTestClient(t)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)
	for i := 0; i < 10; i++ {
		if !mustBool(t, c, "tracking") {
			t.Fatal("tracking not true")
		}
		if mustBool(t, c, "slewing") {
			t.Fatal("unexpected slewing during tracking")
		}
		time.Sleep(500 * time.Millisecond)
	}
	c.putOK(t, "tracking", url.Values{"Tracking": {"false"}}, nil)
}

func TestTrackingRateCoherence(t *testing.T) {
	// Gateway-owned rate conversion (sidereal/lunar/solar → admitted velocity) is
	// covered by the unit test internal/mount/tracking_guide_test.go::TestTrackingRates;
	// the mechanical executed-displacement proof is firmware-owned (test_trk.py::
	// test_tracking_executed_displacement, active). The raw axis position Alpaca would
	// need for the celestial↔mechanical coherence is not exposed.
	t.Skip("gateway rate conversion covered by TestTrackingRates; mechanical coherence is firmware-owned (test_trk.py)")
}

func TestTrackingStopsAtLimit(t *testing.T) {
	// Firmware-owned (test_trk.py::test_tracking_terminates_at_limit, active): the
	// operational limit and mechanical position are not exposed via Alpaca.
	t.Skip("firmware-owned (test_trk.py::test_tracking_terminates_at_limit); axis limit and position not exposed via Alpaca")
}
