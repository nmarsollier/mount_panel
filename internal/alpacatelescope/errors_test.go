package alpacatelescope

import (
	"errors"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// The MOUNT result codes must map to the correct Alpaca errors (PROTO01 §8):
// value rejections are invalid values, state/admission/internal failures are
// invalid operations, and a lost session or transport failure is not-connected.

func TestMountErrorNumberValueError(t *testing.T) {
	for _, code := range []uint8{
		mountproto.ResultInvalidRequest,
		mountproto.ResultOutOfRange,
	} {
		if got := mountErrorNumber(&mountproto.Error{Code: code}); got != alpaca.ErrInvalidValue {
			t.Errorf("code %d mapped to %d, want ErrInvalidValue", code, got)
		}
	}
}

func TestMountErrorNumberInvalidOperation(t *testing.T) {
	for _, code := range []uint8{
		mountproto.ResultInternal,
		mountproto.ResultInvalidState,
		mountproto.ResultPositionUncertain,
		mountproto.ResultInvalidAuthorization,
	} {
		if got := mountErrorNumber(&mountproto.Error{Code: code}); got != alpaca.ErrInvalidOperation {
			t.Errorf("code %d mapped to %d, want ErrInvalidOperation", code, got)
		}
	}
}

func TestMountErrorNumberNotConnected(t *testing.T) {
	if got := mountErrorNumber(&mountproto.Error{Code: mountproto.ResultHandshakeRequired}); got != alpaca.ErrNotConnected {
		t.Errorf("HANDSHAKE_REQUIRED mapped to %d, want ErrNotConnected", got)
	}
	if got := mountErrorNumber(errors.New("mount not connected")); got != alpaca.ErrNotConnected {
		t.Errorf("transport error mapped to %d, want ErrNotConnected", got)
	}
}

func TestMountErrorNumberProtocolError(t *testing.T) {
	if got := mountErrorNumber(&mountproto.ProtocolError{Msg: "bad arity"}); got != alpaca.ErrInvalidOperation {
		t.Errorf("protocol error mapped to %d, want ErrInvalidOperation", got)
	}
}

func TestReadErrorNumber(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"local mutation invalidation", mount.ErrSnapshotInvalidated, alpaca.ErrInvalidValue},
		{"site not configured", mount.ErrSiteNotConfigured, alpaca.ErrValueNotSet},
		{"position uncertain", mount.ErrPositionUncertain, alpaca.ErrInvalidOperation},
		{"session loss", errors.New("mount not connected"), alpaca.ErrNotConnected},
		{"firmware domain error", &mountproto.Error{Code: mountproto.ResultInvalidState}, alpaca.ErrNotConnected},
		{"firmware invalid request", &mountproto.Error{Code: mountproto.ResultInvalidRequest}, alpaca.ErrNotConnected},
		{"protocol error", &mountproto.ProtocolError{Msg: "bad arity"}, alpaca.ErrNotConnected},
		{"transport error", errors.New("serial connection closed"), alpaca.ErrNotConnected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := readErrorNumber(tc.err); got != tc.want {
				t.Fatalf("readErrorNumber(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}
