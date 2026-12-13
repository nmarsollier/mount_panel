package alpacaweather

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
)

// rejectIfDisconnected enforces the Alpaca connection contract for the
// environmental readings (Temperature, Humidity, DewPoint, TimeSinceLastUpdate and
// DeviceState): an operation requiring an effective Alpaca connection is rejected
// with NotConnected when the effective connection is unavailable — the logical
// intent is cleared, or the ambient module's CDC link is down (ALP20/R01). It writes
// the error and returns true when the request has been rejected.
func rejectIfDisconnected(c *gin.Context, cid, stx uint32) bool {
	if amb.Get().Connected() {
		return false
	}
	alpaca.WriteError(c, alpaca.ErrNotConnected, "observingconditions not connected", cid, stx)
	return true
}
