package alpaca_mount

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/alpaca_mount/server"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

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
			return server.ErrNotConnected
		case mountproto.ResultSyncUnsupported, mountproto.ResultMeridianFlipUnsupported:
			return server.ErrNotImplemented
		case mountproto.ResultErrorState, mountproto.ResultNotReady,
			mountproto.ResultParked, mountproto.ResultBusy:
			return server.ErrInvalidOperation
		default:
			return server.ErrInvalidValue
		}
	}
	var protoErr *mountproto.ProtocolError
	if errors.As(err, &protoErr) {
		return server.ErrInvalidOperation
	}
	return server.ErrNotConnected
}
