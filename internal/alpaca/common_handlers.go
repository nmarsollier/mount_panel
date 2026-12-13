package alpaca

import "github.com/gin-gonic/gin"

// The following handlers are protocol-level and identical across every device
// adapter; they are shared here to avoid duplication (ALP40). Adapter-specific
// handlers (name, description, interface version, connected, connection
// admission, device state) remain in each adapter because their semantics differ.

// GetDriverInfo returns the driver identification string.
func GetDriverInfo(c *gin.Context) {
	cid, stx := ClientTransactionID(c), NextServerTx()
	WriteString(c, DriverInfo, cid, stx)
}

// GetDriverVersion returns the driver version string.
func GetDriverVersion(c *gin.Context) {
	cid, stx := ClientTransactionID(c), NextServerTx()
	WriteString(c, DriverVersion, cid, stx)
}

// GetSupportedActions returns the list of custom action names. The gateway
// supports no custom actions, so this is always an empty array.
func GetSupportedActions(c *gin.Context) {
	cid, stx := ClientTransactionID(c), NextServerTx()
	WriteValue(c, RawJSON([]string{}), cid, stx)
}

// PutCommandBlind is a deprecated legacy method, not supported.
func PutCommandBlind(c *gin.Context) {
	cid, stx := ClientTransactionID(c), NextServerTx()
	WriteError(c, ErrNotImplemented, "CommandBlind not supported", cid, stx)
}

// PutCommandBool is a deprecated legacy method, not supported.
func PutCommandBool(c *gin.Context) {
	cid, stx := ClientTransactionID(c), NextServerTx()
	WriteError(c, ErrNotImplemented, "CommandBool not supported", cid, stx)
}

// PutCommandString is a deprecated legacy method, not supported.
func PutCommandString(c *gin.Context) {
	cid, stx := ClientTransactionID(c), NextServerTx()
	WriteError(c, ErrNotImplemented, "CommandString not supported", cid, stx)
}

// PutAction is not supported (SupportedActions is empty). The Action method's
// applicable exception for an unsupported action is ActionNotImplemented (0x40C),
// not the generic NotImplemented (ALP12).
func PutAction(c *gin.Context) {
	cid, stx := ClientTransactionID(c), NextServerTx()
	WriteError(c, ErrActionNotImplemented, "Action not supported", cid, stx)
}
