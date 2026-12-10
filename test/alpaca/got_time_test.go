//go:build integration

// GOT-time — a goto's duration must match the slew ramp model.
//
// The ramp model is a function of the mechanical axis distance, speed and accel — a
// firmware-owned contract validated deterministically by the firmware host suite
// (test/host/test_slew_duration.py) and by the firmware CDC assert_goto_duration helper.
// Alpaca exposes only the celestial arrival, which the active goto tests (got_test.go,
// got_seq_test.go) already cover. There is no non-weakened duration assertion expressible
// over Alpaca, so these two cases stay firmware-owned.
package alpaca

import "testing"

func TestGotoDurationMatchesRamp(t *testing.T) {
	t.Skip("firmware-owned ramp model (test/host/test_slew_duration.py); Alpaca observes celestial arrival only")
}

func TestShortGotoDuration(t *testing.T) {
	t.Skip("firmware-owned ramp model (test/host/test_slew_duration.py); Alpaca observes celestial arrival only")
}
