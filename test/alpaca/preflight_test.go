//go:build integration

// PREFLIGHT — verify the operational preconditions before any functional test.
package alpaca

import (
	"fmt"
	"os"
	"testing"
)

// TestMain aborts the whole integration run before any test executes when the
// connected German equatorial mount reports an uncertain mechanical reference
// (position_uncertain). The flag surfaces through SideOfPier as pierUnknown: for
// a German mount the firmware always reports east/west when the reference is
// certain, so pierUnknown is only ever produced by the position-uncertainty
// safeguard. A fork reports pierUnknown by definition, so it is not covered here
// and remains a manual prerequisite.
func TestMain(m *testing.M) {
	os.Exit(preflight(m))
}

// preflight runs the reference check and, when it fails, aborts validation with
// a diagnostic instead of running the tests (which would only report the same
// failure as a confusing "side = -1" assertion).
func preflight(m *testing.M) int {
	if checkMountReference() {
		fmt.Fprintln(os.Stderr, "PRECONDITION FAILED: SideOfPier reports pierUnknown on a German equatorial mount, indicating an uncertain mechanical reference (position_uncertain).")
		fmt.Fprintln(os.Stderr, "Establish a known physical HOME reference with SetHome (UI: 'Set home' / limits set_home), then re-run the suite.")
		fmt.Fprintln(os.Stderr, "Note: FindHome returns to home but does NOT clear position uncertainty.")
		return 1
	}
	return m.Run()
}

// checkMountReference infers position_uncertain for a German equatorial mount
// from SideOfPier == pierUnknown (the gateway's SAFE-002 safeguard is the only
// thing that produces pierUnknown there). It is an indirect signal, not a direct
// read of the flag. It returns false when the gateway or mount is unreachable,
// so the individual tests report the connection error rather than this
// precondition.
func checkMountReference() bool {
	c := newClient()
	mode, err := c.intValue("alignmentmode", nil)
	if err != nil || mode != 2 {
		return false // fork, or not reachable
	}
	sop, err := c.intValue("sideofpier", nil)
	if err != nil {
		return false // disconnected: the tests surface it as Not Connected
	}
	return sop == pierUnknown
}
