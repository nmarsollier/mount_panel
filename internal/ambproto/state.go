package ambproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// DeviceResponse is the STATE_DEVICE snapshot: device-level health and boot
// identity (AMB spec §5.1). Health/SensorHealth are the mapped "ok"/"fault"
// strings; ResetReason is the mapped reset category; BootID is the decimal u32.
type DeviceResponse struct {
	Health       string
	SensorHealth string
	ResetReason  string
	BootID       uint32
}

// EnvironmentResponse is the STATE_ENVIRONMENT snapshot (AMB spec §5.2). A nil
// measurement means its sensor is absent/faulted or, for DewPointC, that the
// computed value is non-finite — the error/valid flags are authoritative, never
// the padding value.
type EnvironmentResponse struct {
	Error       *string // nil | "SENSOR_ABSENT" | "SENSOR_FAULT"
	DewValid    bool
	AmbientC    *float64 // valid when Error == nil
	HumidityPct *float64 // valid when Error == nil
	DewPointC   *float64 // valid when DewValid
}

// VibrationResponse is the STATE_VIBRATION snapshot (AMB spec §5.3), a
// read-and-reset command. Acceleration RMS/peak are in milli-g and velocity
// RMS/peak in µm/s, plus the ISO 10816-1 zone. A nil metric means the
// accelerometer is absent/faulted or no samples accumulated since the previous
// read; a valid zero stays distinguishable from unavailable.
type VibrationResponse struct {
	Error          *string // nil | "SENSOR_ABSENT" | "SENSOR_FAULT"
	Valid          bool
	SampleRateHz   *uint32 // valid when Valid
	RmsX           *float64
	RmsY           *float64
	RmsZ           *float64
	RmsTotal       *float64
	AccelPeakX     *float64
	AccelPeakY     *float64
	AccelPeakZ     *float64
	AccelPeakTotal *float64
	VelRmsX        *float64
	VelRmsY        *float64
	VelRmsZ        *float64
	VelRmsTotal    *float64
	VelPeakX       *float64
	VelPeakY       *float64
	VelPeakZ       *float64
	VelPeakTotal   *float64
	IsoZone        *string // "A".."D", valid when Valid
}

// OrientationResponse is the STATE_ORIENTATION snapshot (AMB spec §5.4): the
// pitch/roll tilt angles (degrees) and the gravity vector (g). A nil metric
// means the accelerometer is absent/faulted.
type OrientationResponse struct {
	Error    *string // nil | "SENSOR_ABSENT" | "SENSOR_FAULT"
	PitchDeg *float64
	RollDeg  *float64
	AxG      *float64
	AyG      *float64
	AzG      *float64
}

// StateDevice asks the amb for its device snapshot.
func (c *Client) StateDevice() (*DeviceResponse, error) {
	_, out, err := c.request(context.Background(), CmdStateDevice, nil, c.parseDevice)
	if err != nil {
		return nil, err
	}
	return out.(*DeviceResponse), nil
}

// StateEnvironment asks the amb for the ambient environment snapshot.
func (c *Client) StateEnvironment() (*EnvironmentResponse, error) {
	_, out, err := c.request(context.Background(), CmdStateEnvironment, nil, c.parseEnvironment)
	if err != nil {
		return nil, err
	}
	return out.(*EnvironmentResponse), nil
}

// StateVibration asks the amb for the vibration snapshot (read-and-reset).
func (c *Client) StateVibration() (*VibrationResponse, error) {
	_, out, err := c.request(context.Background(), CmdStateVibration, nil, c.parseVibration)
	if err != nil {
		return nil, err
	}
	return out.(*VibrationResponse), nil
}

// StateOrientation asks the amb for the current tilt and gravity vector.
func (c *Client) StateOrientation() (*OrientationResponse, error) {
	_, out, err := c.request(context.Background(), CmdStateOrientation, nil, c.parseOrientation)
	if err != nil {
		return nil, err
	}
	return out.(*OrientationResponse), nil
}

// parseDevice parses the STATE_DEVICE success fields.
func (c *Client) parseDevice(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	d := &DeviceResponse{
		Health:       ps.health(f[0], "health"),
		SensorHealth: ps.health(f[1], "sensor_health"),
		ResetReason:  ps.resetReason(f[2]),
		BootID:       ps.U32(f[3], "boot_id"),
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return d, nil
}

// parseEnvironment parses the STATE_ENVIRONMENT success fields, enforcing the
// §5.2 valid/invalid combinations and mapping padding to nil.
func (c *Client) parseEnvironment(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	errPtr := ps.sensorError(f[0])
	dewValid := ps.Bool(f[1], "dew_valid")
	// Ambient and humidity carry the exact §9 wire ranges; the dew point range is
	// an approximate Magnus bound (§9 "≈") and is deliberately not enforced.
	ambient := ps.rangeF(f[2], "ambient_c", minAmbientC, maxAmbientC, decEnv)
	humidity := ps.rangeF(f[3], "humidity_pct", minHumidity, maxHumidity, decEnv)
	dew := ps.fDec(f[4], "dew_point_c", decEnv)

	if ps.Err() == nil {
		faulted := errPtr != nil
		if faulted && dewValid {
			ps.Fail("dew_valid=1 with error")
		}
		if faulted {
			// All numeric fields are the 0.00 padding when the sensor is
			// absent/faulted.
			if ambient != 0 || humidity != 0 || dew != 0 {
				ps.Fail("non-padding value with sensor error")
			}
		} else if !dewValid {
			// Dew point is non-finite; the field must be the 0.00 padding while
			// ambient/humidity stay valid.
			if dew != 0 {
				ps.Fail("non-padding dew point with dew_valid=0")
			}
		}
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}

	e := &EnvironmentResponse{Error: errPtr, DewValid: dewValid}
	if errPtr == nil {
		e.AmbientC = &ambient
		e.HumidityPct = &humidity
	}
	if dewValid {
		e.DewPointC = &dew
	}
	return e, nil
}

// parseVibration parses the STATE_VIBRATION success fields, enforcing the §5.3
// valid/invalid combinations and mapping padding to nil.
func (c *Client) parseVibration(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	errPtr := ps.sensorError(f[0])
	valid := ps.Bool(f[1], "valid")
	sampleRate := ps.U32(f[2], "sample_rate_hz")
	rmsX := ps.nonNeg(f[3], "rms_x", decMeasure)
	rmsY := ps.nonNeg(f[4], "rms_y", decMeasure)
	rmsZ := ps.nonNeg(f[5], "rms_z", decMeasure)
	rmsTotal := ps.nonNeg(f[6], "rms_total", decMeasure)
	accelPeakX := ps.nonNeg(f[7], "accel_peak_x", decMeasure)
	accelPeakY := ps.nonNeg(f[8], "accel_peak_y", decMeasure)
	accelPeakZ := ps.nonNeg(f[9], "accel_peak_z", decMeasure)
	accelPeakTotal := ps.nonNeg(f[10], "accel_peak_total", decMeasure)
	velRmsX := ps.nonNeg(f[11], "vel_rms_x", decMeasure)
	velRmsY := ps.nonNeg(f[12], "vel_rms_y", decMeasure)
	velRmsZ := ps.nonNeg(f[13], "vel_rms_z", decMeasure)
	velRmsTotal := ps.nonNeg(f[14], "vel_rms_total", decMeasure)
	velPeakX := ps.nonNeg(f[15], "vel_peak_x", decMeasure)
	velPeakY := ps.nonNeg(f[16], "vel_peak_y", decMeasure)
	velPeakZ := ps.nonNeg(f[17], "vel_peak_z", decMeasure)
	velPeakTotal := ps.nonNeg(f[18], "vel_peak_total", decMeasure)
	isoZone := ps.isoZoneValue(f[19])

	if ps.Err() == nil {
		if errPtr != nil && valid {
			ps.Fail("valid=1 with error")
		}
		if valid {
			// The normative sample rate of a valid reading is VIB_SAMPLE_RATE_HZ
			// (AMB spec §5.3).
			if sampleRate != vibSampleRate {
				ps.Fail("sample_rate_hz %d != %d", sampleRate, vibSampleRate)
			}
		} else {
			// Every numeric field is the 0 padding when no samples accumulated
			// or the sensor is absent/faulted; iso_zone is the 0 padding.
			if sampleRate != 0 ||
				rmsX != 0 || rmsY != 0 || rmsZ != 0 || rmsTotal != 0 ||
				accelPeakX != 0 || accelPeakY != 0 || accelPeakZ != 0 || accelPeakTotal != 0 ||
				velRmsX != 0 || velRmsY != 0 || velRmsZ != 0 || velRmsTotal != 0 ||
				velPeakX != 0 || velPeakY != 0 || velPeakZ != 0 || velPeakTotal != 0 ||
				isoZone != 0 {
				ps.Fail("non-padding value with valid=0")
			}
		}
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}

	v := &VibrationResponse{Error: errPtr, Valid: valid}
	if valid {
		v.SampleRateHz = &sampleRate
		v.RmsX = &rmsX
		v.RmsY = &rmsY
		v.RmsZ = &rmsZ
		v.RmsTotal = &rmsTotal
		v.AccelPeakX = &accelPeakX
		v.AccelPeakY = &accelPeakY
		v.AccelPeakZ = &accelPeakZ
		v.AccelPeakTotal = &accelPeakTotal
		v.VelRmsX = &velRmsX
		v.VelRmsY = &velRmsY
		v.VelRmsZ = &velRmsZ
		v.VelRmsTotal = &velRmsTotal
		v.VelPeakX = &velPeakX
		v.VelPeakY = &velPeakY
		v.VelPeakZ = &velPeakZ
		v.VelPeakTotal = &velPeakTotal
		v.IsoZone = stringPtr(isoZoneNames[isoZone])
	}
	return v, nil
}

// parseOrientation parses the STATE_ORIENTATION success fields, enforcing the
// §5.4 absent/fault padding and mapping it to nil.
func (c *Client) parseOrientation(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	errPtr := ps.sensorError(f[0])
	pitch := ps.rangeF(f[1], "pitch_deg", minPitchRoll, maxPitchRoll, decEnv)
	roll := ps.rangeF(f[2], "roll_deg", minPitchRoll, maxPitchRoll, decEnv)
	ax := ps.rangeF(f[3], "ax_g", minGravityG, maxGravityG, decMeasure)
	ay := ps.rangeF(f[4], "ay_g", minGravityG, maxGravityG, decMeasure)
	az := ps.rangeF(f[5], "az_g", minGravityG, maxGravityG, decMeasure)

	if ps.Err() == nil && errPtr != nil {
		// All numeric fields are the 0 padding when the sensor is absent/faulted.
		if pitch != 0 || roll != 0 || ax != 0 || ay != 0 || az != 0 {
			ps.Fail("non-padding value with sensor error")
		}
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}

	o := &OrientationResponse{Error: errPtr}
	if errPtr == nil {
		o.PitchDeg = &pitch
		o.RollDeg = &roll
		o.AxG = &ax
		o.AyG = &ay
		o.AzG = &az
	}
	return o, nil
}
