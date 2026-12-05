package ambproto

import (
	"fmt"
	"strings"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// Normative measurement bounds (AMB spec §9). These are exact wire-domain
// constraints, distinct from the approximate DSP/serialization-size bounds that
// are not used as rejection thresholds.
const (
	minAmbientC  = -45.0
	maxAmbientC  = 130.0
	minHumidity  = 0.0
	maxHumidity  = 100.0
	minPitchRoll = -90.0
	maxPitchRoll = 90.0
	minGravityG  = -2.0
	maxGravityG  = 1.996

	// vibSampleRate is the normative sample rate of a valid vibration reading
	// (AMB spec §5.3: VIB_SAMPLE_RATE_HZ = 100).
	vibSampleRate = 100
)

// Serialization precision (AMB spec §11). A field with more fractional digits
// than its documented precision is malformed; fewer is accepted (the firmware
// always emits the full precision, but "fewer" is not a wire violation).
const (
	decEnv     = 2 // ambient_c, humidity_pct, dew_point_c, pitch_deg, roll_deg
	decMeasure = 3 // rms_*, accel_peak_*, vel_*, ax_g, ay_g, az_g
)

// parseState accumulates the first parse error; the caller checks it once after
// parsing every field of a response. It reuses the shared numeric grammar in
// internal/proto and adds only the amb-specific enum lookups, range/precision
// checks and the nil mapping for the sensor `error` field.
type parseState struct {
	err error
}

func (p *parseState) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf(format, args...)
	}
}

func (p *parseState) u32(s, what string) uint32 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 32)
	if err != nil {
		p.fail("%s: %v", what, err)
		return 0
	}
	return uint32(v)
}

func (p *parseState) f(s, what string) float64 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictFloat(s)
	if err != nil {
		p.fail("%s: %v", what, err)
		return 0
	}
	return v
}

// fDec parses a finite float and enforces at most dec fractional digits (the
// documented serialization precision).
func (p *parseState) fDec(s, what string, dec int) float64 {
	v := p.f(s, what)
	if p.err != nil {
		return 0
	}
	if decimals(s) > dec {
		p.fail("%s %q has more than %d decimals", what, s, dec)
	}
	return v
}

// rangeF parses a finite float, enforces at most dec fractional digits and a
// closed range.
func (p *parseState) rangeF(s, what string, min, max float64, dec int) float64 {
	v := p.fDec(s, what, dec)
	if p.err != nil {
		return 0
	}
	if v < min || v > max {
		p.fail("%s %v outside [%v,%v]", what, v, min, max)
	}
	return v
}

// nonNeg parses a finite float, enforces at most dec fractional digits and a
// non-negative value (RMS and peak magnitudes are non-negative by construction).
func (p *parseState) nonNeg(s, what string, dec int) float64 {
	v := p.fDec(s, what, dec)
	if p.err != nil {
		return 0
	}
	if v < 0 {
		p.fail("%s %v is negative", what, v)
	}
	return v
}

func (p *parseState) b(s, what string) bool {
	if p.err != nil {
		return false
	}
	switch s {
	case "0":
		return false
	case "1":
		return true
	default:
		p.fail("%s: invalid boolean %q", what, s)
		return false
	}
}

// enum parses s as a u8 enum and maps it through m. The value is parsed with
// StrictUint(s, 8) so an out-of-representation value (256, 257, …) is rejected
// rather than silently narrowing to a valid member. An in-range but unknown
// member is also an error, never a fabricated default.
func (p *parseState) enum(s string, m map[uint8]string, what string) string {
	if p.err != nil {
		return ""
	}
	v, err := proto.StrictUint(s, 8)
	if err != nil {
		p.fail("%s: %v", what, err)
		return ""
	}
	name, ok := m[uint8(v)]
	if !ok {
		p.fail("%s: unknown value %d", what, v)
		return ""
	}
	return name
}

func (p *parseState) health(s, what string) string {
	return p.enum(s, healthNames, what)
}

func (p *parseState) resetReason(s string) string {
	return p.enum(s, resetReasonNames, "reset_reason")
}

// sensorError maps the wire sensor `error` enum (0 ok, 1 SENSOR_ABSENT, 2
// SENSOR_FAULT) to the external error string: nil when ok, otherwise a pointer
// to the stable name (matching the legacy JSON `error` field).
func (p *parseState) sensorError(s string) *string {
	if p.err != nil {
		return nil
	}
	v, err := proto.StrictUint(s, 8)
	if err != nil {
		p.fail("error: %v", err)
		return nil
	}
	switch v {
	case 0:
		return nil
	case 1:
		return stringPtr("SENSOR_ABSENT")
	case 2:
		return stringPtr("SENSOR_FAULT")
	default:
		p.fail("error: unknown value %d", v)
		return nil
	}
}

// isoZoneValue parses the wire iso_zone enum as its numeric value (0..3). The
// caller maps it to the external letter (A..D) only when the reading is valid;
// when invalid the field is the 0 padding and the caller enforces that.
func (p *parseState) isoZoneValue(s string) uint8 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 8)
	if err != nil {
		p.fail("iso_zone: %v", err)
		return 0
	}
	if v > 3 {
		p.fail("iso_zone: unknown value %d", v)
		return 0
	}
	return uint8(v)
}

// decimals returns the number of digits after the decimal point, or 0 when the
// field has no decimal point.
func decimals(s string) int {
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return len(s) - i - 1
	}
	return 0
}

func stringPtr(s string) *string { return &s }
