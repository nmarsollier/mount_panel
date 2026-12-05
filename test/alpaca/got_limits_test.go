//go:build integration

// GOT-limits — behavior at and beyond the axis limits (via goto rejection).
package alpaca

import (
	"net/url"
	"testing"
)

func TestGotoBeyondDecLimitRejected(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	gotoArrival(t, c, 6.0, -60.0)

	// DEC = +80° → dec_axis = ±170°, both outside ±150°.
	r, err := c.put("slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"80.0"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.ErrorNumber != 1025 {
		t.Errorf("goto to DEC=80° = ErrorNumber %d, want InvalidValue (1025)", r.ErrorNumber)
	}
	if mustBool(t, c, "slewing") {
		t.Error("rejected goto left slewing active")
	}
}

func TestGotoReturnsToValidAfterRejection(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	gotoArrival(t, c, 6.0, -60.0)

	r, err := c.put("slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"80.0"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.ErrorNumber == 0 {
		t.Fatal("out-of-limit goto should fail")
	}

	gotoArrival(t, c, 6.0, -55.0)
	if mustBool(t, c, "slewing") {
		t.Error("slewing not false")
	}
}

// TestGotoToExactDecLimit exercises a goto exactly at the +DEC mechanical limit.
// That limit is profile-specific (German ±150° vs BFT fork −135..+50°) and the
// Alpaca bridge does not expose it, so the exact-boundary case cannot be
// expressed here. It is covered profile-aware by the firmware CDC suite
// (test_got_limits.py::test_goto_to_exact_dec_limit).
func TestGotoToExactDecLimit(t *testing.T) {
	t.Skip("exact DEC-limit boundary is profile-specific; covered by the firmware CDC suite (test_got_limits.py)")
}
