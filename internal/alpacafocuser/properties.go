package alpacafocuser

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/eaf"
)

// getAbsolute reports that the adapter publishes an absolute position.
func getAbsolute(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
}

// getIsMoving reports whether the focuser is moving.
func getIsMoving(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := eaf.Get().IsMoving()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v, cid, stx)
}

// getMaxIncrement returns the maximum per-move increment.
func getMaxIncrement(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, int(eaf.Get().MaxIncrement()), cid, stx)
}

// getMaxStep returns the maximum absolute position.
func getMaxStep(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, int(eaf.Get().MaxStep()), cid, stx)
}

// getPosition returns the current absolute position. It keeps returning the
// last counter even when the reference is invalid (N.I.N.A. still needs the
// device state); it errors only when the controller is disconnected, or when
// the counter cannot be represented as the external int32 (a 1025, never a
// not-connected).
func getPosition(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := eaf.Get().Position()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteInt(c, int(v), cid, stx)
}

// getStepSize returns the calibrated step size, or NotImplemented while unknown.
func getStepSize(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "StepSize not calibrated", cid, stx)
}

// getTempComp reports whether temperature compensation is active (always false).
func getTempComp(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

// getTempCompAvailable reports whether temperature compensation is available.
func getTempCompAvailable(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

// getTemperature returns the focuser temperature in Celsius: the average of the
// valid temperatures across the ambient, mirror and focuser sensors.
func getTemperature(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := reportedTemperature()
	if err != nil {
		writeEnvironmentError(c, err, cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

// writeEnvironmentError maps a temperature read failure to Alpaca. The IFocuserV4
// Temperature exceptions are PropertyNotImplemented, NotConnected and Driver.
// No valid temperature source is an implemented measurement that is temporarily
// unavailable, so it maps to the driver-specific hardware error (0x500), never
// NotImplemented (ALP34); a broken serial link is NotConnected (1031).
func writeEnvironmentError(c *gin.Context, err error, cid, stx uint32) {
	if errors.Is(err, errNoTemperature) {
		alpaca.WriteError(c, alpaca.ErrDriverError, err.Error(), cid, stx)
		return
	}
	alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
}
