package amb

import "errors"

// ErrUnavailable reports that the requested reading has no valid value because
// its sensor is absent or faulted. Alpaca handlers map it to ErrorNumber 1024
// (not implemented) instead of a fabricated reading.
var ErrUnavailable = errors.New("environment reading unavailable")

// Humidity returns the ambient relative humidity in percent.
func (t *Amb) Humidity() (float64, error) {
	snap, err := t.fetchEnvironment(fixedFreshness)
	if err != nil {
		return 0, err
	}
	if snap.Value.HumidityPct == nil {
		return 0, ErrUnavailable
	}
	return *snap.Value.HumidityPct, nil
}

// DewPoint returns the dew point in Celsius.
func (t *Amb) DewPoint() (float64, error) {
	snap, err := t.fetchEnvironment(fixedFreshness)
	if err != nil {
		return 0, err
	}
	if snap.Value.DewPointC == nil {
		return 0, ErrUnavailable
	}
	return *snap.Value.DewPointC, nil
}

// AmbientTemperature returns the ambient temperature in Celsius.
func (t *Amb) AmbientTemperature() (float64, error) {
	snap, err := t.fetchEnvironment(fixedFreshness)
	if err != nil {
		return 0, err
	}
	if snap.Value.AmbientC == nil {
		return 0, ErrUnavailable
	}
	return *snap.Value.AmbientC, nil
}
