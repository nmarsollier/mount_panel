package mount

// moveAxisPresets is the gateway-owned manual-speed ladder (deg/s), ordered slowest
// to fastest: the sidereal multiples (2x/8x/32x/128x/256x/512x/1024x/2048x/4096x
// sidereal, derived from the gateway-owned sidereal rate D34/E485) plus the fixed
// 2/2.5/3/3.5/4 deg/s rates. The former firmware presets are no longer on the wire.
var moveAxisPresets = []float64{
	siderealDps * 2,
	siderealDps * 8,
	siderealDps * 32,
	siderealDps * 128,
	siderealDps * 256,
	2,
	siderealDps * 512,
	2.5,
	3,
	3.5,
	4,
	siderealDps * 1024,
	siderealDps * 2048,
	siderealDps * 4096,
}

// MoveAxisSpeeds returns the discrete MoveAxis speed ladder (deg/s) the mount
// exposes, ordered slowest to fastest, filtered to the firmware-reported High
// velocity capability (the effective MoveAxis ceiling). The joystick uses this
// list directly.
func (m *Mount) MoveAxisSpeeds() ([]float64, error) {
	caps, err := m.capsForRead()
	if err != nil {
		return nil, err
	}
	highVelocity := caps.Caps.HighVelocityDps
	out := make([]float64, 0, len(moveAxisPresets))
	for _, p := range moveAxisPresets {
		if p <= highVelocity {
			out = append(out, p)
		}
	}
	return out, nil
}

// MoveAxisMax returns the firmware-reported effective High velocity capability
// (deg/s), the authoritative MoveAxis and finite-Slew maximum (D38). The firmware
// owns the mechanical computation; the gateway does not mirror or clamp it.
func (m *Mount) MoveAxisMax() (float64, error) {
	caps, err := m.capsForRead()
	if err != nil {
		return 0, err
	}
	return caps.Caps.HighVelocityDps, nil
}
