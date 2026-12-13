package alpacafocuser

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/eaf"
)

// rejectIfDisconnected enforces the Alpaca connection contract for the operational
// members (Move, Halt, Position, IsMoving, Temperature, DeviceState): an operation
// requiring an effective Alpaca connection is rejected with NotConnected when the
// effective connection is unavailable — the logical intent is cleared, or the
// focuser's CDC link is down (ALP20/R01). It writes the error and returns true when
// the request has been rejected; the caller must then return.
func rejectIfDisconnected(c *gin.Context, cid, stx uint32) bool {
	if eaf.Get().Connected() {
		return false
	}
	alpaca.WriteError(c, alpaca.ErrNotConnected, "focuser not connected", cid, stx)
	return true
}
