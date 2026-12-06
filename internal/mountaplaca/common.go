package mountaplaca

import (
	"encoding/json"
	"github.com/nmarsollier/mount_panel/internal/alpaca"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// getConnected reports whether the client is logically connected.
func getConnected(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteBool(c, mount.Get().Connected(), cid, stx)
}

// putConnected tracks the client's logical link. Connect/disconnect never moves.
func putConnected(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()

	connected, ok := alpaca.ParamBool(c, "Connected")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Connected", cid, stx)
		return
	}
	mount.Get().SetConnected(connected)
	alpaca.WriteOK(c, cid, stx)
}

// getConnecting reports whether a connection is being established (always false).
func getConnecting(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

// getDescription returns the device description string.
func getDescription(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteString(c, deviceDescription, cid, stx)
}

// getDriverInfo returns the driver identification string.
func getDriverInfo(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteString(c, alpaca.DriverInfo, cid, stx)
}

// getDriverVersion returns the driver version.
func getDriverVersion(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteString(c, alpaca.DriverVersion, cid, stx)
}

// getInterfaceVersion returns the ASCOM interface version (4).
func getInterfaceVersion(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteInt(c, alpaca.InterfaceVersion, cid, stx)
}

// getName returns the telescope device name.
func getName(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteString(c, deviceName, cid, stx)
}

// getSupportedActions returns the list of custom action names (empty).
func getSupportedActions(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteValue(c, alpaca.RawJSON([]string{}), cid, stx)
}

// getDeviceState returns every Telescope operational property in one call, as
// a JSON array of {Name, Value} objects.
func getDeviceState(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	ds, err := mount.Get().DeviceState()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}

	entries := []alpaca.StateEntry{
		{Name: "Altitude", Value: alpaca.RawFloat(ds.Altitude)},
		{Name: "AtHome", Value: alpaca.RawBool(ds.AtHome)},
		{Name: "AtPark", Value: alpaca.RawBool(ds.AtPark)},
		{Name: "Azimuth", Value: alpaca.RawFloat(ds.Azimuth)},
		{Name: "Declination", Value: alpaca.RawFloat(ds.Declination)},
		{Name: "IsPulseGuiding", Value: alpaca.RawBool(ds.IsPulseGuiding)},
		{Name: "RightAscension", Value: alpaca.RawFloat(ds.RightAscension)},
		{Name: "SideOfPier", Value: alpaca.RawInt(ds.SideOfPier)},
		{Name: "Slewing", Value: alpaca.RawBool(ds.Slewing)},
		{Name: "Tracking", Value: alpaca.RawBool(ds.Tracking)},
	}

	value, _ := json.Marshal(entries)
	alpaca.WriteValue(c, value, cid, stx)
}
