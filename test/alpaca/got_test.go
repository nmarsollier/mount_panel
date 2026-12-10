//go:build integration

// GOT — Pointing at real objects (slew / goto).
package alpaca

import (
	"net/url"
	"testing"
)

func TestGotoFromRest(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	ra, dec := 6.0, -60.0
	final := gotoArrival(t, c, ra, dec)
	assertAngularClose(t, final.ra, final.dec, ra, dec, reportedPosDeg, "slew from rest")
}

func TestTargetAndSlewToTarget(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	ra, dec := 8.0, -45.0
	c.putOK(t, "targetrightascension", url.Values{"TargetRightAscension": {fs(ra)}}, nil)
	c.putOK(t, "targetdeclination", url.Values{"TargetDeclination": {fs(dec)}}, nil)
	if mustFloat(t, c, "targetrightascension") != ra {
		t.Error("targetrightascension does not match")
	}
	if mustFloat(t, c, "targetdeclination") != dec {
		t.Error("targetdeclination does not match")
	}

	c.putOK(t, "slewtotargetasync", nil, nil)
	final := waitNotSlewing(t, c)
	assertAngularClose(t, final.ra, final.dec, ra, dec, reportedPosDeg, "apuntado a objetivo")
}

func TestGotoToCurrentPosition(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	ra := mustFloat(t, c, "rightascension")
	dec := mustFloat(t, c, "declination")
	gotoArrival(t, c, ra, dec)
	if mustBool(t, c, "slewing") {
		t.Error("slewing not false")
	}
}

func TestGotoImpossible(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	r, err := c.put("slewtocoordinatesasync",
		url.Values{"RightAscension": {"25.0"}, "Declination": {"0.0"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.ErrorNumber == 0 {
		t.Error("GOTO with RA=25 accepted")
	}
	if mustBool(t, c, "slewing") {
		t.Error("the rejected GOTO started slewing")
	}
}

func TestGotoDuringGoto(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)

	// A second GOTO while the first is in flight is rejected as BUSY (PROTO01 §8),
	// mapped to Alpaca InvalidOperation, and is never deferred.
	r, err := c.put("slewtocoordinatesasync",
		url.Values{"RightAscension": {"8.0"}, "Declination": {"-45.0"}}, nil)
	if err != nil {
		t.Fatalf("second goto: %v", err)
	}
	if r.ErrorNumber != 1035 {
		t.Errorf("goto during goto = ErrorNumber %d, want InvalidOperation (1035)", r.ErrorNumber)
	}

	// The original GOTO still completes at its destination.
	final := waitNotSlewing(t, c)
	if final.slewing {
		t.Error("final slewing not false")
	}
	assertAngularClose(t, final.ra, final.dec, 6.0, -60.0, reportedPosDeg, "original goto arrival")
}

// TestGotoDuringManualMovement verifies a GOTO issued while a manual correction is
// active is admitted (the firmware safely terminates the manual component) and the
// maintained base is preserved.
//
// Known limitation: this test does not establish that the manual component is still
// active at the exact instant the GOTO is admitted — the manual authorization has a
// 250 ms firmware lifetime (kept alive by the gateway's ~100 ms renewal), so it may
// legitimately have expired between the drift observation and GOTO admission. The
// meaningful coverage is the maintained-tracking-preserved assertion, which holds
// regardless of the correction's exact liveness at admission.
func TestGotoDuringManualMovement(t *testing.T) {
	c := newTestClient(t)
	moveObserveStart(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	// Start a manual RA correction and confirm it is moving (celestial drift).
	ra0 := mustFloat(t, c, "rightascension")
	move(t, c, 0, 1.0)
	waitDrift(t, c, "rightascension", ra0, 0.01, true, moveAxisObserve)

	// GOTO while the manual correction is (or was just) active.
	final := gotoArrival(t, c, 7.0, -55.0)
	assertAngularClose(t, final.ra, final.dec, 7.0, -55.0, reportedPosDeg, "goto during manual movement")

	// Maintained tracking is preserved across the SLEW_AND_TRACK.
	if !mustBool(t, c, "tracking") {
		t.Error("maintained tracking lost by goto during manual movement")
	}
}
