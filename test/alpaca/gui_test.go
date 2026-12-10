//go:build integration

// GUI — Autoguiding and fine corrections (PulseGuide).
//
// PULSE_GUIDE is admitted only while a maintained tracking session is active (D28), so
// the valid-pulse cases establish tracking first; the parked and no-tracking cases assert
// rejection. Celestial direction and guide-rate configuration are gateway-owned (D34); the
// firmware executes the derived signed velocity.
package alpaca

import (
	"net/url"
	"testing"
	"time"
)

// guideStart establishes the tracking session PULSE_GUIDE requires (D28), with a
// configured site so the direction computation has a valid context.
func guideStart(t *testing.T, c *Client) {
	t.Helper()
	setupSiteTime(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)
}

func TestPulseGuideDirections(t *testing.T) {
	for _, dir := range []int{0, 1, 2, 3} {
		t.Run(string(rune('0'+dir)), func(t *testing.T) {
			c := newTestClient(t)
			guideStart(t, c)
			c.putOK(t, "pulseguide", url.Values{"Direction": {uitoa(uint32(dir))}, "Duration": {"100"}}, nil)
			if !mustBool(t, c, "tracking") {
				t.Error("PulseGuide ended the tracking session")
			}
		})
	}
}

func TestPulseDurationControlsCorrection(t *testing.T) {
	c := newTestClient(t)
	guideStart(t, c)
	c.putOK(t, "pulseguide", url.Values{"Direction": {"0"}, "Duration": {"300"}}, nil)
	time.Sleep(500 * time.Millisecond)
	if mustBool(t, c, "ispulseguiding") {
		t.Error("ispulseguiding still true after the pulse")
	}
	if !mustBool(t, c, "tracking") {
		t.Error("the timed correction ended the tracking session")
	}
}

func TestSetGuideRates(t *testing.T) {
	c := newTestClient(t)
	c.putOK(t, "guideraterightascension", url.Values{"GuideRateRightAscension": {"0.001"}}, nil)
	c.putOK(t, "guideratedeclination", url.Values{"GuideRateDeclination": {"0.001"}}, nil)
	if mustFloat(t, c, "guideraterightascension") <= 0 {
		t.Error("guideraterightascension no > 0")
	}
	if mustFloat(t, c, "guideratedeclination") <= 0 {
		t.Error("guideratedeclination no > 0")
	}
}

func TestGuideRAAndDec(t *testing.T) {
	c := newTestClient(t)
	guideStart(t, c)
	c.putOK(t, "pulseguide", url.Values{"Direction": {"0"}, "Duration": {"200"}}, nil)
	c.putOK(t, "pulseguide", url.Values{"Direction": {"2"}, "Duration": {"200"}}, nil)
	if !mustBool(t, c, "tracking") {
		t.Error("simultaneous corrections ended the tracking session")
	}
}

func TestGuideWhenParked(t *testing.T) {
	c := newTestClient(t)
	c.putOK(t, "park", nil, nil)
	r, err := c.put("pulseguide", url.Values{"Direction": {"0"}, "Duration": {"100"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.ErrorNumber == 0 {
		t.Error("PulseGuide while parked was accepted")
	}
	c.putOK(t, "unpark", nil, nil)
}

// TestGuideWithoutTrackingRejected verifies PULSE_GUIDE requires an active maintained
// tracking session (D28): from REST it is rejected, not silently admitted.
func TestGuideWithoutTrackingRejected(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	r, err := c.put("pulseguide", url.Values{"Direction": {"0"}, "Duration": {"100"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.ErrorNumber == 0 {
		t.Error("PulseGuide without tracking was accepted")
	}
}
