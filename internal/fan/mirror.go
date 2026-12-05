package fan

import "errors"

// ErrUnavailable reports that the requested reading has no valid value because
// its sensor is absent or has no valid reading. The Alpaca Switch channel
// surfaces it as NotConnected (1027), never as a fabricated reading (FAN spec
// §6.2.1).
var ErrUnavailable = errors.New("fan reading unavailable")

// MirrorTemperature returns the primary-mirror temperature in Celsius. The
// mirror validity flag is authoritative, never the value: a valid 0 °C reading
// is distinguishable from an unavailable measurement.
func (f *Fan) MirrorTemperature() (float64, error) {
	s, err := f.fetchState()
	if err != nil {
		return 0, err
	}
	if !s.MirrorValid {
		return 0, ErrUnavailable
	}
	return s.MirrorC, nil
}
