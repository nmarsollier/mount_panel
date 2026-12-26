package mountproto

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// The device-independent numeric/text grammar tests live in internal/proto.
// These exercise the MOUNT v6 response parsing: arity, enums, ranges, booleans and
// result-code handling.

// TestStateRejectsMalformedTelemetry proves a malformed STATE field surfaces as an
// error rather than a zero-filled snapshot.
func TestStateRejectsMalformedTelemetry(t *testing.T) {
	// Field 2 (dec_deg) carries a float with an exponent, which the grammar rejects.
	line := "2,2,0,0,12.5,1e3,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,1,0,0.004,0,0.0035,0,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an exponent float was accepted")
	}
}

func TestStateRejectsEmptyMandatoryField(t *testing.T) {
	line := "2,2,0,0,12.5,,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,1,0,0.004,0,0.0035,0,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an empty mandatory field was accepted")
	}
}

func TestStateRejectsUnknownStateEnum(t *testing.T) {
	line := "2,2,0,9,12.5,-33,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,1,0,0.004,0,0.0035,0,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an unknown state enum was accepted")
	}
}

func TestStateRejectsUnknownTerminationEnum(t *testing.T) {
	line := "2,2,0,0,12.5,-33,1,0,0,1,0,1,0,1,42,0,7,3,12345,0.004,0,1,0,0.004,0,0.0035,0,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an unknown termination_reason was accepted")
	}
}

func TestStateRejectsUnknownPolicyEnum(t *testing.T) {
	// selected_policy is 0 Fine / 1 High; 2 is out of range.
	line := "2,2,0,0,12.5,-33,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,2,0,0.004,0,0.0035,0,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an unknown selected_policy was accepted")
	}
}

func TestStateRejectsUnknownActiveConfigEnum(t *testing.T) {
	// active_config is 0 Fine / 1 High / 2 none; 3 is out of range.
	line := "2,2,0,0,12.5,-33,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,1,3,0.004,0,0.0035,0,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an unknown active_config was accepted")
	}
}

func TestCapsRejectsWrongArity(t *testing.T) {
	// CAPS success arity is exactly 16 (MOUNT v6); a 15-field response is rejected
	// (E199) — arity is a strict positional contract.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,1.6,10,0.3375,2.7\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("CAPS with wrong arity was accepted")
	}
}

func TestCapsRejectsNegativeVelocity(t *testing.T) {
	// fine_velocity_dps is a velocity ceiling, never negative.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,-1.6,10,0.3375,2.7,5\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("negative fine_velocity_dps accepted")
	}
}

func TestCapsRejectsNegativeHighVelocity(t *testing.T) {
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,1.6,-10,0.3375,2.7,5\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("negative high_velocity_dps accepted")
	}
}

func TestCapsRejectsNonPositiveResolution(t *testing.T) {
	// fine_resolution_arcsec is an angular resolution (arcsec/pulse), strictly
	// positive; a zero resolution is malformed.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,1.6,10,0,2.7,5\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("non-positive fine_resolution_arcsec accepted")
	}
}

func TestCapsRejectsNonPositiveAccel(t *testing.T) {
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,1.6,10,0.3375,2.7,0\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("non-positive accel_dps2 accepted")
	}
}

func TestCapsRejectsExtraField(t *testing.T) {
	// CAPS success arity is exactly 16 (MOUNT v6); a 17-field response is rejected.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,1.6,10,0.3375,2.7,5,5\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("CAPS with an extra field was accepted")
	}
}

func TestCapsRejectsExponentVelocity(t *testing.T) {
	// Exponent notation is outside the strict numeric grammar; "1e0" is a finite value
	// (1.0, mechanically valid) written with an exponent, rejected as malformed — not a
	// mechanical-range test.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,1e0,10,0.3375,2.7,5\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("exponent-notation fine_velocity_dps accepted")
	}
}

func TestCapsRejectsNonNumericVelocity(t *testing.T) {
	// Non-finite spellings are rejected by the strict numeric grammar (never parsed as
	// NaN/inf, which are outside the wire grammar).
	for _, bad := range []string{"nan", "inf", "-inf", "NaN", "Infinity"} {
		line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150," + bad + ",10,0.3375,2.7,5\n"
		c, _ := newClient(t, line)
		if _, err := c.Caps(); err == nil {
			t.Fatalf("non-numeric fine_velocity_dps %q accepted", bad)
		}
	}
}

func TestUnknownResultCodeRejected(t *testing.T) {
	c, _ := newClient(t, "2,2,99\n")
	if _, err := c.State(); err == nil {
		t.Fatal("unknown result code 99 was accepted")
	}
}

// TestMoveAxisRenewBadOutcome verifies a per-axis outcome other than 0/13 is a
// protocol error, never silently accepted.
func TestMoveAxisRenewBadOutcome(t *testing.T) {
	c, _ := newClient(t, "11,2,0,5,0\n")
	if _, _, err := c.MoveAxisRenew(4, 0); err == nil {
		t.Fatal("renewal outcome 5 accepted")
	}
}

// TestRequestFormattingErrorsAreInvalidRequest verifies E212: local non-finite and
// over-long values are classified INVALID_REQUEST.
func TestRequestFormattingErrorsAreInvalidRequest(t *testing.T) {
	invalid := func(err error) bool {
		var pe *Error
		return errors.As(err, &pe) && pe.Code == ResultInvalidRequest
	}
	if _, err := f64(math.Inf(1)); !invalid(err) {
		t.Fatal("f64(+Inf) not classified invalid_request")
	}
	if _, err := numField(strings.Repeat("9", proto.MaxNumField+1)); !invalid(err) {
		t.Fatal("numField(over-long) not classified invalid_request")
	}
}

// TestStateRejectsWrongArity verifies a 24-field (MOUNT v6) STATE is rejected at
// the arity gate, never silently truncated.
func TestStateRejectsWrongArity(t *testing.T) {
	line := "2,2,0,0,12.5,-33,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,1,0,0.004,0,0.0035,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("24-field STATE accepted as 26-field")
	}
}

func TestStateRejectsMalformedPecActive(t *testing.T) {
	// pec_active is boolean (field 25); a non-boolean value is malformed.
	line := "2,2,0,0,12.5,-33,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,1,0,0.004,0,0.0035,0,9,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with a non-boolean pec_active was accepted")
	}
}

func TestStateRejectsMalformedPecVelocity(t *testing.T) {
	// pec_velocity_dps is a signed float (field 26); exponent notation is malformed.
	line := "2,2,0,0,12.5,-33,1,0,0,1,0,1,0,1,42,0,2,3,12345,0.004,0,1,0,0.004,0,0.0035,0,0,1e0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an exponent pec_velocity_dps was accepted")
	}
}
