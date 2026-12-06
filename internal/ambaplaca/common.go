package ambaplaca

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
)

// getConnected reports whether the client is logically connected.
func getConnected(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, amb.Get().Connected(), cid, stx)
}

// putConnected tracks the client's logical link.
func putConnected(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	connected, ok := alpaca.ParamBool(c, "Connected")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Connected", cid, stx)
		return
	}
	amb.Get().SetConnected(connected)
	alpaca.WriteOK(c, cid, stx)
}

// putConnect establishes the logical client link.
func putConnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	amb.Get().SetConnected(true)
	alpaca.WriteOK(c, cid, stx)
}

// putDisconnect drops the logical client link.
func putDisconnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	amb.Get().SetConnected(false)
	alpaca.WriteOK(c, cid, stx)
}

// getConnecting reports whether a connection is being established (always false).
func getConnecting(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

// getDescription returns the device description string.
func getDescription(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteString(c, deviceDescription, cid, stx)
}

// getDriverInfo returns the driver identification string.
func getDriverInfo(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteString(c, alpaca.DriverInfo, cid, stx)
}

// getDriverVersion returns the driver version.
func getDriverVersion(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteString(c, alpaca.DriverVersion, cid, stx)
}

// getInterfaceVersion returns the ASCOM interface version (2).
func getInterfaceVersion(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, 2, cid, stx)
}

// getName returns the device name.
func getName(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteString(c, deviceName, cid, stx)
}

// getSupportedActions returns the list of custom action names (empty).
func getSupportedActions(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteValue(c, alpaca.RawJSON([]string{}), cid, stx)
}

// getDeviceState returns the known ObservingConditions properties.
func getDeviceState(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	entries := []alpaca.StateEntry{}

	if v, err := amb.Get().AmbientTemperature(); err == nil {
		entries = append(entries, alpaca.StateEntry{
			Name:  "Temperature",
			Value: alpaca.RawFloat(v),
		})
	}
	if v, err := amb.Get().Humidity(); err == nil {
		entries = append(entries, alpaca.StateEntry{
			Name:  "Humidity",
			Value: alpaca.RawFloat(v),
		})
	}
	if v, err := amb.Get().DewPoint(); err == nil {
		entries = append(entries, alpaca.StateEntry{
			Name:  "DewPoint",
			Value: alpaca.RawFloat(v),
		})
	}

	value, _ := json.Marshal(entries)
	alpaca.WriteValue(c, value, cid, stx)
}
