package eafaplaca

import (
	"math"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/eaf"
)

// putMove moves the focuser to an absolute position.
func putMove(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	position, ok := alpaca.ParamInt(c, "Position")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing Position", cid, stx)
		return
	}
	// The Alpaca Position is int32; reject a value that would truncate or wrap
	// into a different destination before any movement command is transmitted
	// (EAF-G09).
	if position < math.MinInt32 || position > math.MaxInt32 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Position out of range", cid, stx)
		return
	}
	if err := eaf.Get().MoveTo(int32(position)); err != nil {
		alpaca.WriteError(c, errorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putHalt stops the focuser.
func putHalt(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if err := eaf.Get().Stop(); err != nil {
		alpaca.WriteError(c, errorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putTempComp is not implemented.
func putTempComp(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "TempComp not implemented", cid, stx)
}

// putCommandBlind is a legacy method, not supported.
func putCommandBlind(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "CommandBlind not supported", cid, stx)
}

// putCommandBool is a legacy method, not supported.
func putCommandBool(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "CommandBool not supported", cid, stx)
}

// putCommandString is a legacy method, not supported.
func putCommandString(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "CommandString not supported", cid, stx)
}

// putAction is not supported (SupportedActions is empty).
func putAction(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Action not supported", cid, stx)
}
