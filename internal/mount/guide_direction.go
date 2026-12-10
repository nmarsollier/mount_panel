package mount

import "math"

// Astronomical guide-direction translation — maps an astronomical guide direction to
// the mechanical axis and signed angular correction velocity. Ported from
// mount_pulse_guide.c, independent of motor direction-pin configuration, reduction,
// MRES or pulse generation. Guide rates are gateway-owned angular quantities; firmware
// owns correction timing and execution.

const (
	GuideNorth = 0
	GuideSouth = 1
	GuideEast  = 2
	GuideWest  = 3
)

// guideDirectionCorrection returns the mechanical axis (0 = RA, 1 = DEC) and signed
// angular correction velocity (deg/s) for a guide pulse toward `direction`, given the
// per-axis guide rates and the current geometry/latitude/DEC-axis position.
//
// Sign conventions (matching mount_pulse_guide.c):
//   - East = −mechanical RA, West = +mechanical RA.
//   - German: North = +mechanical DEC on the east side (dec_axis ≥ 0), −DEC on the west
//     side (dec_axis < 0).
//   - Fork: the DEC sign is the derivative dδ/dD = −p·sign(sin D), p = +1 north / −1 south.
func guideDirectionCorrection(geometry int, latDeg, decAxisDeg, raRateDps, decRateDps float64, direction int) (axis int, velocityDps float64, ok bool) {
	switch direction {
	case GuideEast:
		return 0, -raRateDps, true
	case GuideWest:
		return 0, raRateDps, true
	case GuideNorth, GuideSouth:
		northSign := 1.0
		if geometry == GeometryFork {
			p := 1.0
			if latDeg <= 0 {
				p = -1.0
			}
			sD := math.Sin(decAxisDeg * math.Pi / 180.0)
			signSD := 1.0
			if sD < 0 {
				signSD = -1.0
			}
			northSign = signSD * (-p)
		} else if pierSideFromDecAxis(GeometryGerman, decAxisDeg) == pierSideWest {
			northSign = -1.0
		}
		offset := decRateDps * northSign
		if direction == GuideSouth {
			offset = -offset
		}
		return 1, offset, true
	default:
		return 0, 0, false
	}
}
