package mountproto

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// The device-independent numeric/text grammar tests live in internal/proto.
// These exercise the MOUNT v4 response parsing: arity, enums, ranges, booleans and
// result-code handling.

// TestStateRejectsMalformedTelemetry proves a malformed STATE field surfaces as an
// error rather than a zero-filled snapshot.
func TestStateRejectsMalformedTelemetry(t *testing.T) {
	// Field 2 (dec_deg) carries a float with an exponent, which the grammar rejects.
	line := "2,2,0,0,12.5,1e3,1,0,0,0,0,1,0,1,0,0,3,12345,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an exponent float was accepted")
	}
}

func TestStateRejectsEmptyMandatoryField(t *testing.T) {
	line := "2,2,0,0,12.5,,1,0,0,0,0,1,0,1,0,0,3,12345,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an empty mandatory field was accepted")
	}
}

func TestStateRejectsUnknownStateEnum(t *testing.T) {
	line := "2,2,0,9,12.5,0,1,0,0,0,0,1,0,1,0,0,3,12345,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an unknown state enum was accepted")
	}
}

func TestStateRejectsUnknownTerminationEnum(t *testing.T) {
	line := "2,2,0,0,12.5,0,1,0,0,0,0,1,0,1,7,0,3,12345,0,0\n"
	c, _ := newClient(t, line)
	if _, err := c.State(); err == nil {
		t.Fatal("STATE with an unknown termination_reason was accepted")
	}
}

func TestCapsRejectsWrongArity(t *testing.T) {
	// CAPS success arity is 16 (MOUNT v5); the 15-field v4 response must be rejected
	// (E199) — the v4→v5 boundary is a strict positional arity change.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,6,2.5,2,2\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("CAPS with wrong arity was accepted")
	}
}

func TestCapsRejectsNegativeSpeed(t *testing.T) {
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,-6,2.5,2,2,2\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("negative max_slew_dps accepted")
	}
}

func TestCapsRejectsNegativeManual(t *testing.T) {
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,6,2.5,2,2,-1\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("negative max_manual_dps accepted")
	}
}

func TestCapsRejectsManualAboveContinuous(t *testing.T) {
	// The firmware derives max_manual_dps as min(..., max_continuous_dps, ...), so a
	// report that exceeds the continuous ceiling is inconsistent and rejected, never
	// silently clamped.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,6,2.5,2,2,3\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("max_manual_dps above max_continuous_dps accepted")
	}
}

func TestCapsRejectsExtraField(t *testing.T) {
	// CAPS success arity is exactly 16 (MOUNT v5); a 17-field response is rejected.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,6,2.5,2,2,2,2\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("CAPS with an extra field was accepted")
	}
}

func TestCapsRejectsExponentManual(t *testing.T) {
	// Exponent notation is outside the strict numeric grammar; "1e0" is a finite value
	// (1.0, mechanically valid) written with an exponent, rejected as malformed — not a
	// mechanical-range test.
	line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,6,2.5,2,2,1e0\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("exponent-notation max_manual_dps accepted")
	}
}

func TestCapsRejectsNonNumericManual(t *testing.T) {
	// Non-finite spellings are rejected by the strict numeric grammar (never parsed as
	// NaN/inf, which are outside the wire grammar).
	for _, bad := range []string{"nan", "inf", "-inf", "NaN", "Infinity"} {
		line := "1,2,0,H300,0,90,-180,180,-180,180,-100,100,-150,150,6,2.5,2,2," + bad + "\n"
		c, _ := newClient(t, line)
		if _, err := c.Caps(); err == nil {
			t.Fatalf("non-numeric max_manual_dps %q accepted", bad)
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
