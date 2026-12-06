package alpaca_eaf

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/alpaca_mount/server"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
)

// errorNumber maps a focuser write-operation error to the Alpaca error number
// (EAF spec §6, EAF-G10-B):
//
//   - a missing position reference is an invalid operation (1035);
//   - a locally rejected movement (range, or exhausted COUNTER_CHANGED
//     reconciliation) is an invalid value (1025), never a disconnection;
//   - a domain rejection (*eafproto.Error) is invalid value (1025) for the
//     move/halt results (out-of-range, busy, disabled, counter-changed,
//     error-state, invalid-request, internal), except HANDSHAKE_REQUIRED /
//     INCOMPATIBLE_PROTOCOL, which mean the session is gone (1027);
//   - a malformed response (*eafproto.ProtocolError) is invalid value (1025):
//     after a potentially transmitted MOVE it is an unknown execution outcome,
//     so the gateway must not fabricate a success and never retransmits;
//   - a plain error (the disconnect sentinel or a transport failure) is
//     not-connected (1027).
func errorNumber(err error) int {
	if errors.Is(err, eaf.ErrNoReference) {
		return server.ErrInvalidOperation
	}
	if errors.Is(err, eaf.ErrPositionRange) || errors.Is(err, eaf.ErrCounterChanged) {
		return server.ErrInvalidValue
	}
	var pe *eafproto.Error
	if errors.As(err, &pe) {
		switch pe.Code {
		case eafproto.ResultHandshakeRequired, eafproto.ResultIncompatibleProtocol:
			return server.ErrNotConnected
		default:
			return server.ErrInvalidValue
		}
	}
	var protoErr *eafproto.ProtocolError
	if errors.As(err, &protoErr) {
		return server.ErrInvalidValue
	}
	return server.ErrNotConnected
}

// readErrorNumber maps a focuser read-operation error. A local integer-
// representation failure is an invalid value (1025), never a disconnection;
// everything else on a read surfaces as not-connected (1027) per EAF spec §6.
func readErrorNumber(err error) int {
	if errors.Is(err, eaf.ErrPositionRange) || errors.Is(err, eaf.ErrCounterChanged) {
		return server.ErrInvalidValue
	}
	return server.ErrNotConnected
}
