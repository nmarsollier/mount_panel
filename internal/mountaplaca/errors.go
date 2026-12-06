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
// (1025), never a false disconnection (PERF01 §6, E283/E288). A genuine firmware
// INVALID_REQUEST, a protocol failure and a transport failure all preserve their
// previous external mapping (1027).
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
//   - a malformed protocol response is *mountproto.ProtocolError →
//     ErrInvalidOperation (not a connection failure);
//   - a domain rejection is *mountproto.Error with a stable result code: the
//     state errors (error/not-ready/parked/busy) are invalid operations, the
//     unimplemented results (sync, meridian flip on a fork) are not-implemented,
//     HANDSHAKE_REQUIRED is not-connected, and everything else is invalid value;
//   - a plain error (disconnect sentinel or transport failure) is not-connected.
func mountErrorNumber(err error) int {
	var pe *mountproto.Error
	if errors.As(err, &pe) {
		switch pe.Code {
		case mountproto.ResultHandshakeRequired:
			return alpaca.ErrNotConnected
		case mountproto.ResultSyncUnsupported, mountproto.ResultMeridianFlipUnsupported:
			return alpaca.ErrNotImplemented
		case mountproto.ResultErrorState, mountproto.ResultNotReady,
			mountproto.ResultParked, mountproto.ResultBusy:
			return alpaca.ErrInvalidOperation
		default:
			return alpaca.ErrInvalidValue
		}
	}
	var protoErr *mountproto.ProtocolError
	if errors.As(err, &protoErr) {
		return alpaca.ErrInvalidOperation
	}
	return alpaca.ErrNotConnected
}
