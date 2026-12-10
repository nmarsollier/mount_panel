//go:build integration

// LIMITS — runtime-changed operational limits are enforced and reset cleanly.
//
// MOUNT v4 retains CONFIG_LIMITS (id 4) on the serial protocol: the operational limits are
// runtime-overridable (persisted, `motors_set_limits`), and CONFIG_GET reports them with the
// config revision. The gateway does not expose a limit-configuration endpoint through Alpaca,
// so the runtime-limit-change scenario cannot be expressed here — that is a bridge-interface
// absence, not a removal of runtime limit configuration. The runtime-limit behaviour
// is firmware-owned (test_trk.py::test_tracking_terminates_at_limit, active, opt-in
// --allow-limit-modification); the static-limit enforcement is covered by got_limits_test.go
// (goto rejection beyond the axis limits) and, profile-aware, by the geometry unit tests.
package alpaca

import "testing"

func TestChangedDecLimitRespected(t *testing.T) {
	t.Skip("CONFIG_LIMITS (v3, id 4) is not exposed via the Alpaca bridge; runtime-limit change is firmware-owned (test_trk.py, --allow-limit-modification); static limit covered by got_limits_test.go + geometry unit tests")
}
