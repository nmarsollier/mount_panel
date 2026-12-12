package mount

import "math"

// syncRotation is the gateway-owned single-point astronomical correction: a
// shortest-arc rotation of the celestial sphere expressed in the hour-angle
// (Earth-fixed) frame (AST01, R01/R08/R09). It carries the mechanical-derived
// direction onto the operator-supplied reference direction; the inverse rotation is
// applied during GOTO planning. A nil *syncRotation means "no correction" (identity).
//
// The correction is a local pointing approximation: exact at the reference
// direction, mathematically invertible, and time-consistent in the Earth frame, but
// it is not a globally exact physical calibration (R08).
type syncRotation struct {
	axisX, axisY, axisZ float64 // unit rotation axis in the hour-angle frame
	angleRad            float64 // rotation angle in (0, π)
	identity            bool    // true when the correction is the identity rotation
}

// syncAxisEps is the cross-product magnitude below which two directions are treated
// as collinear (identical or antipodal). It is far below the smallest meaningful
// pointing correction, so a real sub-arcsecond correction is never mistaken for
// identity and a 180° correction is never mistaken for a small rotation.
const syncAxisEps = 1e-12

// computeSyncRotation builds the shortest-arc correction rotation that carries the
// uncorrected mechanical-derived direction (raM hours, decM degrees) onto the
// supplied true-sky reference (raR hours, decR degrees), both evaluated at the given
// local sidereal time (hours). ok is false when the input is non-finite or the two
// directions are antipodal (an ambiguous 180° correction, rejected without a
// reference). Identical directions yield the identity rotation.
func computeSyncRotation(raM, decM, raR, decR, lst float64) (*syncRotation, bool) {
	if !isFinite(raM) || !isFinite(decM) || !isFinite(raR) || !isFinite(decR) ||
		decM < -90 || decM > 90 || decR < -90 || decR > 90 {
		return nil, false
	}
	haM := 15.0 * (lst - raM)
	haR := 15.0 * (lst - raR)
	xm, ym, zm := hadecToVec(haM, decM)
	xr, yr, zr := hadecToVec(haR, decR)
	cx := ym*zr - zm*yr
	cy := zm*xr - xm*zr
	cz := xm*yr - ym*xr
	s := math.Hypot(cx, math.Hypot(cy, cz))
	dot := xm*xr + ym*yr + zm*zr
	if s < syncAxisEps {
		if dot > 0 {
			return &syncRotation{identity: true}, true
		}
		return nil, false // antipodal
	}
	return &syncRotation{
		axisX:    cx / s,
		axisY:    cy / s,
		axisZ:    cz / s,
		angleRad: math.Atan2(s, dot),
	}, true
}

// hadecToVec embeds an hour-angle/declination direction (degrees) into ℝ³.
func hadecToVec(haDeg, decDeg float64) (x, y, z float64) {
	ha := degToRad(haDeg)
	dec := degToRad(decDeg)
	return math.Cos(dec) * math.Cos(ha), math.Cos(dec) * math.Sin(ha), math.Sin(dec)
}

// vecToHaDec recovers an hour-angle/declination direction (degrees) from ℝ³.
// Declination uses atan2(z, hypot(x, y)), which is numerically stable at the poles
// and requires no clamping (a valid rotation maps directions onto directions, so
// declination is always within [-90, 90] — R08/R15).
func vecToHaDec(x, y, z float64) (haDeg, decDeg float64) {
	return radToDeg(math.Atan2(y, x)), radToDeg(math.Atan2(z, math.Hypot(x, y)))
}

// rotateHADec applies the correction (or its inverse) to an hour-angle/declination
// direction (degrees) via the Rodrigues rotation formula. inverse=true applies R⁻¹.
func rotateHADec(r *syncRotation, haDeg, decDeg float64, inverse bool) (float64, float64) {
	if r == nil || r.identity {
		return haDeg, decDeg
	}
	x, y, z := hadecToVec(haDeg, decDeg)
	x, y, z = rotateVec(r, x, y, z, inverse)
	return vecToHaDec(x, y, z)
}

// rotateVec rotates a unit vector by the correction rotation (or its inverse).
func rotateVec(r *syncRotation, x, y, z float64, inverse bool) (float64, float64, float64) {
	theta := r.angleRad
	if inverse {
		theta = -theta
	}
	c := math.Cos(theta)
	s := math.Sin(theta)
	wx, wy, wz := r.axisX, r.axisY, r.axisZ
	dot := wx*x + wy*y + wz*z
	k := 1 - c
	return x*c + (wy*z-wz*y)*s + wx*dot*k,
		y*c + (wz*x-wx*z)*s + wy*dot*k,
		z*c + (wx*y-wy*x)*s + wz*dot*k
}

// applySyncForward rotates an uncorrected equatorial direction (derived from the
// mechanical axes) onto the corrected sky, in the hour-angle frame at the given
// local sidereal time (hours).
func applySyncForward(eq EquatorialCoordinates, r *syncRotation, lst float64) EquatorialCoordinates {
	if r == nil || r.identity {
		return eq
	}
	haDeg := 15.0 * (lst - eq.RaHours)
	haDeg, decDeg := rotateHADec(r, haDeg, eq.DecDeg, false)
	return EquatorialCoordinates{RaHours: normalizeHours(lst - haDeg/15.0), DecDeg: decDeg}
}
