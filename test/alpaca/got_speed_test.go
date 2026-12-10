//go:build integration

// GOT-speed — goto duration scales with the requested speed (firmware ramp).
//
// The speed ladder and its ramp model are firmware-owned (test/host/test_slew_duration.py
// plus the firmware CDC slew-duration coverage). Alpaca has no per-GOTO speed parameter —
// the firmware selects the speed from the distance — and the raw axis distance is not
// exposed, so these two cases cannot be expressed over Alpaca. Their celestial-arrival
// portion is covered by got_test.go/got_seq_test.go.
package alpaca

import "testing"

func TestGotoSpeedDuration(t *testing.T) {
	t.Skip("firmware-owned speed ladder + ramp (test/host/test_slew_duration.py); no Alpaca per-GOTO speed")
}

func TestSmallGotoTime(t *testing.T) {
	t.Skip("firmware-owned ramp model (test/host/test_slew_duration.py); raw axis distance not exposed via Alpaca")
}
