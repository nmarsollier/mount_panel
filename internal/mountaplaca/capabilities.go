package mountaplaca

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// notError reports whether the mount is operational (not in the error state).
func notError() bool {
	isErr, err := mount.Get().IsError()
	if err != nil {
		// Unknown state: don't disable capabilities on a communication failure.
		return true
	}
	return !isErr
}

func getCanFindHome(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, notError(), cid, stx)
}

func getCanPark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, notError(), cid, stx)
}

func getCanPulseGuide(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
}

func getCanSetDeclinationRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanSetGuideRates(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
}

func getCanSetPark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanSetPierSide(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanSetRightAscensionRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanSetTracking(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, notError(), cid, stx)
}

func getCanSlew(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
}

func getCanSlewAltAz(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanSlewAltAzAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanSlewAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, notError(), cid, stx)
}

func getCanSync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, notError(), cid, stx)
}

func getCanSyncAltAz(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanUnpark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, notError(), cid, stx)
}

func getCanMoveAxis(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	axis, ok := alpaca.ParamInt(c, "Axis")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing Axis", cid, stx)
		return
	}
	if axis != 0 && axis != 1 {
		alpaca.WriteBool(c, false, cid, stx)
		return
	}
	hi, err := mount.Get().MoveAxisMax()
	if err != nil {
		// Unknown (disconnected): keep the existing error-state gate, which does not
		// disable the capability on a communication failure.
		alpaca.WriteBool(c, notError(), cid, stx)
		return
	}
	// Manual movement is advertised only when the firmware reports a positive static
	// effective manual capability and the mount is not in ERROR.
	alpaca.WriteBool(c, notError() && hi > 0, cid, stx)
}
