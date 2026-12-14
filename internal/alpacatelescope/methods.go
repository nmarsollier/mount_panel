package alpacatelescope

import (
	"math"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// putAbortSlew immediately stops any ongoing slew.
func putAbortSlew(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	if err := mount.Get().AbortSlew(); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putFindHome starts the home-finding sequence (asynchronous).
func putFindHome(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	if err := mount.Get().FindHome(); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putPark moves the mount to the park position.
func putPark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	if err := mount.Get().Park(); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putUnpark takes the mount out of the parked state.
func putUnpark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	if err := mount.Get().Unpark(); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSetPark is not implemented — there is no configurable park position.
func putSetPark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "SetPark is not supported", cid, stx)
}

// putSlewToCoordinatesAsync starts an asynchronous equatorial slew.
func putSlewToCoordinatesAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	ra, okRa := alpaca.ParamFloat(c, "RightAscension")
	dec, okDec := alpaca.ParamFloat(c, "Declination")
	if !okRa || !okDec {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing RightAscension or Declination", cid, stx)
		return
	}
	if err := mount.Get().SlewToCoordinates(ra, dec); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSlewToAltAzAsync is not implemented — equatorial mount.
func putSlewToAltAzAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Alt/Az slew not implemented (EQ mount)", cid, stx)
}

// putSyncToCoordinates establishes (or replaces) the single-point astronomical
// reference at the supplied true-sky coordinates (AST01/CP3).
func putSyncToCoordinates(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	ra, okRa := alpaca.ParamFloat(c, "RightAscension")
	dec, okDec := alpaca.ParamFloat(c, "Declination")
	if !okRa || !okDec {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing RightAscension or Declination", cid, stx)
		return
	}
	if err := mount.Get().SyncToCoordinates(ra, dec); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSyncToAltAz is not supported by this mount.
func putSyncToAltAz(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Sync not supported by this mount", cid, stx)
}

// putSlewToTargetAsync slews to the previously set target coordinates.
func putSlewToTargetAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	if err := mount.Get().SlewToTarget(); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSyncToTarget synchronizes to the previously configured target coordinates.
func putSyncToTarget(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	if err := mount.Get().SyncToTarget(); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putPulseGuide executes a guide pulse. Direction is an integer (0-3).
func putPulseGuide(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	dir, okDir := alpaca.ParamInt(c, "Direction")
	dur, okDur := alpaca.ParamInt(c, "Duration")
	if !okDir || !okDur || dir < 0 || dir > 3 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing or invalid Direction (0-3) or Duration", cid, stx)
		return
	}
	if dur <= 0 || dur > 30000 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Duration out of range (1-30000 ms)", cid, stx)
		return
	}
	if err := mount.Get().PulseGuide(dir, dur); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putMoveAxis moves a single axis continuously at the given rate in deg/s.
func putMoveAxis(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	axis, okAxis := alpaca.ParamInt(c, "Axis")
	rate, okRate := alpaca.ParamFloat(c, "Rate")
	if !okAxis || !okRate {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing Axis or Rate", cid, stx)
		return
	}
	if axis < 0 || axis > 2 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Axis not a valid TelescopeAxes value", cid, stx)
		return
	}
	if axis == 2 {
		// The tertiary axis is a valid ASCOM axis but is not implemented by the
		// supported mounts; it never generates a movement command (R01). It is a
		// static capability, reported regardless of connection.
		alpaca.WriteError(c, alpaca.ErrNotImplemented, "Tertiary axis not supported", cid, stx)
		return
	}
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	// External API validation vs internal firmware saturation: the published
	// AxisRates range is the effective High velocity. A rate outside that range is
	// rejected here (InvalidValue); within it the firmware selects the startup
	// configuration and saturates a valid request to the active configuration's
	// capability (D38). The gateway does not reproduce the saturation.
	hi, err := mount.Get().MoveAxisMax()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	if math.Abs(rate) > hi {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Rate outside the supported range", cid, stx)
		return
	}
	if err := mount.Get().MoveAxis(axis, rate); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}
