//go:build integration

// SESSION — long mixed sessions and interior-limit behaviour.
package alpaca

import (
	"net/url"
	"testing"
)

func TestTrackingStopsAtTestLimit(t *testing.T) {
	// MOUNT v4 retains CONFIG_LIMITS (id 4) for runtime operational-limit changes, but the
	// Alpaca bridge exposes no limit-configuration endpoint. The limit-termination behaviour
	// is firmware-owned (test_trk.py::test_tracking_terminates_at_limit, active, opt-in
	// --allow-limit-modification); the static-limit goto rejection is covered by
	// got_limits_test.go.
	t.Skip("CONFIG_LIMITS not exposed via the Alpaca bridge; limit termination firmware-owned (test_trk.py, --allow-limit-modification); static limit covered by got_limits_test.go")
}

func TestProlongedMixedSession(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	other := newClient()

	// Establish a reachable observation position away from the celestial pole
	// before tracking and guiding. At HOME a fork sits on the pole (dec_axis =
	// 0°), where a DEC PulseGuide is rejected as out_of_range (E232).
	gotoArrival(t, c, 6.0, -60.0)

	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	// A guide pulse while tracking. Alpaca guide rates are deg/s, not sidereal
	// multipliers, so a small correction is ~0.001 deg/s.
	c.putOK(t, "guideratedeclination", url.Values{"GuideRateDeclination": {"0.001"}}, nil)
	c.putOK(t, "pulseguide", url.Values{"Direction": {"0"}, "Duration": {"300"}}, nil)

	// a small goto preserves tracking
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitNotSlewing(t, c)
	if !mustBool(t, c, "tracking") {
		t.Error("tracking lost after goto")
	}

	// a second client observes without disturbing anything
	if mustBool(t, other, "slewing") {
		t.Error("second client sees unexpected slewing")
	}
	if !mustBool(t, other, "tracking") {
		t.Error("second client does not see tracking")
	}

	// cancel and park cleanly
	c.putOK(t, "abortslew", nil, nil)
	c.putOK(t, "park", nil, nil)
	if !mustBool(t, c, "atpark") {
		t.Error("atpark not true after park")
	}
	c.putOK(t, "unpark", nil, nil)
	if mustBool(t, c, "atpark") {
		t.Error("atpark not false after unpark")
	}

	// return to a known state so later tests start from home
	findHome(t, c)
}
