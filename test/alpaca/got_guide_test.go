//go:build integration

// GOT-guide — a PulseGuide issued mid-goto must not corrupt the slew.
package alpaca

import (
	"net/url"
	"testing"
)

func TestPulseGuideDuringGoto(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	// home first so the following goto is always a large, in-flight move
	findHome(t, c)

	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)

	// PulseGuide is rejected outside READY/TRACKING (NOT_READY → InvalidOperation).
	r, err := c.put("pulseguide", url.Values{"Direction": {"0"}, "Duration": {"200"}}, nil)
	if err != nil {
		t.Fatalf("pulseguide during goto: %v", err)
	}
	if r.ErrorNumber != 1035 {
		t.Errorf("pulseguide during goto = ErrorNumber %d, want InvalidOperation (1035)", r.ErrorNumber)
	}

	// The goto still completes at its destination, unaffected by the rejection.
	final := waitNotSlewing(t, c)
	if final.slewing {
		t.Error("the goto did not finish after the pulse guide")
	}
	assertAngularClose(t, final.ra, final.dec, 6.0, -60.0, reportedPosDeg, "goto arrival")
	if mustBool(t, c, "ispulseguiding") {
		t.Error("left pulse-guiding active")
	}
}

// TestGotoDuringGuiding verifies a GOTO issued while a timed correction is active on
// a maintained base is admitted (SLEW_AND_TRACK) and preserves the maintained base.
func TestGotoDuringGuiding(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	// Start a long guide pulse and confirm it is active.
	c.putOK(t, "pulseguide", url.Values{"Direction": {"0"}, "Duration": {"2000"}}, nil)
	if !mustBool(t, c, "ispulseguiding") {
		t.Fatal("guide pulse not active before the goto")
	}

	// GOTO while the pulse is active.
	final := gotoArrival(t, c, 6.0, -60.0)
	assertAngularClose(t, final.ra, final.dec, 6.0, -60.0, reportedPosDeg, "goto during guiding")

	// Maintained tracking is preserved across the goto.
	if !mustBool(t, c, "tracking") {
		t.Error("maintained tracking lost by goto during guiding")
	}
}
