package mount

import "math"

// moveAxisMaxDps mirrors the firmware's global MoveAxis functional ceiling
// (MOTORS_MOVE_AXIS_MAX_DPS). It is a global experimental value, not a per-profile
// capability, and is not carried by v3 CAPS. The advertised ceiling is
// min(moveAxisMaxDps, max_continuous_dps).
const moveAxisMaxDps = 2.0

// moveAxisPresets is the gateway-owned manual-speed ladder (2x/8x/32x/128x/256x
// sidereal), derived from the gateway-owned sidereal rate (D34/E485). The former
// firmware presets are no longer on the wire.
var moveAxisPresets = []float64{
	siderealDps * 2,
	siderealDps * 8,
	siderealDps * 32,
	siderealDps * 128,
	siderealDps * 256,
}

// MoveAxisSpeeds returns the discrete MoveAxis speed ladder (deg/s) the mount
// exposes, ordered slowest to fastest. The joystick uses this list directly.
func (m *Mount) MoveAxisSpeeds() ([]float64, error) {
	if _, err := m.capsForRead(); err != nil {
		return nil, err
	}
	return moveAxisPresets, nil
}

// MinMoveAxisSpeed returns the slowest MoveAxis speed in deg/s.
func (m *Mount) MinMoveAxisSpeed() (float64, error) {
	if _, err := m.capsForRead(); err != nil {
		return 0, err
	}
	return moveAxisPresets[0], nil
}

// MaxMoveAxisSpeed returns the fastest MoveAxis speed in deg/s.
func (m *Mount) MaxMoveAxisSpeed() (float64, error) {
	if _, err := m.capsForRead(); err != nil {
		return 0, err
	}
	return moveAxisPresets[len(moveAxisPresets)-1], nil
}

// MoveAxisMax returns the continuous MoveAxis functional limit (deg/s), the
// authoritative AxisRates maximum (E163). It is the firmware's MoveAxis ceiling,
// never the profile continuous ceiling.
func (m *Mount) MoveAxisMax() (float64, error) {
	caps, err := m.capsForRead()
	if err != nil {
		return 0, err
	}
	return math.Min(moveAxisMaxDps, caps.Caps.MaxContinuousDps), nil
}
