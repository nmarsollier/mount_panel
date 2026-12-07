package mount

// Astronomical tracking rates — the gateway maps a fixed tracking mode to the signed
// RA angular velocity the firmware executes. The rate is positive (westward, following
// the sky's apparent motion) for both mount geometries and both hemispheres; DEC
// velocity is always 0 for these fixed rates. The electrical DIR polarity is
// firmware-owned. Ported from the firmware tracking-speed constants (motors.h).

const (
	// TrackingMode selects a fixed astronomical tracking rate (matches ASCOM DriveRates).
	TrackingModeSidereal = 0
	TrackingModeLunar    = 1
	TrackingModeSolar    = 2

	lunarTrackingDps = 0.004025576
	solarTrackingDps = 0.004166667
)

// trackingRaRateDps returns the signed RA tracking angular rate (deg/s) for a fixed
// tracking mode. It reuses siderealDps (defined in geometry.go) as the shared
// sidereal-rate constant. Unknown modes return the sidereal rate.
func trackingRaRateDps(mode int) float64 {
	switch mode {
	case TrackingModeLunar:
		return lunarTrackingDps
	case TrackingModeSolar:
		return solarTrackingDps
	default:
		return siderealDps
	}
}
