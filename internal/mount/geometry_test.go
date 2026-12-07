package mount

import (
	"math"
	"testing"
)

// Equivalence tests for the Go geometry port, with independent oracles ported from
// the firmware host suites (test/host/test_fork.py and test_fork_bft.py). They verify
// the Go German and fork conversions against the same independent USNO sidereal and
// vector oracles the firmware tests use, so the gateway reproduces validated behaviour.
//
// Tolerance policy: these are pure float64 mathematical self-consistency checks (the
// production formula and the oracle are the same formula in float64), so tolerances
// are tight — 1e-9 for the simple German arithmetic, 1e-6 for the trig-heavy fork.
// The firmware host tests' 2e-2° (≈72″) / 2e-2 h (≈1080″) tolerance is a float32
// integration tolerance against real hardware, not applicable here.

const (
	geoNow       = 1780000000.0
	geoLon       = 0.0
	geoRefOffset = 90.0 // NRM-HA ra_reference_offset_deg
	geoLatSouth  = -32.89
	geoLatNorth  = 33.0
)

// geoLst is the independent USNO sidereal angle at the fixed instant, in hours.
func geoLst() float64 {
	jd := geoNow/86400.0 + 2440587.5
	t := (jd - 2451545.0) / 36525.0
	return math.Mod(280.46061837+360.98564736629*(jd-2451545.0)+
		0.000387933*t*t-t*t*t/38710000.0, 360.0) / 15.0
}

func geoNormDeg(d float64) float64 {
	d = math.Mod(d, 360.0)
	if d >= 180.0 {
		d -= 360.0
	}
	if d < -180.0 {
		d += 360.0
	}
	return d
}

func geoNormHours(h float64) float64 {
	h = math.Mod(h, 24.0)
	if h < 0 {
		h += 24.0
	}
	return h
}

// raCircularDiff returns the circular distance in RA hours between two values in
// [0,24), handling the wrap across 24h / 0h (e.g. 23.999 and 0.001 are 0.002 apart).
func raCircularDiff(a, b float64) float64 {
	d := math.Mod(a-b, 24.0)
	if d < 0 {
		d += 24.0
	}
	if d > 12.0 {
		d = 24.0 - d
	}
	return d
}

func geoGermanCtx(limits GeometryLimits) GeometryContext {
	return GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow, Limits: limits}
}

// geoHAtoRA returns the RA hours whose hour angle is haDeg at the fixed instant.
func geoHAtoRA(haDeg float64) float64 {
	return geoNormHours(geoLst() - haDeg/15.0)
}

func TestTimeFoundationMatchesFirmware(t *testing.T) {
	for _, unix := range []float64{1780000000.0, 1700000000.0, 1800000000.5} {
		jd := unix/86400.0 + 2440587.5
		tt := (jd - 2451545.0) / 36525.0
		wantGmstDeg := math.Mod(280.46061837+360.98564736629*(jd-2451545.0)+
			0.000387933*tt*tt-tt*tt*tt/38710000.0, 360.0)
		if wantGmstDeg < 0 {
			wantGmstDeg += 360.0
		}
		if got := gmstHours(julianDate(unix)); math.Abs(got-wantGmstDeg/15.0) > 1e-9 {
			t.Errorf("gmstHours(%v) = %v, want %v", unix, got, wantGmstDeg/15.0)
		}
		wantLst := math.Mod(wantGmstDeg/15.0+geoLon/15.0, 24.0)
		if wantLst < 0 {
			wantLst += 24.0
		}
		if got := lstHours(geoLon, unix); math.Abs(got-wantLst) > 1e-9 {
			t.Errorf("lstHours(%v) = %v, want %v", unix, got, wantLst)
		}
	}
}

func TestLSTLongitudeShift(t *testing.T) {
	// LST shifts by lon/15 hours (east positive). Compare the actual normalized LST
	// against the expected value via the circular helper so a 24h wrap is handled.
	zero := lstHours(0, geoNow)
	for _, lon := range []float64{68.8, -68.8, 180.0, -180.0} {
		want := geoNormHours(zero + lon/15.0)
		got := lstHours(lon, geoNow)
		if d := raCircularDiff(got, want); d > 1e-9 {
			t.Errorf("lon=%v: LST = %v, want %v (circular diff %v)", lon, got, want, d)
		}
	}
}

func TestRACircularDifference(t *testing.T) {
	if d := raCircularDiff(0.001, 23.999); math.Abs(d-0.002) > 1e-9 {
		t.Errorf("circular RA diff across 24h/0h = %v, want 0.002", d)
	}
	if d := raCircularDiff(23.999, 0.001); math.Abs(d-0.002) > 1e-9 {
		t.Errorf("circular RA diff (reversed) = %v, want 0.002", d)
	}
	if d := raCircularDiff(1.0, 2.0); math.Abs(d-1.0) > 1e-9 {
		t.Errorf("circular RA diff non-boundary = %v, want 1.0", d)
	}
}

func TestGermanForwardMatchesOracle(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{})
	lst := geoLst()
	oracle := func(raAxis, decAxis float64) (float64, float64) {
		var haDeg, dec float64
		if decAxis >= 0 {
			haDeg = geoNormDeg(raAxis + geoRefOffset)
			dec = decAxis - 90.0
		} else {
			haDeg = geoNormDeg(raAxis - geoRefOffset)
			dec = -decAxis - 90.0
		}
		return geoNormHours(lst - haDeg/15.0), dec
	}
	for _, ra := range []float64{-140, -60, -30, 0, 30, 60, 140} {
		for _, dec := range []float64{-150, -90, -30, -1, 0, 1, 30, 90, 149} {
			got := germanAxisToEquatorial(ctx, geoRefOffset, AxisCoordinates{RaAxisDeg: ra, DecAxisDeg: dec})
			era, edec := oracle(ra, dec)
			if d := raCircularDiff(got.RaHours, era); d > 1e-9 {
				t.Errorf("forward(ra=%v dec=%v).RA = %v, want %v (circular diff %v)", ra, dec, got.RaHours, era, d)
			}
			if math.Abs(got.DecDeg-edec) > 1e-9 {
				t.Errorf("forward(ra=%v dec=%v).DEC = %v, want %v", ra, dec, got.DecDeg, edec)
			}
		}
	}
}

func TestGermanForwardKnownPoints(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{})
	lst := geoLst()
	if got := germanAxisToEquatorial(ctx, geoRefOffset, AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 90}); math.Abs(got.DecDeg-0.0) > 1e-9 ||
		raCircularDiff(got.RaHours, geoNormHours(lst-6)) > 1e-9 {
		t.Errorf("dec_axis=90 equator: got (%v,%v)", got.RaHours, got.DecDeg)
	}
	if got := germanAxisToEquatorial(ctx, geoRefOffset, AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}); math.Abs(got.DecDeg-(-90.0)) > 1e-9 {
		t.Errorf("dec_axis=0 south pole: got dec %v", got.DecDeg)
	}
	if got := germanAxisToEquatorial(ctx, geoRefOffset, AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -90}); math.Abs(got.DecDeg-0.0) > 1e-9 ||
		raCircularDiff(got.RaHours, geoNormHours(lst+6)) > 1e-9 {
		t.Errorf("dec_axis=-90 equator: got (%v,%v)", got.RaHours, got.DecDeg)
	}
}

func TestGermanForwardRefOffsetZero(t *testing.T) {
	// BFT-style reference offset 0: HA = ra (no offset), pier side still from DEC sign.
	ctx := geoGermanCtx(GeometryLimits{})
	got := germanAxisToEquatorial(ctx, 0.0, AxisCoordinates{RaAxisDeg: 30, DecAxisDeg: 30})
	if math.Abs(got.DecDeg-(-60.0)) > 1e-9 {
		t.Errorf("offset=0 dec: got %v, want -60", got.DecDeg)
	}
	// HA = +30° → RA = LST − 2h.
	if want := geoNormHours(geoLst() - 2.0); raCircularDiff(got.RaHours, want) > 1e-9 {
		t.Errorf("offset=0 ra: got %v, want %v", got.RaHours, want)
	}
}

func TestGermanFlipEquivalentsPointAtSameSky(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{})
	for _, ra := range []float64{-140, -60, 0, 60, 140} {
		for _, dec := range []float64{1, 30, 90, 149} {
			a := germanAxisToEquatorial(ctx, geoRefOffset, AxisCoordinates{RaAxisDeg: ra, DecAxisDeg: dec})
			b := germanAxisToEquatorial(ctx, geoRefOffset, AxisCoordinates{RaAxisDeg: ra + 180, DecAxisDeg: -dec})
			if math.Abs(a.DecDeg-b.DecDeg) > 1e-9 || raCircularDiff(a.RaHours, b.RaHours) > 1e-9 {
				t.Errorf("flip(%v,%v): a=%+v b=%+v differ", ra, dec, a, b)
			}
		}
	}
}

func TestGermanRoundTripRecoversPosition(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150})
	for _, ra := range []float64{-60, -30, 0, 30, 60} {
		for _, dec := range []float64{30, 90, 149} {
			eq := germanAxisToEquatorial(ctx, geoRefOffset, AxisCoordinates{RaAxisDeg: ra, DecAxisDeg: dec})
			out, ok := germanEquatorialToAxis(ctx, geoRefOffset, eq, AxisCoordinates{RaAxisDeg: ra, DecAxisDeg: dec}, pierSideAuto)
			if !ok {
				t.Errorf("round trip(%v,%v) rejected", ra, dec)
				continue
			}
			if math.Abs(out.RaAxisDeg-ra) > 1e-6 || math.Abs(out.DecAxisDeg-dec) > 1e-6 {
				t.Errorf("round trip(%v,%v) = (%v,%v)", ra, dec, out.RaAxisDeg, out.DecAxisDeg)
			}
		}
	}
}

func TestGermanMeridianFlipPolicyMatrix(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	cur := func(side int) AxisCoordinates {
		if side == pierSideEast {
			return AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 60}
		}
		return AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -60}
	}
	cases := []struct {
		side int
		ha   float64
		want int
	}{
		{pierSideWest, -1.0, pierSideWest},
		{pierSideWest, -0.01, pierSideWest},
		{pierSideWest, 0.0, pierSideEast},
		{pierSideWest, 0.01, pierSideEast},
		{pierSideWest, 1.0, pierSideEast},
		{pierSideEast, 1.0, pierSideEast},
		{pierSideEast, 0.01, pierSideEast},
		{pierSideEast, 0.0, pierSideEast},
		{pierSideEast, -0.01, pierSideEast},
		{pierSideEast, -3.0, pierSideEast},
		{pierSideEast, -5.0, pierSideEast},
	}
	for _, c := range cases {
		out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
			EquatorialCoordinates{RaHours: geoHAtoRA(c.ha), DecDeg: -30}, cur(c.side), pierSideAuto)
		if !ok {
			t.Errorf("side=%d HA=%v: rejected", c.side, c.ha)
			continue
		}
		if out.PierSide != c.want {
			t.Errorf("side=%d HA=%v: got side %d, want %d", c.side, c.ha, out.PierSide, c.want)
		}
	}
}

func TestGermanMeridianFlipExplicitSide(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	cur := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -60}
	out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0.2), DecDeg: -30}, cur, pierSideEast)
	if !ok || out.PierSide != pierSideEast || math.Abs(out.DecAxisDeg-60) > 1e-6 {
		t.Errorf("explicit EAST: got %+v ok=%v", out, ok)
	}
	out, ok = germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(1.0), DecDeg: -30}, cur, pierSideWest)
	if !ok || out.PierSide != pierSideWest || math.Abs(out.DecAxisDeg-(-60)) > 1e-6 {
		t.Errorf("explicit WEST: got %+v ok=%v", out, ok)
	}
	if _, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(11.0), DecDeg: -30}, cur, pierSideWest); ok {
		t.Errorf("explicit WEST at HA=11 must reject")
	}
}

func TestGermanLimitFallbackAndRejection(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(-20), DecDeg: -30},
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 60}, pierSideAuto)
	if !ok || out.PierSide != pierSideWest || math.Abs(out.DecAxisDeg-(-60)) > 1e-6 {
		t.Errorf("EAST fallback: got %+v ok=%v", out, ok)
	}
	ctx2 := geoGermanCtx(GeometryLimits{RaMin: -50, RaMax: 100, DecMin: -150, DecMax: 150})
	if _, ok := germanEquatorialToAxis(ctx2, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -30},
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -60}, pierSideAuto); ok {
		t.Errorf("WEST flip unreachable must reject")
	}
}

// TestGermanRegressionHaMinus15 preserves the historical pointing-solution selection
// regression: from EAST at HA=-15° with RA ±100, the east candidate (ra=-105°) is
// out of limits so AUTO falls back to WEST — the flip the CDC suite expects.
func TestGermanRegressionHaMinus15(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(-15), DecDeg: -60},
		AxisCoordinates{RaAxisDeg: -75, DecAxisDeg: 30}, pierSideAuto)
	if !ok || out.PierSide != pierSideWest || math.Abs(out.RaAxisDeg-75) > 1e-6 || math.Abs(out.DecAxisDeg-(-30)) > 1e-6 {
		t.Errorf("HA=-15 from EAST must flip WEST: got %+v ok=%v", out, ok)
	}
}

func TestGermanAntimeridianNormalization(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	cur := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -60} // WEST
	// HA=+179° → flip EAST (ra = +89°).
	out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(179), DecDeg: -30}, cur, pierSideAuto)
	if !ok || out.PierSide != pierSideEast || math.Abs(out.RaAxisDeg-89) > 1e-6 || math.Abs(out.DecAxisDeg-60) > 1e-6 {
		t.Errorf("HA=+179: got %+v ok=%v", out, ok)
	}
	// HA=-179° → stay WEST (ra = -89°).
	out, ok = germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(-179), DecDeg: -30}, cur, pierSideAuto)
	if !ok || out.PierSide != pierSideWest || math.Abs(out.RaAxisDeg-(-89)) > 1e-6 || math.Abs(out.DecAxisDeg-(-60)) > 1e-6 {
		t.Errorf("HA=-179: got %+v ok=%v", out, ok)
	}
}

func TestGermanDecLimitBoundaries(t *testing.T) {
	// DEC limit (−150, 150) is inclusive. dec_base = dec + 90, so DEC = +60° gives
	// east dec = +150° (exact upper limit) and west dec = −150°.
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	cur := AxisCoordinates{DecAxisDeg: 60} // EAST (sign-based)

	out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 60}, cur, pierSideEast)
	if !ok || out.DecAxisDeg != 150.0 || out.PierSide != pierSideEast {
		t.Errorf("exact upper DEC limit: got %+v ok=%v", out, ok)
	}
	if _, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 60.0001}, cur, pierSideEast); ok {
		t.Errorf("DEC just outside upper limit must reject")
	}
	if out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 59.9999}, cur, pierSideEast); !ok || out.DecAxisDeg >= 150.0 {
		t.Errorf("DEC just inside upper limit must be admitted: %+v ok=%v", out, ok)
	}
}

func TestGermanRaLimitBoundaries(t *testing.T) {
	// RA limit (−90, 90) is inclusive. With offset 90 and HA=0°, east ra = −90° and
	// west ra = +90° exactly.
	ctx := geoGermanCtx(GeometryLimits{RaMin: -90, RaMax: 90, DecMin: -150, DecMax: 150})
	eq := EquatorialCoordinates{RaHours: geoLst(), DecDeg: -30} // HA = 0 exactly
	eastCur := AxisCoordinates{DecAxisDeg: 60}
	westCur := AxisCoordinates{DecAxisDeg: -60}

	out, ok := germanEquatorialToAxis(ctx, geoRefOffset, eq, eastCur, pierSideEast)
	if !ok || out.RaAxisDeg != -90.0 || out.PierSide != pierSideEast {
		t.Errorf("exact lower RA limit: got %+v ok=%v", out, ok)
	}
	out, ok = germanEquatorialToAxis(ctx, geoRefOffset, eq, westCur, pierSideWest)
	if !ok || out.RaAxisDeg != 90.0 || out.PierSide != pierSideWest {
		t.Errorf("exact upper RA limit: got %+v ok=%v", out, ok)
	}

	// Immediately inside/outside the lower bound (−90°), explicit EAST (no fallback).
	if out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0.001), DecDeg: -30}, eastCur, pierSideEast); !ok || out.RaAxisDeg <= -90.0 {
		t.Errorf("just inside lower RA limit must be admitted: %+v ok=%v", out, ok)
	}
	if _, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(-0.001), DecDeg: -30}, eastCur, pierSideEast); ok {
		t.Errorf("just outside lower RA limit must reject")
	}
	// Immediately inside/outside the upper bound (+90°), explicit WEST (no fallback).
	if out, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(-0.001), DecDeg: -30}, westCur, pierSideWest); !ok || out.RaAxisDeg >= 90.0 {
		t.Errorf("just inside upper RA limit must be admitted: %+v ok=%v", out, ok)
	}
	if _, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0.001), DecDeg: -30}, westCur, pierSideWest); ok {
		t.Errorf("just outside upper RA limit must reject")
	}
}

func TestGermanReverseRejectsInvalid(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	cur := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}
	for _, dec := range []float64{-91, 91} {
		if _, ok := germanEquatorialToAxis(ctx, geoRefOffset,
			EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: dec}, cur, pierSideAuto); ok {
			t.Errorf("dec=%v must reject", dec)
		}
	}
	if _, ok := germanEquatorialToAxis(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -30}, cur, 99); ok {
		t.Errorf("required=99 must reject")
	}
	for _, eq := range []EquatorialCoordinates{
		{RaHours: math.NaN(), DecDeg: 0}, {RaHours: math.Inf(1), DecDeg: 0},
		{RaHours: 0, DecDeg: math.NaN()}, {RaHours: 0, DecDeg: math.Inf(1)},
	} {
		if _, ok := germanEquatorialToAxis(ctx, geoRefOffset, eq, cur, pierSideAuto); ok {
			t.Errorf("non-finite %+v must reject", eq)
		}
	}
}

func TestForkForwardMatchesOracle(t *testing.T) {
	for _, tc := range []struct {
		lat  float64
		name string
	}{
		{geoLatSouth, "south"},
		{geoLatNorth, "north"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := GeometryContext{LatDeg: tc.lat, LonDeg: geoLon, UnixSeconds: geoNow}
			lst := geoLst()
			oracle := func(raAxis, decAxis float64) (float64, float64) {
				p := 1.0
				if tc.lat <= 0 {
					p = -1.0
				}
				R := raAxis * math.Pi / 180.0
				D := decAxis * math.Pi / 180.0
				sD := math.Sin(D)
				x := sD * math.Cos(R)
				y := sD * math.Sin(R)
				z := p * math.Cos(D)
				dec := math.Atan2(z, math.Hypot(x, y)) * 180.0 / math.Pi
				var ra float64
				if math.Abs(sD) < 1e-6 {
					ra = lst - raAxis/15.0
				} else {
					ra = lst - math.Atan2(y, x)*180.0/math.Pi/15.0
				}
				return geoNormHours(ra), dec
			}
			for _, ra := range []float64{-140, -60, -30, 0, 30, 60, 140} {
				for _, dec := range []float64{-150, -90, -30, -1, 1, 30, 90, 149} {
					got := forkAxisToEquatorial(ctx, AxisCoordinates{RaAxisDeg: ra, DecAxisDeg: dec})
					era, edec := oracle(ra, dec)
					if d := raCircularDiff(got.RaHours, era); d > 1e-6 {
						t.Errorf("fork forward(%v,%v).RA = %v, want %v (diff %v)", ra, dec, got.RaHours, era, d)
					}
					if math.Abs(got.DecDeg-edec) > 1e-6 {
						t.Errorf("fork forward(%v,%v).DEC = %v, want %v", ra, dec, got.DecDeg, edec)
					}
				}
			}
		})
	}
}

func TestForkForwardKnownPoints(t *testing.T) {
	south := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow}
	north := GeometryContext{LatDeg: geoLatNorth, LonDeg: geoLon, UnixSeconds: geoNow}
	if got := forkAxisToEquatorial(south, AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}); math.Abs(got.DecDeg-(-90)) > 1e-6 {
		t.Errorf("south pole: got dec %v", got.DecDeg)
	}
	if got := forkAxisToEquatorial(north, AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}); math.Abs(got.DecDeg-90) > 1e-6 {
		t.Errorf("north pole: got dec %v", got.DecDeg)
	}
	if got := forkAxisToEquatorial(south, AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 90}); math.Abs(got.DecDeg-0) > 1e-6 {
		t.Errorf("equator: got dec %v", got.DecDeg)
	}
	if got := forkAxisToEquatorial(south, AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 57}); math.Abs(got.DecDeg-(-33)) > 1e-4 {
		t.Errorf("zenith: got dec %v", got.DecDeg)
	}
}
