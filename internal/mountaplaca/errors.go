package mountaplaca

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// readErrorNumber maps a mount read-operation error. It preserves the established
// read contract — every read error is NotConnected (1027) — except the
// specifically approved mutation-invalidation distinction: a snapshot invalidated
// by an ordinary command (mount.ErrSnapshotInvalidated) is an invalid value
// (1025), never a false disconnection (PERF01 §6, E283/E288).
func readErrorNumber(err error) int {
	if errors.Is(err, mount.ErrSnapshotInvalidated) {
		return alpaca.ErrInvalidValue
	}
	return alpaca.ErrNotConnected
}

// mountErrorNumber maps a mount operation error to the Alpaca error number
// (PROTO01 §8, E212):
//
//   - a local argument validation failure is *mountproto.Error with
//     ResultInvalidRequest → ErrInvalidValue;
//   - a finite out-of-domain rejection is *mountproto.Error with ResultOutOfRange
//     → ErrInvalidValue;
//   - a malformed protocol response is *mountproto.ProtocolError →
//     ErrInvalidOperation (not a connection failure);
//   - a firmware state/admission rejection is *mountproto.Error with
//     INTERNAL / INVALID_STATE / POSITION_UNCERTAIN / INVALID_AUTHORIZATION →
//     ErrInvalidOperation;
//   - HANDSHAKE_REQUIRED is not-connected; a plain error (disconnect sentinel or
//     transport failure) is not-connected.
func mountErrorNumber(err error) int {
	if errors.Is(err, mount.ErrParked) {
		return alpaca.ErrInvalidWhileParked
	}
	if errors.Is(err, mount.ErrTargetNotSet) {
		return alpaca.ErrValueNotSet
	}
	var pe *mountproto.Error
	if errors.As(err, &pe) {
		switch pe.Code {
		case mountproto.ResultHandshakeRequired:
			return alpaca.ErrNotConnected
		case mountproto.ResultInternal, mountproto.ResultInvalidState,
			mountproto.ResultPositionUncertain, mountproto.ResultInvalidAuthorization:
			return alpaca.ErrInvalidOperation
		default: // INVALID_REQUEST, OUT_OF_RANGE
			return alpaca.ErrInvalidValue
		}
	}
	var protoErr *mountproto.ProtocolError
	if errors.As(err, &protoErr) {
		return alpaca.ErrInvalidOperation
	}
	return alpaca.ErrNotConnected
}
