package alpacafocuser

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
)

// errorNumber maps a focuser write-operation error to the Alpaca error number
// (EAF spec §6, EAF-G10-B):
//
//   - a missing position reference is an invalid operation (1035);
//   - a motor error (external power absent, driver unavailable, or a hardware
//     fault) is the driver-specific hardware error (0x500), never an invalid
//     value;
//   - a locally rejected movement (range, or exhausted COUNTER_CHANGED
//     reconciliation) is an invalid value (1025), never a disconnection;
//   - the firmware's ERROR_STATE result (the motor is in an error state) is the
//     driver-specific hardware error (0x500);
//   - a domain rejection (*eafproto.Error) is invalid value (1025) for the
//     move/halt results (out-of-range, busy, disabled, counter-changed,
//     invalid-request, internal), except HANDSHAKE_REQUIRED /
//     INCOMPATIBLE_PROTOCOL, which mean the session is gone (1031);
//   - a malformed response (*eafproto.ProtocolError) is invalid value (1025):
//     after a potentially transmitted MOVE it is an unknown execution outcome,
//     so the gateway must not fabricate a success and never retransmits;
//   - a plain error (the disconnect sentinel or a transport failure) is
//     not-connected (1031).
func errorNumber(err error) int {
	if errors.Is(err, eaf.ErrNoReference) {
		return alpaca.ErrInvalidOperation
	}
	if errors.Is(err, eaf.ErrMotorError) {
		return alpaca.ErrDriverError
	}
	if errors.Is(err, eaf.ErrPositionRange) || errors.Is(err, eaf.ErrCounterChanged) {
		return alpaca.ErrInvalidValue
	}
	var pe *eafproto.Error
	if errors.As(err, &pe) {
		switch pe.Code {
		case eafproto.ResultHandshakeRequired, eafproto.ResultIncompatibleProtocol:
			return alpaca.ErrNotConnected
		case eafproto.ResultErrorState:
			return alpaca.ErrDriverError
		default:
			return alpaca.ErrInvalidValue
		}
	}
	var protoErr *eafproto.ProtocolError
	if errors.As(err, &protoErr) {
		return alpaca.ErrInvalidValue
	}
	return alpaca.ErrNotConnected
}

// readErrorNumber maps a focuser read-operation error. A local integer-
// representation failure is an invalid value (1025); a motor error is the
// driver-specific hardware error (0x500); a missing position reference is an
// invalid operation (1035); everything else on a read surfaces as not-connected
// (1031).
func readErrorNumber(err error) int {
	if errors.Is(err, eaf.ErrPositionRange) || errors.Is(err, eaf.ErrCounterChanged) {
		return alpaca.ErrInvalidValue
	}
	if errors.Is(err, eaf.ErrMotorError) {
		return alpaca.ErrDriverError
	}
	if errors.Is(err, eaf.ErrNoReference) {
		return alpaca.ErrInvalidOperation
	}
	return alpaca.ErrNotConnected
}
