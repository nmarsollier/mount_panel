package alpacatelescope

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// rejectIfDisconnected enforces the Alpaca connection contract for the operational
// members: an operation requiring an effective Alpaca connection is rejected with
// NotConnected when the effective connection is unavailable — i.e. the logical
// intent is cleared, or the mount's serial link is down (ALP20/R01). It writes the
// error and returns true when the request has been rejected; the caller must then
// return without emitting a value.
func rejectIfDisconnected(c *gin.Context, cid, stx uint32) bool {
	if mount.Get().Connected() {
		return false
	}
	alpaca.WriteError(c, alpaca.ErrNotConnected, "mount not connected", cid, stx)
	return true
}
