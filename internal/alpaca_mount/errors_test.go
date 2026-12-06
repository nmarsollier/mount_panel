package alpaca_mount

import (
	"errors"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/alpaca_mount/server"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// The numeric result codes must map to the correct Alpaca errors (PROTO01 §8,
// E212): value rejections are invalid values, the unimplemented results are
// not-implemented, and a lost session or transport failure is not-connected.

func TestMountErrorNumberValueError(t *testing.T) {
	for _, code := range []uint8{
		mountproto.ResultInvalidRequest,
		mountproto.ResultTimeNotSynced,
		mountproto.ResultTargetUnreachable,
		mountproto.ResultGuideRateZero,
		mountproto.ResultDurationOutOfRange,
		mountproto.ResultDegreesZero,
		mountproto.ResultOutOfRange,
		mountproto.ResultInvalidAxis,
		mountproto.ResultGuideRateTooHigh,
	} {
		if got := mountErrorNumber(&mountproto.Error{Code: code}); got != server.ErrInvalidValue {
			t.Errorf("code %d mapped to %d, want ErrInvalidValue", code, got)
		}
	}
}

func TestMountErrorNumberInvalidOperation(t *testing.T) {
	for _, code := range []uint8{
		mountproto.ResultErrorState,
		mountproto.ResultNotReady,
		mountproto.ResultParked,
		mountproto.ResultBusy,
	} {
		if got := mountErrorNumber(&mountproto.Error{Code: code}); got != server.ErrInvalidOperation {
			t.Errorf("code %d mapped to %d, want ErrInvalidOperation", code, got)
		}
	}
}

func TestMountErrorNumberNotImplemented(t *testing.T) {
	for _, code := range []uint8{
		mountproto.ResultSyncUnsupported,
		mountproto.ResultMeridianFlipUnsupported,
	} {
		if got := mountErrorNumber(&mountproto.Error{Code: code}); got != server.ErrNotImplemented {
			t.Errorf("code %d mapped to %d, want ErrNotImplemented", code, got)
		}
	}
}

func TestMountErrorNumberNotConnected(t *testing.T) {
	if got := mountErrorNumber(&mountproto.Error{Code: mountproto.ResultHandshakeRequired}); got != server.ErrNotConnected {
		t.Errorf("HANDSHAKE_REQUIRED mapped to %d, want ErrNotConnected", got)
	}
	if got := mountErrorNumber(errors.New("mount not connected")); got != server.ErrNotConnected {
		t.Errorf("transport error mapped to %d, want ErrNotConnected", got)
	}
}

func TestMountErrorNumberProtocolError(t *testing.T) {
	// A malformed protocol response is not a connection failure: it maps to an
	// invalid operation, distinct from not-connected and invalid-value (E212).
	if got := mountErrorNumber(&mountproto.ProtocolError{Msg: "bad arity"}); got != server.ErrInvalidOperation {
		t.Errorf("protocol error mapped to %d, want ErrInvalidOperation", got)
	}
}

// TestReadErrorNumber verifies the read error mapping preserves the established
// not-connected contract (1027) except the specifically approved
// mutation-invalidation distinction, and distinguishes a local snapshot
// invalidation from a genuine firmware INVALID_REQUEST (E283/E288).
func TestReadErrorNumber(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"local mutation invalidation", mount.ErrSnapshotInvalidated, server.ErrInvalidValue},
		{"session loss", errors.New("mount not connected"), server.ErrNotConnected},
		{"firmware domain error", &mountproto.Error{Code: mountproto.ResultErrorState}, server.ErrNotConnected},
		{"firmware invalid request", &mountproto.Error{Code: mountproto.ResultInvalidRequest}, server.ErrNotConnected},
		{"protocol error", &mountproto.ProtocolError{Msg: "bad arity"}, server.ErrNotConnected},
		{"transport error", errors.New("serial connection closed"), server.ErrNotConnected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := readErrorNumber(tc.err); got != tc.want {
				t.Fatalf("readErrorNumber(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}
