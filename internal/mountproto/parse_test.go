package mountproto

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// The device-independent numeric and text grammar tests (StrictFloat, StrictUint,
// StrictInt, DecodeText) live in internal/proto/csvfield_test.go. The tests here
// exercise the MOUNT-specific response parsing: field ranges, enums, arity, UTC
// semantics and request-formatting error classification.

// TestStateRejectsMalformedTelemetry proves a malformed STATE field surfaces as
// an error rather than a zero-filled snapshot.
func TestStateRejectsMalformedTelemetry(t *testing.T) {
	// Field 7 (ra) carries a float with an exponent, which the grammar rejects.
	c, _ := newClient(t, "2,2,0,2,1,12345,10,-20,12.5,1e3,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n")
	defer c.Close()

	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an exponent float was accepted")
	}
}

// SHARED02: an empty mandatory field in a response is a protocol error, never a
// zero value — the strict grammar rejects the empty string.
func TestStateRejectsEmptyMandatoryField(t *testing.T) {
	// Field 6 (dec_axis_deg) is empty.
	line := "2,2,0,2,1,12345,10,-20,12.5,,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an empty mandatory field was accepted")
	}
}

func TestCapabilitiesRejectsWrongArity(t *testing.T) {
	// CAPABILITIES success arity is 27; 26 fields must be rejected (E199).
	line := "1,2,0,NRM-HA,0,300.0000,0.9000,256,1.000000,3.000000,4.500000,6.000000,0.008356,0.033425,0.133698,0.534793,1.069587,2.000000,2.0000,2.0000,8.0000,-180.0000,180.0000,-180.0000,180.0000,-100.0000,100.0000,-150.0000\n"
	c, _ := newClient(t, line)
	defer c.Close()

	if _, err := c.Capabilities(); err == nil {
		t.Fatal("CAPABILITIES with wrong arity was accepted")
	}
}

func TestUnknownResultCodeRejected(t *testing.T) {
	c, _ := newClient(t, "2,2,99\n")
	defer c.Close()

	if _, err := c.State(); err == nil {
		t.Fatal("unknown result code 99 was accepted")
	}
}

func TestConfigRejectsLatOutOfRange(t *testing.T) {
	line := "3,2,0,0,120.0,-68.830000,750,0.250000,0.250000,2026-01-01T00:00:00Z\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.ConfigGet(); err == nil {
		t.Fatal("lat 120 accepted")
	}
}

func TestConfigRejectsLonOutOfRange(t *testing.T) {
	line := "3,2,0,0,-32.890000,200.0,750,0.250000,0.250000,2026-01-01T00:00:00Z\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.ConfigGet(); err == nil {
		t.Fatal("lon 200 accepted")
	}
}

func TestConfigRejectsGuideRateOutOfRange(t *testing.T) {
	line := "3,2,0,0,-32.890000,-68.830000,750,1.5,0.250000,2026-01-01T00:00:00Z\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.ConfigGet(); err == nil {
		t.Fatal("guide rate 1.5 accepted")
	}
}

func TestConfigRejectsElevationInt64(t *testing.T) {
	line := "3,2,0,0,-32.890000,-68.830000,3000000000,0.250000,0.250000,2026-01-01T00:00:00Z\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.ConfigGet(); err == nil {
		t.Fatal("int64 elevation accepted")
	}
}

func TestStateRejectsMicrostepsOutOfRange(t *testing.T) {
	line := "2,2,0,2,1,12345,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,256,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.State(); err == nil {
		t.Fatal("microsteps 256 accepted")
	}
}

func TestCapabilitiesRejectsNonPositiveGearRatio(t *testing.T) {
	line := "1,2,0,NRM-HA,0,0.0000,0.9000,256,1.000000,3.000000,4.500000,6.000000,0.008356,0.033425,0.133698,0.534793,1.069587,2.000000,2.0000,2.0000,8.0000,-180.0000,180.0000,-180.0000,180.0000,-100.0000,100.0000,-150.0000,150.0000,383\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.Capabilities(); err == nil {
		t.Fatal("zero gear_ratio accepted")
	}
}

func TestStateRejectsRAOutOfRange(t *testing.T) {
	line := "2,2,0,2,1,12345,10,-20,12.5,45.0,24.0,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.State(); err == nil {
		t.Fatal("RA 24.0 accepted")
	}
}

func TestStateRejectsDecOutOfRange(t *testing.T) {
	line := "2,2,0,2,1,12345,10,-20,12.5,45.0,1.5,91.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.State(); err == nil {
		t.Fatal("DEC 91.0 accepted")
	}
}

func TestStateRejectsLSTOutOfRange(t *testing.T) {
	line := "2,2,0,2,1,12345,10,-20,12.5,45.0,1.5,-33.0,24.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.State(); err == nil {
		t.Fatal("LST 24.0 accepted")
	}
}

func TestStateRejectsUnsupportedMicrosteps(t *testing.T) {
	// 3 is in [2,128] but is not a supported TMC2209 resolution.
	line := "2,2,0,2,1,12345,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,3,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.State(); err == nil {
		t.Fatal("unsupported microsteps 3 accepted")
	}
}

func TestCapabilitiesRejectsNegativeSpeed(t *testing.T) {
	line := "1,2,0,NRM-HA,0,300.0000,0.9000,256,-1.000000,3.000000,4.500000,6.000000,0.008356,0.033425,0.133698,0.534793,1.069587,2.000000,2.0000,2.0000,8.0000,-180.0000,180.0000,-180.0000,180.0000,-100.0000,100.0000,-150.0000,150.0000,383\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.Capabilities(); err == nil {
		t.Fatal("negative slew speed accepted")
	}
}

func TestConfigRejectsInvalidUTC(t *testing.T) {
	// The month/day/hour are out of range, so the UTC is not a real date/time.
	line := "3,2,0,0,-32.890000,-68.830000,750,0.250000,0.250000,2026-13-40T99:99:99Z\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.ConfigGet(); err == nil {
		t.Fatal("invalid UTC accepted")
	}
}

func TestConfigAcceptsValidUTC(t *testing.T) {
	line := "3,2,0,0,-32.890000,-68.830000,750,0.250000,0.250000,2026-02-28T23:59:59Z\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.ConfigGet(); err != nil {
		t.Fatalf("valid UTC rejected: %v", err)
	}
}

// TestRequestFormattingErrorsAreInvalidRequest verifies E212: local request
// serialization and argument validation failures are classified as
// INVALID_REQUEST (which maps to the Alpaca invalid-value error), never as a
// transport failure.
func TestRequestFormattingErrorsAreInvalidRequest(t *testing.T) {
	invalid := func(err error) bool {
		var pe *Error
		return errors.As(err, &pe) && pe.Code == ResultInvalidRequest
	}
	if _, err := f64(math.NaN()); !invalid(err) {
		t.Fatalf("f64(NaN) = %v, want invalid request", err)
	}
	if _, err := f64(math.Inf(1)); !invalid(err) {
		t.Fatalf("f64(Inf) = %v, want invalid request", err)
	}
	if _, err := i32s(int(math.MaxInt64)); !invalid(err) {
		t.Fatalf("i32s(int64 max) = %v, want invalid request", err)
	}
	if _, err := numField(strings.Repeat("9", proto.MaxNumField+1)); !invalid(err) {
		t.Fatalf("numField(over-long) = %v, want invalid request", err)
	}
	if _, err := textField("", 16); !invalid(err) {
		t.Fatalf("textField(empty) = %v, want invalid request", err)
	}
	if _, err := textField("a\x01b", 16); !invalid(err) {
		t.Fatalf("textField(control) = %v, want invalid request", err)
	}
}

func TestConfigRejectsFractionalUTC(t *testing.T) {
	line := "3,2,0,0,-32.890000,-68.830000,750,0.250000,0.250000,2026-01-01T00:00:00.5Z\n"
	c, _ := newClient(t, line)
	defer c.Close()
	if _, err := c.ConfigGet(); err == nil {
		t.Fatal("fractional-second UTC accepted")
	}
}
