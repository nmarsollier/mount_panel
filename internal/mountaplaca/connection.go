package mountaplaca

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// rejectIfDisconnected enforces the Alpaca connection contract for the
// gateway-owned astronomical properties (site, guide rates, UTC). Their values are
// local (D08/D34), but the previously validated public Alpaca contract reports
// NotConnected when the mount's serial link is down. It writes the error and
// returns true when the request has been rejected; the caller must then return
// without emitting a value.
func rejectIfDisconnected(c *gin.Context, cid, stx uint32) bool {
	if mount.Get().IsConnected() {
		return false
	}
	alpaca.WriteError(c, alpaca.ErrNotConnected, "mount not connected", cid, stx)
	return true
}
