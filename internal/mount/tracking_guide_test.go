package mount

import (
	"math"
	"testing"
)

// Tests for the migrated astronomical tracking rates, guide-direction translation and
// SideOfPier / DestinationSideOfPier consistency. Expected signs, axes and magnitudes
// are ported from the firmware host regression cases (test_fork.py guide signs,
// mount_pulse_guide.c), using distinct RA/DEC guide rates to detect rate substitution.

const (
	raGuideRate  = 0.5
	decGuideRate = 0.7
)

func TestTrackingRates(t *testing.T) {
	if got := trackingRaRateDps(TrackingModeSidereal); !isFinite(got) || math.Abs(got-0.004178074) > 1e-12 {
		t.Errorf("sidereal = %v, want 0.004178074", got)
	}
	if got := trackingRaRateDps(TrackingModeLunar); !isFinite(got) || math.Abs(got-0.004025576) > 1e-12 {
		t.Errorf("lunar = %v, want 0.004025576", got)
	}
	if got := trackingRaRateDps(TrackingModeSolar); !isFinite(got) || math.Abs(got-0.004166667) > 1e-12 {
		t.Errorf("solar = %v, want 0.004166667", got)
	}
}

func TestGuideDirection(t *testing.T) {
	// Cases cover all four directions for both geometries, German pier side and fork
	// hemisphere/zero-axis conventions, with exact axis, success, sign and magnitude.
	cases := []struct {
		name     string
		geometry int
		lat, dec float64
		dir      int
		wantAxis int
		wantVel  float64
	}{
		// RA (axis 0) is geometry-independent: East = −rate, West = +rate.
		{"german east", GeometryGerman, 0, 30, GuideEast, 0, -raGuideRate},
		{"german west", GeometryGerman, 0, 30, GuideWest, 0, raGuideRate},
		{"fork east", GeometryFork, -32.89, 30, GuideEast, 0, -raGuideRate},
		{"fork west", GeometryFork, -32.89, 30, GuideWest, 0, raGuideRate},
		// German DEC (axis 1): north sign follows the DEC-axis sign (pier side).
		{"german north east", GeometryGerman, 0, 30, GuideNorth, 1, decGuideRate},
		{"german north west", GeometryGerman, 0, -30, GuideNorth, 1, -decGuideRate},
		{"german south east", GeometryGerman, 0, 30, GuideSouth, 1, -decGuideRate},
		{"german south west", GeometryGerman, 0, -30, GuideSouth, 1, decGuideRate},
		{"german north pole", GeometryGerman, 0, 0, GuideNorth, 1, decGuideRate},
		// Fork DEC: north sign = −p·sign(sin D).
		{"fork south north d>0", GeometryFork, -32.89, 30, GuideNorth, 1, decGuideRate},
		{"fork south north d<0", GeometryFork, -32.89, -30, GuideNorth, 1, -decGuideRate},
		{"fork north north d>0", GeometryFork, 33, 30, GuideNorth, 1, -decGuideRate},
		{"fork north north d<0", GeometryFork, 33, -30, GuideNorth, 1, decGuideRate},
		{"fork south south d>0", GeometryFork, -32.89, 30, GuideSouth, 1, -decGuideRate},
		{"fork south south d<0", GeometryFork, -32.89, -30, GuideSouth, 1, decGuideRate},
		{"fork south north d=0", GeometryFork, -32.89, 0, GuideNorth, 1, decGuideRate},
		{"fork north north d=0", GeometryFork, 33, 0, GuideNorth, 1, -decGuideRate},
		{"fork north south d>0", GeometryFork, 33, 30, GuideSouth, 1, decGuideRate},
		{"fork north south d<0", GeometryFork, 33, -30, GuideSouth, 1, -decGuideRate},
	}
	for _, c := range cases {
		axis, v, ok := guideDirectionCorrection(c.geometry, c.lat, c.dec, raGuideRate, decGuideRate, c.dir)
		if !ok || axis != c.wantAxis || !isFinite(v) || math.Abs(v-c.wantVel) > 1e-12 {
			t.Errorf("%s: axis=%d v=%v ok=%v, want axis %d v %v", c.name, axis, v, ok, c.wantAxis, c.wantVel)
		}
	}
	if _, _, ok := guideDirectionCorrection(GeometryGerman, 0, 0, raGuideRate, decGuideRate, 99); ok {
		t.Errorf("invalid direction must not be accepted")
	}
}

func TestPierSideFromDecAxis(t *testing.T) {
	if got := pierSideFromDecAxis(GeometryGerman, 30); got != pierSideEast {
		t.Errorf("dec=30 → east, got %d", got)
	}
	if got := pierSideFromDecAxis(GeometryGerman, -30); got != pierSideWest {
		t.Errorf("dec=-30 → west, got %d", got)
	}
	if got := pierSideFromDecAxis(GeometryGerman, 0); got != pierSideEast {
		t.Errorf("dec=0 (pole) → east by convention, got %d", got)
	}
	if got := pierSideFromDecAxis(GeometryFork, 30); got != -1 {
		t.Errorf("fork → no side (-1), got %d", got)
	}
}

func TestDestinationSideOfPierMatchesPlan(t *testing.T) {
	// DestinationSideOfPier reuses the German goto plan (no second flip algorithm):
	// the plan's locked side equals the request-instant solve side across AUTO,
	// meridian-crossing and both current sides.
	ctx := geoGermanCtx(GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150})
	for _, ha := range []float64{-5, -0.01, 0.0, 0.01, 5} {
		for _, side := range []int{pierSideEast, pierSideWest} {
			cur := AxisCoordinates{DecAxisDeg: 60}
			if side == pierSideWest {
				cur = AxisCoordinates{DecAxisDeg: -60}
			}
			eq := EquatorialCoordinates{RaHours: geoHAtoRA(ha), DecDeg: -30}
			solve, ok := germanEquatorialToAxis(ctx, geoRefOffset, eq, cur, pierSideAuto)
			if !ok {
				t.Fatalf("solve rejected for HA=%v side=%d", ha, side)
			}
			plan, ok := germanPlanGoto(ctx, geoRefOffset, eq, cur, pierSideAuto, h300Slew)
			if !ok {
				t.Fatalf("plan rejected for HA=%v side=%d", ha, side)
			}
			if plan.PierSide != solve.PierSide {
				t.Errorf("plan side %d != solve side %d (HA=%v side=%d)", plan.PierSide, solve.PierSide, ha, side)
			}
		}
	}
}

func TestGeometryRejectsInvalidContext(t *testing.T) {
	eq := EquatorialCoordinates{RaHours: geoHAtoRA(0), DecDeg: -30}
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}
	valid := func() GeometryContext {
		return GeometryContext{LatDeg: geoLatSouth, LonDeg: geoLon, UnixSeconds: geoNow,
			Limits: GeometryLimits{RaMin: -150, RaMax: 150, DecMin: -150, DecMax: 150}}
	}
	bad := []GeometryContext{
		func() GeometryContext { c := valid(); c.LatDeg = math.NaN(); return c }(),
		func() GeometryContext { c := valid(); c.LonDeg = math.Inf(1); return c }(),
		func() GeometryContext { c := valid(); c.UnixSeconds = math.NaN(); return c }(),
		func() GeometryContext { c := valid(); c.Limits.RaMin = math.NaN(); return c }(),
		func() GeometryContext { c := valid(); c.Limits.RaMin = 150; c.Limits.RaMax = -150; return c }(),
		func() GeometryContext { c := valid(); c.Limits.DecMin = 150; c.Limits.DecMax = -150; return c }(),
	}
	for _, ctx := range bad {
		if _, ok := germanEquatorialToAxis(ctx, geoRefOffset, eq, current, pierSideAuto); ok {
			t.Errorf("invalid context %+v must reject (german)", ctx)
		}
		if _, ok := forkEquatorialToAxis(ctx, eq, current, noAdv); ok {
			t.Errorf("invalid context %+v must reject (fork)", ctx)
		}
		if _, ok := germanPlanGoto(ctx, geoRefOffset, eq, current, pierSideAuto, h300Slew); ok {
			t.Errorf("invalid context %+v must reject (plan)", ctx)
		}
	}
	// Nonfinite current coordinates.
	if _, ok := germanEquatorialToAxis(valid(), geoRefOffset, eq,
		AxisCoordinates{RaAxisDeg: math.NaN(), DecAxisDeg: 0}, pierSideAuto); ok {
		t.Errorf("nonfinite current RA must reject")
	}
	if _, ok := forkEquatorialToAxis(valid(), eq,
		AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: math.Inf(1)}, noAdv); ok {
		t.Errorf("nonfinite current DEC must reject")
	}
}
