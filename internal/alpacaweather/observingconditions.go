package alpacaweather

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
)

// getHumidity returns the ambient relative humidity in percent.
func getHumidity(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := amb.Get().Humidity()
	if err != nil {
		writeEnvironmentError(c, err, cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

// getDewPoint returns the dew point in Celsius.
func getDewPoint(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := amb.Get().DewPoint()
	if err != nil {
		writeEnvironmentError(c, err, cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

// getTemperature returns the ambient temperature in Celsius.
func getTemperature(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := amb.Get().AmbientTemperature()
	if err != nil {
		writeEnvironmentError(c, err, cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

// getAveragePeriod returns the averaging window in hours. The AMB firmware
// delivers instantaneous readings only, so the value is always 0.0 (the
// IObservingConditionsV2 requirement for an instantaneous device).
func getAveragePeriod(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteFloat(c, 0, cid, stx)
}

// putAveragePeriod accepts only 0.0 (instantaneous). Any other value requests an
// averaging behaviour the device does not implement and is rejected as an
// invalid value (ALP31) — the property is never stored while leaving the
// acquisition behaviour unchanged.
func putAveragePeriod(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	v, ok := alpaca.ParamFloat(c, "AveragePeriod")
	if !ok || v != 0 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "AveragePeriod must be 0 (instantaneous only)", cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putRefresh is not implemented (ALP33/R03): the AMB firmware acquires the SHT31
// on its own 200 ms cadence and exposes no on-demand refresh command, so a gateway
// round-trip cannot force a physical acquisition. IObservingConditionsV2 Refresh is
// optional and permits MethodNotImplemented, so the unsupported-operation response
// is returned rather than a fictitious "refreshed" success.
func putRefresh(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Refresh not supported", cid, stx)
}

// sensorName returns the lower-cased SensorName parameter.
func sensorName(c *gin.Context) string {
	return strings.ToLower(alpaca.Param(c, "SensorName"))
}

// isImplementedSensor reports whether the name is an implemented environmental
// measurement (temperature, humidity or dew point).
func isImplementedSensor(name string) bool {
	return name == "temperature" || name == "humidity" || name == "dewpoint"
}

// isStandardSensor reports whether the name is a valid IObservingConditionsV2
// measurement property (implemented or not). AveragePeriod is a configuration
// property, not a sensor, so it is intentionally excluded.
func isStandardSensor(name string) bool {
	switch name {
	case "cloudcover", "dewpoint", "humidity", "pressure", "rainrate",
		"skybrightness", "skyquality", "skytemperature", "starfwhm",
		"temperature", "winddirection", "windgust", "windspeed":
		return true
	default:
		return false
	}
}

// getSensorDescription returns a description per implemented property.
func getSensorDescription(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	name := sensorName(c)
	switch name {
	case "temperature":
		alpaca.WriteString(c, "Ambient temperature (SHT31)", cid, stx)
	case "humidity":
		alpaca.WriteString(c, "Relative humidity (SHT31)", cid, stx)
	case "dewpoint":
		alpaca.WriteString(c, "Dew point, calculated by firmware", cid, stx)
	default:
		if isStandardSensor(name) {
			alpaca.WriteError(c, alpaca.ErrNotImplemented, "Not implemented", cid, stx)
			return
		}
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Unknown SensorName", cid, stx)
	}
}

// getTimeSinceLastUpdate returns seconds since the last valid sample (ALP32). An
// empty SensorName means "any sensor"; an implemented sensor that currently has
// no valid reading reports a negative value; an unimplemented standard sensor is
// NotImplemented; a missing or unknown name is InvalidValue.
func getTimeSinceLastUpdate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	raw, present := alpaca.ParamRaw(c, "SensorName")
	name := strings.ToLower(raw)
	switch {
	case present && name == "":
		// empty SensorName = "any sensor"
	case isImplementedSensor(name):
		// implemented sensor
	case isStandardSensor(name):
		alpaca.WriteError(c, alpaca.ErrNotImplemented, "Not implemented", cid, stx)
		return
	default:
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Unknown SensorName", cid, stx)
		return
	}

	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	age, err := amb.Get().EnvironmentAge()
	if err != nil {
		writeEnvironmentError(c, err, cid, stx)
		return
	}
	valid := false
	switch name {
	case "temperature":
		valid = age.TemperatureValid
	case "humidity":
		valid = age.HumidityValid
	case "dewpoint":
		valid = age.DewPointValid
	default: // empty SensorName: any valid reading
		valid = age.TemperatureValid || age.HumidityValid || age.DewPointValid
	}
	if !valid {
		alpaca.WriteFloat(c, -1, cid, stx) // no valid value currently available
		return
	}
	alpaca.WriteFloat(c, age.Age.Seconds(), cid, stx)
}
