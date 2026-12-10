//go:build integration

// STP — Stop and cancellation.
package alpaca

import (
	"net/url"
	"testing"
	"time"
)

func setTime(t *testing.T, c *Client) {
	t.Helper()
	c.putOK(t, "utcdate", url.Values{"UTCDate": {setupUTC}}, nil)
	c.putOK(t, "sitelatitude", url.Values{"SiteLatitude": {"-32.89"}}, nil)
	c.putOK(t, "sitelongitude", url.Values{"SiteLongitude": {"-68.83"}}, nil)
}

func TestAbortSlew(t *testing.T) {
	c := newTestClient(t)
	setTime(t, c)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)
	c.putOK(t, "abortslew", nil, nil)
	waitNotSlewing(t, c)
	if mustBool(t, c, "slewing") {
		t.Error("slewing not false after abortslew")
	}
}

// TestStopAfterRejectedGoto verifies there is no pending-GOTO queue under the
// approved motion contract: a second GOTO during the first is rejected (BUSY →
// InvalidOperation), AbortSlew stops the first, and no deferred movement
// reappears afterwards.
func TestStopAfterRejectedGoto(t *testing.T) {
	c := newTestClient(t)
	setTime(t, c)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)

	r, err := c.put("slewtocoordinatesasync",
		url.Values{"RightAscension": {"7.0"}, "Declination": {"-50.0"}}, nil)
	if err != nil {
		t.Fatalf("second goto: %v", err)
	}
	if r.ErrorNumber != 1035 {
		t.Errorf("goto during goto = ErrorNumber %d, want InvalidOperation (1035)", r.ErrorNumber)
	}

	c.putOK(t, "abortslew", nil, nil)
	waitNotSlewing(t, c)

	// The rejected GOTO must not be deferred and re-executed after the stop.
	time.Sleep(5 * time.Second)
	if mustBool(t, c, "slewing") {
		t.Error("a deferred movement re-appeared after the stop")
	}
}

func TestRepeatStopWhenQuiet(t *testing.T) {
	c := newTestClient(t)
	c.putOK(t, "abortslew", nil, nil)
	for i := 0; i < 3; i++ {
		r, err := c.put("abortslew", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.ErrorNumber != 0 {
			t.Errorf("AbortSlew while quiet returned %d", r.ErrorNumber)
		}
	}
	if mustBool(t, c, "slewing") {
		t.Error("slewing not false")
	}
}

func TestMoveAgainAfterStop(t *testing.T) {
	c := newTestClient(t)
	setTime(t, c)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)
	c.putOK(t, "abortslew", nil, nil)
	waitNotSlewing(t, c)

	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)
	c.putOK(t, "abortslew", nil, nil)
	waitNotSlewing(t, c)
}

func TestGlobalStopRest(t *testing.T) {
	// The full firmware STOP (clears every component and returns to REST) has no Alpaca
	// endpoint — Alpaca's AbortSlew is the narrower slew-only abort. The full-STOP
	// semantics are firmware-owned (test_stp.py, active); the gateway's Stop() is covered
	// by the CDC suite (test/cdc/renewal_test.go::TestStopClearsManual).
	t.Skip("firmware-owned full STOP (test_stp.py); no Alpaca equivalent to the global STOP")
}

func TestGlobalStopClearsTracking(t *testing.T) {
	t.Skip("firmware-owned full STOP (test_stp.py::test_stop_clears_tracking); no Alpaca equivalent")
}

func TestAbortSlewPreservesTracking(t *testing.T) {
	c := newTestClient(t)
	setTime(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	c.putOK(t, "abortslew", nil, nil)
	waitTracking(t, c, true)
	if !mustBool(t, c, "tracking") {
		t.Error("AbortSlew cleared tracking")
	}
}

func TestStopThenPark(t *testing.T) {
	c := newTestClient(t)
	setTime(t, c)
	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	c.putOK(t, "abortslew", nil, nil)
	c.putOK(t, "park", nil, nil)
	if !mustBool(t, c, "atpark") {
		t.Error("atpark not true after stop+park")
	}
	c.putOK(t, "unpark", nil, nil)
}
