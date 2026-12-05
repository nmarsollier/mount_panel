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
	c.putOK(t, "findhome", nil, nil)
	waitNotSlewing(t, c)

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
