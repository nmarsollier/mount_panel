package alpacatelescope

import (
	"encoding/json"
	"github.com/nmarsollier/mount_panel/internal/alpaca"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// getConnected reports the effective Alpaca connection: the logical intent AND the
// physical mount communication being available (ALP20).
func getConnected(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteBool(c, mount.Get().Connected(), cid, stx)
}

// putConnected tracks the client's logical connection intent. Connecting requires
// the physical provider to be available; a connect while the mount is unreachable
// reports NotConnected. Connect/disconnect never move the mount (ALP20).
func putConnected(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()

	connected, ok := alpaca.ParamBool(c, "Connected")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Connected", cid, stx)
		return
	}
	if err := mount.Get().SetConnected(connected); err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putConnect establishes the logical connection intent (requiring physical
// availability); putDisconnect clears it. Neither touches the physical link.
func putConnect(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	if err := mount.Get().SetConnected(true); err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

func putDisconnect(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	_ = mount.Get().SetConnected(false)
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

// getInterfaceVersion returns the ASCOM interface version (ITelescopeV4 = 4).
func getInterfaceVersion(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteInt(c, interfaceVersion, cid, stx)
}

// getName returns the telescope device name.
func getName(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteString(c, deviceName, cid, stx)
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
		{Name: "AtHome", Value: alpaca.RawBool(ds.AtHome)},
		{Name: "AtPark", Value: alpaca.RawBool(ds.AtPark)},
		{Name: "IsPulseGuiding", Value: alpaca.RawBool(ds.IsPulseGuiding)},
		{Name: "SideOfPier", Value: alpaca.RawInt(ds.SideOfPier)},
		{Name: "Slewing", Value: alpaca.RawBool(ds.Slewing)},
		{Name: "Tracking", Value: alpaca.RawBool(ds.Tracking)},
	}
	// The reconstructed coordinate properties are omitted while the mechanical
	// reference is uncertain, never published as authoritative (CP5-R03/R04).
	if !ds.PositionUncertain {
		entries = append(entries,
			alpaca.StateEntry{Name: "Altitude", Value: alpaca.RawFloat(ds.Altitude)},
			alpaca.StateEntry{Name: "Azimuth", Value: alpaca.RawFloat(ds.Azimuth)},
			alpaca.StateEntry{Name: "Declination", Value: alpaca.RawFloat(ds.Declination)},
			alpaca.StateEntry{Name: "RightAscension", Value: alpaca.RawFloat(ds.RightAscension)},
		)
	}

	value, _ := json.Marshal(entries)
	alpaca.WriteValue(c, value, cid, stx)
}
