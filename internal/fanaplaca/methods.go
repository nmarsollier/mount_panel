package fanaplaca

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
)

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
