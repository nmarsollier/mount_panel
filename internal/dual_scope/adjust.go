package dual_scope

import "errors"

// AdjustTarget computes the original vs adjusted guidescope coordinates for a
// target (J2000 degrees) from the calibration. flipped applies the 180°
// meridian-flip rotation; the caller determines it (via the mount planner) and
// reports its reliability separately in FlipKnown.
func AdjustTarget(cal Calibration, raDeg, decDeg float64, flipped bool) (Adjustment, error) {
	if !validCoord(raDeg, decDeg) {
		return Adjustment{}, errors.New("dual_scope: target coordinates out of range")
	}
	theta := cal.ThetaM
	if flipped {
		theta += 180
	}
	adjRA, adjDec := Adjust(cal.Offset, raDeg, decDeg, theta)
	return Adjustment{
		OriginalRA:  raDeg,
		OriginalDec: decDeg,
		AdjustedRA:  adjRA,
		AdjustedDec: adjDec,
		Offset:      cal.Offset,
		Flipped:     flipped,
	}, nil
}
