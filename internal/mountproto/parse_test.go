package mountproto

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// The device-independent numeric/text grammar tests live in internal/proto.
// These exercise the MOUNT v3 response parsing: arity, enums, ranges, booleans and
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
	// CAPS success arity is 15; 14 fields must be rejected (E199).
	line := "1,2,0,NRM-HA,0,90,-180,180,-180,180,-100,100,-150,150,6\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("CAPS with wrong arity was accepted")
	}
}

func TestCapsRejectsNegativeSpeed(t *testing.T) {
	line := "1,2,0,NRM-HA,0,90,-180,180,-180,180,-100,100,-150,150,-6,2.5,2,2\n"
	c, _ := newClient(t, line)
	if _, err := c.Caps(); err == nil {
		t.Fatal("negative max_slew_dps accepted")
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
	if _, err := textField("", 16); !invalid(err) {
		t.Fatal("textField(empty) not classified invalid_request")
	}
}
