package dual_scope

import "math"

const degToRad = math.Pi / 180.0
const radToDeg = 180.0 / math.Pi

// Offset is the guide-axis direction expressed in the main telescope's instrument
// frame at calibration: the exact unit-vector coordinates of the guide axis in the
// orthonormal basis {x̂(θ_m), ŷ(θ_m), m}. dz = cos(offset angle) ≈ 1 for small
// offsets.
type Offset struct {
	Dx float64 `json:"dx"`
	Dy float64 `json:"dy"`
	Dz float64 `json:"dz"`
}

// pointing returns the unit pointing vector for equatorial coordinates in degrees.
func pointing(raDeg, decDeg float64) [3]float64 {
	ra := raDeg * degToRad
	dec := decDeg * degToRad
	cd, sd := math.Cos(dec), math.Sin(dec)
	ca, sa := math.Cos(ra), math.Sin(ra)
	return [3]float64{cd * ca, cd * sa, sd}
}

// east returns the local east unit vector (direction of increasing RA).
func east(raDeg float64) [3]float64 {
	ra := raDeg * degToRad
	return [3]float64{-math.Sin(ra), math.Cos(ra), 0}
}

// north returns the local north unit vector (toward the celestial pole).
func north(raDeg, decDeg float64) [3]float64 {
	ra := raDeg * degToRad
	dec := decDeg * degToRad
	return [3]float64{
		-math.Sin(dec) * math.Cos(ra),
		-math.Sin(dec) * math.Sin(ra),
		math.Cos(dec),
	}
}

// cameraUp returns the camera "up" (+Y) direction in the tangent plane at the
// given position angle θ (degrees east of north).
func cameraUp(raDeg, decDeg, thetaDeg float64) [3]float64 {
	n := north(raDeg, decDeg)
	e := east(raDeg)
	th := thetaDeg * degToRad
	ct, st := math.Cos(th), math.Sin(th)
	return [3]float64{
		ct*n[0] + st*e[0],
		ct*n[1] + st*e[1],
		ct*n[2] + st*e[2],
	}
}

// cameraRight returns the camera "right" (+X) direction at position angle θ.
func cameraRight(raDeg, decDeg, thetaDeg float64) [3]float64 {
	return cameraUp(raDeg, decDeg, thetaDeg+90)
}

func dot(a, b [3]float64) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

func scale(a [3]float64, s float64) [3]float64 {
	return [3]float64{a[0] * s, a[1] * s, a[2] * s}
}

func add(a, b [3]float64) [3]float64 {
	return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
}

func normalize(a [3]float64) [3]float64 {
	n := math.Sqrt(dot(a, a))
	return [3]float64{a[0] / n, a[1] / n, a[2] / n}
}

// Transform expresses the guide-axis direction in the main telescope's instrument
// frame at calibration. mainPA is the main telescope's solved position angle in
// degrees; the RA/Dec inputs are J2000 degrees.
func Transform(mainRA, mainDec, mainPA, guideRA, guideDec float64) Offset {
	m := pointing(mainRA, mainDec)
	g := pointing(guideRA, guideDec)
	return Offset{
		Dx: dot(g, cameraRight(mainRA, mainDec, mainPA)),
		Dy: dot(g, cameraUp(mainRA, mainDec, mainPA)),
		Dz: dot(g, m),
	}
}

// Adjust reconstructs the guidescope pointing (RA, Dec in degrees, J2000) so the
// main telescope centres on the target when its instrument roll is thetaDest
// (degrees). It rebuilds the destination instrument basis and applies the stored
// direction exactly.
func Adjust(o Offset, targetRA, targetDec, thetaDest float64) (raDeg, decDeg float64) {
	t := pointing(targetRA, targetDec)
	x := cameraRight(targetRA, targetDec, thetaDest)
	y := cameraUp(targetRA, targetDec, thetaDest)
	g := add(add(scale(x, o.Dx), scale(y, o.Dy)), scale(t, o.Dz))
	g = normalize(g)
	return fromPointing(g)
}

// fromPointing converts a unit pointing vector to RA/Dec in degrees, with RA
// wrapped to [0, 360).
func fromPointing(p [3]float64) (raDeg, decDeg float64) {
	decDeg = math.Asin(clamp(p[2], -1, 1)) * radToDeg
	raDeg = math.Atan2(p[1], p[0]) * radToDeg
	if raDeg < 0 {
		raDeg += 360
	}
	return raDeg, decDeg
}

// angularOffsetDeg is the angular separation between the guide and main axes,
// from the stored dz (= cos of the angle).
func angularOffsetDeg(o Offset) float64 {
	return math.Acos(clamp(o.Dz, -1, 1)) * radToDeg
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// validCoord reports whether equatorial coordinates in degrees are finite and in
// range (RA ∈ [0, 360), DEC ∈ [-90, 90]).
func validCoord(raDeg, decDeg float64) bool {
	return isFinite(raDeg) && raDeg >= 0 && raDeg < 360 &&
		isFinite(decDeg) && decDeg >= -90 && decDeg <= 90
}
