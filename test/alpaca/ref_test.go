//go:build integration

// REF — Reference, home and position recovery.
package alpaca

import (
	"net/url"
	"testing"
)

func TestHomeParkCelestialDistinct(t *testing.T) {
	c := newTestClient(t)
	// freshly started: AtHome/AtPark are booleans reflecting the real state
	if _, err := c.boolValue("athome", nil); err != nil {
		t.Errorf("athome: %v", err)
	}
	if _, err := c.boolValue("atpark", nil); err != nil {
		t.Errorf("atpark: %v", err)
	}
}

func TestFindHomeFromPosition(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitNotSlewing(t, c)

	findHome(t, c)
}

func TestFindHomeWhenAlreadyHome(t *testing.T) {
	c := newTestClient(t)
	findHome(t, c)
}

func TestFindHomeFromVariousPositions(t *testing.T) {
	for _, pos := range [][2]float64{{6.0, -60.0}, {8.0, -45.0}, {10.0, -70.0}} {
		t.Run(fs(pos[0])+"h/"+fs(pos[1]), func(t *testing.T) {
			c := newTestClient(t)
			setupSiteTime(t, c)
			c.putOK(t, "slewtocoordinatesasync",
				url.Values{"RightAscension": {fs(pos[0])}, "Declination": {fs(pos[1])}}, nil)
			waitNotSlewing(t, c)

			findHome(t, c)
		})
	}
}

func TestFindHomeInTracking(t *testing.T) {
	for _, rate := range []int{0, 1, 2} {
		t.Run(uitoa(uint32(rate)), func(t *testing.T) {
			c := newTestClient(t)
			c.putOK(t, "utcdate", url.Values{"UTCDate": {setupUTC}}, nil)
			c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
			c.putOK(t, "trackingrate", url.Values{"TrackingRate": {uitoa(uint32(rate))}}, nil)
			waitTracking(t, c, true)

			findHome(t, c)
			if mustBool(t, c, "tracking") {
				t.Error("home should not resume tracking")
			}
		})
	}
}

func TestFindHomeMidGoto(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)

	// FindHome issues SLEW_TO(0,0); finite positioning is rejected during an active
	// finite positioning operation (SLEWING) per the v4 admission contract, and the
	// rejection leaves the original operation undisturbed.
	r, err := c.put("findhome", nil, nil)
	if err != nil {
		t.Fatalf("findhome during goto: %v", err)
	}
	if r.ErrorNumber != 1035 {
		t.Errorf("findhome during goto = ErrorNumber %d, want InvalidOperation (1035)", r.ErrorNumber)
	}
	if !mustBool(t, c, "slewing") {
		t.Error("the original goto was disturbed by the rejected findhome")
	}

	// AbortSlew terminates the original GOTO, then FindHome succeeds.
	c.putOK(t, "abortslew", nil, nil)
	waitNotSlewing(t, c)
	findHome(t, c)

	// HOME does not restore tracking.
	if mustBool(t, c, "tracking") {
		t.Error("home should not resume tracking")
	}
}
