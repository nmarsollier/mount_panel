package alpacaweather

import (
	"encoding/json"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
)

// getConnected reports the effective Alpaca connection (ALP20).
func getConnected(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, amb.Get().Connected(), cid, stx)
}

// putConnected tracks the client's logical connection intent; connecting requires
// physical availability (ALP20).
func putConnected(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	connected, ok := alpaca.ParamBool(c, "Connected")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Connected", cid, stx)
		return
	}
	if err := amb.Get().SetConnected(connected); err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putConnect establishes the logical connection intent (requiring physical
// availability); putDisconnect clears it. Neither touches the physical link.
func putConnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if err := amb.Get().SetConnected(true); err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putDisconnect drops the logical connection intent.
func putDisconnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	_ = amb.Get().SetConnected(false)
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

// getInterfaceVersion returns the ASCOM interface version (IObservingConditionsV2 = 2).
func getInterfaceVersion(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, interfaceVersion, cid, stx)
}

// getName returns the device name.
func getName(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteString(c, deviceName, cid, stx)
}

// getDeviceState returns the known ObservingConditions properties.
func getDeviceState(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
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

	// TimeStamp records when this DeviceState response was constructed (UTC), not
	// the measurement acquisition instant — each reading derives from the shared
	// STATE_ENVIRONMENT snapshot, whose exact acquisition time is not exposed
	// (mirrors ALP23/CP4.6).
	entries = append(entries, alpaca.StateEntry{
		Name:  "TimeStamp",
		Value: alpaca.RawJSON(time.Now().UTC().Format(time.RFC3339Nano)),
	})

	value, _ := json.Marshal(entries)
	alpaca.WriteValue(c, value, cid, stx)
}
