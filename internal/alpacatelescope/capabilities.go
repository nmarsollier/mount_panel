package alpacatelescope

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// Capability flags are static: they describe what the adapter implements, not the
// current operational availability (ALP13). A mount in the error state, or a
// disconnected mount, does not change a Can* value — the operation's error
// response reports the actual failure.

func getCanFindHome(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
}

func getCanPark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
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
	alpaca.WriteBool(c, true, cid, stx)
}

// getCanSlew reports the synchronous SlewToCoordinates/SlewToTarget capability.
// The adapter implements only the asynchronous slew methods, so the synchronous
// capability is not actually provided; CanSlew=true is an owner-approved NINA 3.2
// interoperability exception (NINA gates its Manual Control and MoveAxis admission
// on CanSlew). It is not strict Alpaca normative compliance (ALP11 → ACCEPTED).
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
	alpaca.WriteBool(c, true, cid, stx)
}

func getCanSync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
}

func getCanSyncAltAz(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getCanUnpark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, true, cid, stx)
}

// parseAxis parses the Axis parameter and rejects an invalid TelescopeAxes value
// (anything other than 0 primary, 1 secondary, 2 tertiary) with InvalidValue. It
// returns the axis identifier and whether it was valid. Axis 2 (tertiary) is a
// valid ASCOM axis but is not implemented by the supported mounts; callers handle
// it as "valid but unsupported" (R01).
func parseAxis(c *gin.Context, cid, stx uint32) (int, bool) {
	axis, ok := alpaca.ParamInt(c, "Axis")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing Axis", cid, stx)
		return 0, false
	}
	if axis < 0 || axis > 2 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Axis not a valid TelescopeAxes value", cid, stx)
		return 0, false
	}
	return axis, true
}

func getCanMoveAxis(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	axis, ok := parseAxis(c, cid, stx)
	if !ok {
		return
	}
	if axis == 2 {
		// The tertiary axis is a valid ASCOM axis but is not implemented.
		alpaca.WriteBool(c, false, cid, stx)
		return
	}
	// Manual movement is advertised only when the firmware reports a positive
	// static effective manual capability. A disconnected mount (unknown
	// capability) is reported as false, never guessed true (ALP13).
	hi, err := mount.Get().MoveAxisMax()
	if err != nil {
		alpaca.WriteBool(c, false, cid, stx)
		return
	}
	alpaca.WriteBool(c, hi > 0, cid, stx)
}
