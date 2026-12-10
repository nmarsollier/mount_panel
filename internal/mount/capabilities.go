package mount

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
// exposes, ordered slowest to fastest, filtered to the firmware-reported manual
// capability. The joystick uses this list directly.
func (m *Mount) MoveAxisSpeeds() ([]float64, error) {
	caps, err := m.capsForRead()
	if err != nil {
		return nil, err
	}
	maxManual := caps.Caps.MaxManualDps
	out := make([]float64, 0, len(moveAxisPresets))
	for _, p := range moveAxisPresets {
		if p <= maxManual {
			out = append(out, p)
		}
	}
	return out, nil
}

// MoveAxisMax returns the firmware-reported static effective manual capability
// (deg/s), the authoritative AxisRates maximum (E163). The firmware owns the
// mechanical computation; the gateway does not mirror or clamp it.
func (m *Mount) MoveAxisMax() (float64, error) {
	caps, err := m.capsForRead()
	if err != nil {
		return 0, err
	}
	return caps.Caps.MaxManualDps, nil
}
