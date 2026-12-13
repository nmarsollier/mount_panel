package eaf

import "errors"

// ErrUnavailable reports that the focuser's temperature sensor has no valid
// reading (temp_valid=false), so no temperature can be published. It mirrors
// fan.ErrUnavailable and amb.ErrUnavailable: the Alpaca layer maps it to an
// unavailable-reading error, never to a fabricated value.
var ErrUnavailable = errors.New("focuser temperature unavailable")

// Temperature returns the focuser temperature in Celsius, read from the DS18B20
// field of the shared STATE snapshot. The firmware's temp_valid flag is
// authoritative, never the value: a valid 0 °C reading is distinguishable from
// an unavailable measurement (the placeholder 0.00 is not a measurement). It
// does not perform a dedicated serial read — the temperature rides the STATE
// snapshot the model already caches.
func (e *EAF) Temperature() (float64, error) {
	s, err := e.state(uiFreshness)
	if err != nil {
		return 0, err
	}
	if !s.TempValid {
		return 0, ErrUnavailable
	}
	return s.TempC, nil
}
