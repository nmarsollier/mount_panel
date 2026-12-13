package mount

import (
	"math"
	"testing"
)

// Tests for the second ASTRO01.6 increment: finite-slew duration estimation, fork
// reverse geometry, and GOTO arrival-time compensation (German + fork). They use the
// same independent USNO sidereal oracle and ported regression cases as
// geometry_test.go, with tight float64 tolerances for pure mathematical equivalence.

// h300Slew / bftSlew are test fixtures for the two profile slew capabilities
// (speed / accel / decel). They are explicit test data, not duplicated profile
// constants in production code.
var (
	h300Slew = SlewPlan{SpeedDps: 6.0, AccelDps2: 2.0, DecelDps2: 2.0} // H300
	bftSlew  = SlewPlan{SpeedDps: 4.0, AccelDps2: 2.0, DecelDps2: 2.0} // BFT
	// noAdv disables arrival compensation (zero speed) while keeping physically valid
	// accel/decel. This is distinct from zero accel/decel, which is impossible.
	noAdv = SlewPlan{SpeedDps: 0.0, AccelDps2: 2.0, DecelDps2: 2.0}
)

func TestSlewDuration(t *testing.T) {
	plan := SlewPlan{SpeedDps: 0.8, AccelDps2: 2.0, DecelDps2: 2.0}
	// Trapezoid: t = v/a + (d - v²/(2a) - v²/(2b))/v + v/b = 0.4 + 4.68/0.8 + 0.4 = 6.65.
	if got := slewDuration(plan, 5.0); math.Abs(got-6.65) > 1e-9 {
		t.Errorf("trapezoid duration = %v, want 6.65", got)
	}
	if got := slewDuration(plan, 0.0); got != 0 {
		t.Errorf("zero distance duration = %v, want 0", got)
	}
	if got := slewDuration(SlewPlan{SpeedDps: 0, AccelDps2: 2, DecelDps2: 2}, 5.0); got != 0 {
		t.Errorf("zero speed duration = %v, want 0", got)
	}
	// Triangle: distance below the trapezoid threshold (d < v²/a = 0.32).
	// peak = sqrt(2·d·a·b/(a+b)) = sqrt(0.32) ≈ 0.5657; t = peak/a + peak/b ≈ 0.5657.
	if got := slewDuration(plan, 0.16); math.Abs(got-0.5657) > 1e-3 {
		t.Errorf("triangle duration = %v, want ~0.5657", got)
	}
	// Transition point d = v²/a = 0.32: trapezoid with no cruise = v/a + v/b = 0.8.
	if got := slewDuration(plan, 0.32); math.Abs(got-0.8) > 1e-9 {
		t.Errorf("transition duration = %v, want 0.8", got)
	}
	// Negative / invalid inputs → NaN.
	for _, d := range []float64{-1.0, math.NaN(), math.Inf(1)} {
		if got := slewDuration(plan, d); !math.IsNaN(got) {
			t.Errorf("invalid distance %v: duration = %v, want NaN", d, got)
		}
	}
	if got := slewDuration(SlewPlan{SpeedDps: 1, AccelDps2: 0, DecelDps2: 2}, 5.0); !math.IsNaN(got) {
		t.Errorf("zero accel duration = %v, want NaN", got)
	}
}

func TestSlewDurationAsymmetric(t *testing.T) {
	// Asymmetric accel/decel: d=10, v=2, a=2, b=4.
	// dAccel = 4/4 = 1, dDecel = 4/8 = 0.5; t = 1 + (10−1.5)/2 + 0.5 = 5.75.
	if got := slewDuration(SlewPlan{SpeedDps: 2, AccelDps2: 2, DecelDps2: 4}, 10.0); math.Abs(got-5.75) > 1e-9 {
		t.Errorf("asymmetric duration = %v, want 5.75", got)
	}
}

func TestTwoAxisDurationIsMax(t *testing.T) {
	raDur := slewDuration(h300Slew, 100.0)
	decDur := slewDuration(h300Slew, 10.0)
	if raDur <= decDur {
		t.Fatalf("test setup: raDur %v <= decDur %v", raDur, decDur)
	}
	if got := math.Max(raDur, decDur); math.Abs(got-raDur) > 1e-9 {
		t.Errorf("two-axis duration = %v, want %v", got, raDur)
	}
}

func TestForkReverseCurrentObjectStaysPut(t *testing.T) {
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -135, DecMax: 50}}
	eq := forkAxisToEquatorial(ctx, AxisCoordinates{RaAxisDeg: 60, DecAxisDeg: -30})
	out, ok := forkEquatorialToAxis(ctx, eq, AxisCoordinates{RaAxisDeg: 60, DecAxisDeg: -30}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-60) > 1e-3 || math.Abs(out.DecAxisDeg-(-30)) > 1e-3 {
		t.Errorf("current object stays put: got %+v ok=%v", out, ok)
	}
}

func TestForkReversePoles(t *testing.T) {
	// Reference-pole targets map to DEC axis 0; opposite-pole targets map to DEC axis
	// ±180 (reachable only when limits include ±180). Current RA is preserved at a pole.
	south := func(l GeometryLimits) GeometryContext {
		return GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow, Limits: l}
	}
	north := func(l GeometryLimits) GeometryContext {
		return GeometryContext{LatDeg: geoLatNorth, LonDeg: geoLon, UnixSeconds: geoNow, Limits: l}
	}
	narrow := GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}
	wide := GeometryLimits{RaMin: -200, RaMax: 200, DecMin: -200, DecMax: 200}

	// Same-pole (reference pole): DEC axis 0, reachable even with narrow limits.
	out, ok := forkEquatorialToAxis(south(narrow),
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -90},
		AxisCoordinates{RaAxisDeg: 75, DecAxisDeg: 30}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-75) > 1e-3 || math.Abs(out.DecAxisDeg-0) > 1e-3 {
		t.Errorf("southern south pole: got %+v ok=%v", out, ok)
	}
	out, ok = forkEquatorialToAxis(north(narrow),
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 90},
		AxisCoordinates{RaAxisDeg: 40, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-40) > 1e-3 || math.Abs(out.DecAxisDeg-0) > 1e-3 {
		t.Errorf("northern north pole: got %+v ok=%v", out, ok)
	}

	// Opposite pole: DEC axis ±180, reachable only with wide limits.
	if _, ok := forkEquatorialToAxis(south(narrow),
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 90},
		AxisCoordinates{RaAxisDeg: 40, DecAxisDeg: 0}, noAdv); ok {
		t.Errorf("southern north pole with narrow DEC must reject")
	}
	out, ok = forkEquatorialToAxis(south(wide),
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 90},
		AxisCoordinates{RaAxisDeg: 40, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-40) > 1e-3 || math.Abs(out.DecAxisDeg-(-180)) > 1e-3 {
		t.Errorf("southern north pole with wide DEC: got %+v ok=%v", out, ok)
	}
	if _, ok := forkEquatorialToAxis(north(narrow),
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -90},
		AxisCoordinates{RaAxisDeg: 40, DecAxisDeg: 0}, noAdv); ok {
		t.Errorf("northern south pole with narrow DEC must reject")
	}
	out, ok = forkEquatorialToAxis(north(wide),
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -90},
		AxisCoordinates{RaAxisDeg: 40, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-40) > 1e-3 || math.Abs(out.DecAxisDeg-(-180)) > 1e-3 {
		t.Errorf("northern south pole with wide DEC: got %+v ok=%v", out, ok)
	}
}

func TestForkReverseLimitsAndPeriodicity(t *testing.T) {
	reject := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -90, RaMax: 90, DecMin: -20, DecMax: 120}}
	if _, ok := forkEquatorialToAxis(reject,
		EquatorialCoordinates{RaHours: geoHAtoRA(160), DecDeg: -60},
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}, noAdv); ok {
		t.Errorf("out of limits must reject")
	}
	admit := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}}
	out, ok := forkEquatorialToAxis(admit,
		EquatorialCoordinates{RaHours: geoHAtoRA(160), DecDeg: -60},
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-(-20)) > 1e-3 || math.Abs(out.DecAxisDeg-(-30)) > 1e-3 {
		t.Errorf("admit with wider limits: got %+v ok=%v", out, ok)
	}
	period := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -180, RaMax: 181, DecMin: -150, DecMax: 150}}
	out, ok = forkEquatorialToAxis(period,
		EquatorialCoordinates{RaHours: geoHAtoRA(-179), DecDeg: 0},
		AxisCoordinates{RaAxisDeg: 179, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-181) > 1e-3 {
		t.Errorf("periodicity prefers 2° travel: got %+v ok=%v", out, ok)
	}
}

func TestForkReverseNorthNonPolar(t *testing.T) {
	ctx := GeometryContext{LatDeg: geoLatNorth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}}
	out, ok := forkEquatorialToAxis(ctx,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 30},
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-0) > 1e-3 || math.Abs(out.DecAxisDeg-60) > 1e-3 {
		t.Errorf("northern non-polar reverse: got %+v ok=%v", out, ok)
	}
}

func TestForkReverseTieBreakThreshold(t *testing.T) {
	// Deterministic solution selection around the sub-arcsecond tie-break tolerance:
	// the two flip-equivalent solutions (0, 90) and (180, −90) have equal cost when the
	// current RA is exactly midway; a small offset produces a nonzero cost gap.
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -200, RaMax: 200, DecMin: -200, DecMax: 200}}
	eq := EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 0}

	// Exactly equal cost → deterministic enumeration order picks the first (0, 90).
	out, ok := forkEquatorialToAxis(ctx, eq, AxisCoordinates{RaAxisDeg: 90, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-0) > 1e-9 || math.Abs(out.DecAxisDeg-90) > 1e-9 {
		t.Errorf("equal cost: got %+v ok=%v, want (0, 90)", out, ok)
	}
	// Cost gap within tieEpsDeg (offset 1e-10 → gap ~2e-10) → still tied, first wins.
	out, ok = forkEquatorialToAxis(ctx, eq, AxisCoordinates{RaAxisDeg: 90 + 1e-10, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-0) > 1e-9 || math.Abs(out.DecAxisDeg-90) > 1e-9 {
		t.Errorf("within tieEpsDeg: got %+v ok=%v, want (0, 90)", out, ok)
	}
	// Cost gap beyond tieEpsDeg (offset 1e-8 → gap ~2e-8) → lower cost wins (180, −90).
	out, ok = forkEquatorialToAxis(ctx, eq, AxisCoordinates{RaAxisDeg: 90 + 1e-8, DecAxisDeg: 0}, noAdv)
	if !ok || math.Abs(out.RaAxisDeg-180) > 1e-9 || math.Abs(out.DecAxisDeg-(-90)) > 1e-9 {
		t.Errorf("beyond tieEpsDeg: got %+v ok=%v, want (180, -90)", out, ok)
	}
}

func TestForkReverseInvalidInputs(t *testing.T) {
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}}
	for _, eq := range []EquatorialCoordinates{
		{RaHours: math.NaN(), DecDeg: 0}, {RaHours: math.Inf(1), DecDeg: 0},
		{RaHours: 0, DecDeg: math.NaN()}, {RaHours: 0, DecDeg: math.Inf(1)},
		{RaHours: 0, DecDeg: -91}, {RaHours: 0, DecDeg: 91},
	} {
		if _, ok := forkEquatorialToAxis(ctx, eq, AxisCoordinates{}, noAdv); ok {
			t.Errorf("invalid %+v must reject", eq)
		}
	}
}

func TestForkReverseRejectsInvalidPlan(t *testing.T) {
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}}
	eq := EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -30}
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}
	for _, plan := range []SlewPlan{
		{SpeedDps: -1, AccelDps2: 2, DecelDps2: 2},
		{SpeedDps: 1, AccelDps2: 0, DecelDps2: 2},
		{SpeedDps: 1, AccelDps2: 2, DecelDps2: 0},
		{SpeedDps: math.NaN(), AccelDps2: 2, DecelDps2: 2},
	} {
		if _, ok := forkEquatorialToAxis(ctx, eq, current, plan); ok {
			t.Errorf("invalid plan %+v must reject", plan)
		}
	}
}

func TestForkReverseRoundTrip(t *testing.T) {
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}}
	for _, ra := range []float64{-140, -60, 0, 60, 140} {
		for _, dec := range []float64{-149, -90, -1, 1, 90, 149} {
			eq := forkAxisToEquatorial(ctx, AxisCoordinates{RaAxisDeg: ra, DecAxisDeg: dec})
			out, ok := forkEquatorialToAxis(ctx, eq, AxisCoordinates{RaAxisDeg: ra, DecAxisDeg: dec}, noAdv)
			if !ok {
				t.Errorf("round trip(%v,%v) rejected", ra, dec)
				continue
			}
			if math.Abs(out.RaAxisDeg-ra) > 1e-2 || math.Abs(out.DecAxisDeg-dec) > 1e-2 {
				t.Errorf("round trip(%v,%v) = (%v,%v)", ra, dec, out.RaAxisDeg, out.DecAxisDeg)
			}
		}
	}
}

func TestGermanPlanLocksSideAcrossMeridian(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	current := AxisCoordinates{RaAxisDeg: -90, DecAxisDeg: -60} // WEST, far from target
	target, ok := germanPlanGoto(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(-0.1), DecDeg: -30}, current, pierSideAuto, h300Slew)
	if !ok {
		t.Fatalf("plan rejected")
	}
	if target.PierSide != pierSideWest || target.DecAxisDeg >= 0 {
		t.Errorf("side must stay locked WEST across the meridian: %+v", target)
	}
	if math.Abs(target.DecAxisDeg-(-60)) > 1e-6 {
		t.Errorf("destination DEC %v, want -60", target.DecAxisDeg)
	}
	if math.Abs(target.RaAxisDeg-90) > 1.0 {
		t.Errorf("destination RA %v, want ~90 (with small sidereal advance)", target.RaAxisDeg)
	}
}

func TestGermanPlanIndependentArrivalShift(t *testing.T) {
	// Independent expected value: a 90° single-axis RA move at 6 dps / 2 dps² takes 18 s;
	// the sidereal advance is 0.004178074 · 18 ≈ 0.0752°, so the arrival RA is
	// ≈ 0.0752 − 90 = −89.9248 (east, DEC axis 60).
	ctx := geoGermanCtx(GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150})
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 60} // EAST
	target, ok := germanPlanGoto(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -30}, current, pierSideAuto, h300Slew)
	if !ok {
		t.Fatalf("plan rejected")
	}
	if math.Abs(target.RaAxisDeg-(-89.9248)) > 1e-3 {
		t.Errorf("arrival RA = %v, want ~-89.9248", target.RaAxisDeg)
	}
	if math.Abs(target.DecAxisDeg-60) > 1e-3 {
		t.Errorf("arrival DEC = %v, want 60", target.DecAxisDeg)
	}
	if target.PierSide != pierSideEast {
		t.Errorf("side = %d, want east", target.PierSide)
	}
}

func TestGermanPlanExplicitSideUnreachableRejects(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	if _, ok := germanPlanGoto(ctx, geoRefOffset,
		EquatorialCoordinates{RaHours: geoHAtoRA(11), DecDeg: -30},
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -60}, pierSideWest, h300Slew); ok {
		t.Errorf("explicit WEST at HA=11 must reject in the plan")
	}
}

func TestGermanPlanRejectsInvalidPlan(t *testing.T) {
	ctx := geoGermanCtx(GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150})
	eq := EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -30}
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 60}
	for _, plan := range []SlewPlan{
		{SpeedDps: -1, AccelDps2: 2, DecelDps2: 2},
		{SpeedDps: 1, AccelDps2: 0, DecelDps2: 2},
		{SpeedDps: 1, AccelDps2: 2, DecelDps2: 0},
		{SpeedDps: math.NaN(), AccelDps2: 2, DecelDps2: 2},
	} {
		if _, ok := germanPlanGoto(ctx, geoRefOffset, eq, current, pierSideAuto, plan); ok {
			t.Errorf("invalid plan %+v must reject", plan)
		}
	}
}

func TestForkPlanMatchesReverse(t *testing.T) {
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}}
	eq := EquatorialCoordinates{RaHours: geoHAtoRA(160), DecDeg: -60}
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}
	plan, ok := forkPlanGoto(ctx, eq, current, bftSlew)
	if !ok {
		t.Fatalf("fork plan rejected")
	}
	rev, _ := forkEquatorialToAxis(ctx, eq, current, bftSlew)
	if math.Abs(plan.RaAxisDeg-rev.RaAxisDeg) > 1e-9 || math.Abs(plan.DecAxisDeg-rev.DecAxisDeg) > 1e-9 {
		t.Errorf("fork plan %+v != reverse %+v", plan, rev)
	}
}

func TestForkPlanArrivalCompensates(t *testing.T) {
	// Independent expected value: from (0,0) to HA=0 DEC=0, the winning solution is
	// (RA 0, DEC 90); its 90° DEC move at 4 dps / 2 dps² takes 24.5 s, so the sidereal
	// advance is 0.004178074 · 24.5 ≈ 0.1024° in RA.
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: -200, RaMax: 200, DecMin: -200, DecMax: 200}}
	plan, ok := forkPlanGoto(ctx,
		EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: 0},
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}, bftSlew)
	if !ok {
		t.Fatalf("fork plan rejected")
	}
	if math.Abs(plan.RaAxisDeg-0.10236) > 1e-3 {
		t.Errorf("fork arrival RA = %v, want ~0.10236", plan.RaAxisDeg)
	}
	if math.Abs(plan.DecAxisDeg-90) > 1e-3 {
		t.Errorf("fork arrival DEC = %v, want 90", plan.DecAxisDeg)
	}
}

func TestGermanPlanUnreachableByArrivalCompensation(t *testing.T) {
	// Explicit WEST at HA=+10° places the WEST solution exactly at RA +100 (the upper
	// limit). It is reachable without arrival compensation; the sidereal advance over
	// the ~19.7 s move pushes it past +100, so the arrival re-solve rejects it.
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -60} // WEST
	eq := EquatorialCoordinates{RaHours: geoHAtoRA(10), DecDeg: -30}
	if _, ok := germanPlanGoto(ctx, geoRefOffset, eq, current, pierSideWest, noAdv); !ok {
		t.Fatalf("destination must be reachable without arrival compensation")
	}
	if _, ok := germanPlanGoto(ctx, geoRefOffset, eq, current, pierSideWest, h300Slew); ok {
		t.Errorf("explicit WEST at HA=10 must become unreachable by arrival compensation")
	}
}

func TestForkCandidateReachableByArrivalCompensation(t *testing.T) {
	// With RA limits [0, 100] and current at RA 100, a target at HA=−0.05° has its only
	// candidate at RA ≈ −0.05° (just below ra_min). Without arrival compensation it is
	// rejected; with a ~27 s move the sidereal advance (~0.113°) brings it into [0, 100].
	ctx := GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
		Limits: GeometryLimits{RaMin: 0, RaMax: 100, DecMin: -200, DecMax: 200}}
	current := AxisCoordinates{RaAxisDeg: 100, DecAxisDeg: 0}
	eq := EquatorialCoordinates{RaHours: geoHAtoRA(-0.05), DecDeg: 0}

	if _, ok := forkEquatorialToAxis(ctx, eq, current, noAdv); ok {
		t.Errorf("target must be unreachable without arrival compensation")
	}
	out, ok := forkEquatorialToAxis(ctx, eq, current, bftSlew)
	if !ok {
		t.Fatalf("target must become reachable with arrival compensation")
	}
	// Independently: a 100.05° RA move at 4 dps / 2 dps² takes 27.0125 s, so the
	// sidereal advance is 0.004178074 · 27.0125 ≈ 0.11286°, landing at ≈ 0.06286°.
	if math.Abs(out.RaAxisDeg-0.06286) > 1e-5 {
		t.Errorf("advanced RA = %v, want ~0.06286", out.RaAxisDeg)
	}
	if math.Abs(out.DecAxisDeg-90) > 1e-6 {
		t.Errorf("DEC = %v, want 90", out.DecAxisDeg)
	}
}
