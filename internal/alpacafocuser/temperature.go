package alpacafocuser

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/fan"
)

// The focuser publishes the ASCOM Temperature for temperature-compensated focus
// as the average of the valid temperatures the system exposes: the ambient
// SHT31 (amb module), the primary-mirror DS18B20 (fan module) and the focuser
// DS18B20 (eaf module, PROTO01 v3). Only valid readings participate, each with
// equal weight, and the result is divided by the count of valid sources — never
// by the total number of sources, so an unavailable reading is not silently
// turned into zero. When none of the three has a valid reading there is no
// temperature to publish.

// errNoTemperature reports that none of the temperature sources produced a
// reading, so the focuser has no temperature to publish.
var errNoTemperature = errors.New("no temperature sensor available")

// reportedTemperature returns the focuser temperature in Celsius: the average of
// the currently valid temperatures across the ambient, mirror and focuser
// sensors.
func reportedTemperature() (float64, error) {
	var sum float64
	var count int

	if v, err := amb.Get().AmbientTemperature(); err == nil {
		sum += v
		count++
	}
	if v, err := fan.Get().MirrorTemperature(); err == nil {
		sum += v
		count++
	}
	if v, err := eaf.Get().Temperature(); err == nil {
		sum += v
		count++
	}

	if count == 0 {
		return 0, errNoTemperature
	}
	return sum / float64(count), nil
}
