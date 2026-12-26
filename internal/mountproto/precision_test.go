package mountproto

import "testing"

// TestFixedDecimalRepresentation pins two distinct numeric contracts (PROTO01 §11):
//
//   - Firmware RESPONSE precision: positions, limits, resolutions and acceleration
//     are six-decimal on the wire; velocities — including the Fine/High velocity
//     ceilings and the limited/executed velocities — are nine-decimal. The gateway
//     parses these fixed-precision strings to exact float64 values.
//   - Gateway REQUEST formatting (E203/E212): f64 emits the minimal fixed-point
//     representation (no exponent, no trailing zeros); the firmware accepts fewer
//     decimals than the declared precision.
//
// Expected values below are independent literals, never the encoder's own output.
func TestFixedDecimalRepresentation(t *testing.T) {
	// ── Firmware response parsing ──────────────────────────────────────────
	// CAPS: six-decimal reference offset / limits / resolutions / acceleration;
	// nine-decimal velocity ceilings (a boundary value approaching the decimal
	// limit).
	capsResp := "1,2,0,H300,0,90.000000,-180.000000,180.000000,-180.000000,180.000000," +
		"-100.000000,100.000000,-150.000000,150.000000," +
		"1.600000000,10.010123457,0.337500,2.700000,5.000000\n"
	c, _ := newClient(t, capsResp)
	caps, err := c.Caps()
	if err != nil {
		t.Fatal(err)
	}
	if caps.Caps.RaReferenceOffsetDeg != 90 || caps.Caps.AccelDps2 != 5 {
		t.Fatalf("6-decimal fields: ref_offset=%v accel=%v, want 90/5",
			caps.Caps.RaReferenceOffsetDeg, caps.Caps.AccelDps2)
	}
	if caps.Caps.FineResolutionArcsec != 0.3375 || caps.Caps.HighResolutionArcsec != 2.7 {
		t.Fatalf("6-decimal resolutions: fine=%v high=%v, want 0.3375/2.7",
			caps.Caps.FineResolutionArcsec, caps.Caps.HighResolutionArcsec)
	}
	if caps.Caps.FineVelocityDps != 1.6 {
		t.Fatalf("fine_velocity_dps = %v, want 1.6", caps.Caps.FineVelocityDps)
	}
	if caps.Caps.HighVelocityDps != 10.010123457 {
		t.Fatalf("high_velocity_dps = %v, want 10.010123457 (9-decimal boundary)", caps.Caps.HighVelocityDps)
	}

	// STATE: six-decimal executed position, nine-decimal commanded and
	// limited/executed velocity references.
	stateResp := "2,2,0,0,12.500000,-33.000000,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004178074,0.000000000,1,0,0.004000000,0.000000000,0.003500000,0.000000000,0,0.000000000\n"
	c2, _ := newClient(t, stateResp)
	s, err := c2.State()
	if err != nil {
		t.Fatal(err)
	}
	if s.RaDeg != 12.5 || s.DecDeg != -33 {
		t.Fatalf("6-decimal position = %v/%v, want 12.5/-33", s.RaDeg, s.DecDeg)
	}
	if s.RaVelocityDps != 0.004178074 {
		t.Fatalf("9-decimal velocity = %v, want 0.004178074", s.RaVelocityDps)
	}
	if s.RaLimitedDps != 0.004 || s.RaExecDps != 0.0035 {
		t.Fatalf("9-decimal limited/executed = %v/%v, want 0.004/0.0035", s.RaLimitedDps, s.RaExecDps)
	}

	// CONFIG_GET: six-decimal operational limits (a non-round boundary value).
	cfgResp := "3,2,0,3,-179.999999,100.000000,-150.000000,150.000000\n"
	c3, _ := newClient(t, cfgResp)
	cfg, err := c3.ConfigGet()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RaMin != -179.999999 {
		t.Fatalf("6-decimal ra_min = %v, want -179.999999", cfg.RaMin)
	}

	// ── Gateway request formatting (minimal fixed point) ────────────────────
	for _, tc := range []struct {
		in   float64
		want string
	}{
		{0.004178074, "0.004178074"}, // sidereal rate: no exponent, minimal digits
		{0.010123457, "0.010123457"}, // manual-capability boundary, minimal
		{2.0, "2"},                   // integer-valued float → no trailing ".0"
		{-0.5, "-0.5"},               // negative, minimal
		{90, "90"},
	} {
		got, err := f64(tc.in)
		if err != nil {
			t.Fatalf("f64(%v): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("f64(%v) = %q, want %q (minimal fixed point)", tc.in, got, tc.want)
		}
	}
}
