package dual_scope

import (
	"math"
	"testing"
)

func almostEqual(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %v, want %v (tol %v)", name, got, want, tol)
	}
}

// offsetEast is the §5.7 calibration: main north-up (θ_m = 0) at (0°, 0°), guide
// axis 0.1° east (to camera "right" at θ = 0).
func offsetEast() Offset {
	return Transform(0, 0, 0, 0.1, 0)
}

func TestTransformOffsetEast(t *testing.T) {
	o := offsetEast()
	almostEqual(t, "dx", o.Dx, math.Sin(0.1*degToRad), 1e-12)
	almostEqual(t, "dy", o.Dy, 0, 1e-12)
	almostEqual(t, "dz", o.Dz, math.Cos(0.1*degToRad), 1e-12)
}

func TestAdjustZeroOffset(t *testing.T) {
	ra, dec := Adjust(Offset{Dx: 0, Dy: 0, Dz: 1}, 123.4, 56.7, 0)
	almostEqual(t, "ra", ra, 123.4, 1e-9)
	almostEqual(t, "dec", dec, 56.7, 1e-9)
}

func TestAdjustIdentity(t *testing.T) {
	o := offsetEast()
	ra, dec := Adjust(o, 0, 0, 0)
	almostEqual(t, "ra", ra, 0.1, 1e-9)
	almostEqual(t, "dec", dec, 0, 1e-9)
}

func TestAdjustDifferentRA(t *testing.T) {
	ra, dec := Adjust(offsetEast(), 30, 0, 0)
	almostEqual(t, "ra", ra, 30.1, 1e-3)
	almostEqual(t, "dec", dec, 0, 1e-3)
}

func TestAdjustDifferentDEC(t *testing.T) {
	ra, dec := Adjust(offsetEast(), 30, 60, 0)
	almostEqual(t, "ra", ra, 30.2, 1e-3)
	almostEqual(t, "dec", dec, 60, 1e-3)
}

func TestAdjustRAWraparound(t *testing.T) {
	// 23h59m50s = 359.9583°, +0.1° east wraps past 360°.
	ra, dec := Adjust(offsetEast(), 359.9583333, 0, 0)
	almostEqual(t, "ra", ra, 0.0583333, 1e-3)
	almostEqual(t, "dec", dec, 0, 1e-3)
}

func TestAdjustHighDec(t *testing.T) {
	// Near the pole a 0.1° east offset spans a large RA range. The exact
	// spherical result is Δα = atan(tan(offset) / cos δ) and
	// δ' = asin(cos(offset) · sin δ), independent of the code's basis
	// construction (a first-order 0.1°/cos δ estimate is off by ~0.02° here).
	expectedRA := 30 + math.Atan(math.Tan(0.1*degToRad)/math.Cos(89*degToRad))*radToDeg
	expectedDec := math.Asin(math.Cos(0.1*degToRad)*math.Sin(89*degToRad)) * radToDeg
	ra, dec := Adjust(offsetEast(), 30, 89, 0)
	almostEqual(t, "ra", ra, expectedRA, 1e-6)
	almostEqual(t, "dec", dec, expectedDec, 1e-6)
}

func TestAdjustMeridianFlip(t *testing.T) {
	// θ_t = 180°: camera "right" is now west, so the 0.1° offset flips sign.
	ra, dec := Adjust(offsetEast(), 30, 0, 180)
	almostEqual(t, "ra", ra, 29.9, 1e-3)
	almostEqual(t, "dec", dec, 0, 1e-3)
}

func TestFromPointingWrap(t *testing.T) {
	ra, dec := fromPointing([3]float64{-1, 0, 0})
	almostEqual(t, "ra", ra, 180, 1e-9)
	almostEqual(t, "dec", dec, 0, 1e-9)
}
