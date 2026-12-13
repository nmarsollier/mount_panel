package alpacaswitch

import (
	"encoding/json"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
)

// switchConnected tracks the logical Alpaca Switch connection. It belongs to the
// unified logical Switch device, not to any physical provider: connecting or
// disconnecting the Switch never activates, deactivates or reconnects FAN, AMB
// or EAF (R02).
var switchConnected atomic.Bool

// getConnected reports whether the client is logically connected.
func getConnected(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, switchConnected.Load(), cid, stx)
}

// putConnected tracks the client's logical link.
func putConnected(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	connected, ok := alpaca.ParamBool(c, "Connected")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Connected", cid, stx)
		return
	}
	switchConnected.Store(connected)
	alpaca.WriteOK(c, cid, stx)
}

// putConnect establishes the logical client link.
func putConnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	switchConnected.Store(true)
	alpaca.WriteOK(c, cid, stx)
}

// putDisconnect drops the logical client link.
func putDisconnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	switchConnected.Store(false)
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

// getInterfaceVersion returns the ASCOM interface version (ISwitchV3 = 3).
func getInterfaceVersion(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, interfaceVersion, cid, stx)
}

// getName returns the device name.
func getName(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteString(c, deviceName, cid, stx)
}

// getDeviceState returns the Switch operational properties.
func getDeviceState(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if !switchConnected.Load() {
		alpaca.WriteError(c, alpaca.ErrNotConnected, "Switch not connected", cid, stx)
		return
	}
	entries := []alpaca.StateEntry{}

	for id := 0; id < maxSwitch; id++ {
		v, err := switchValue(id)
		if err != nil {
			continue
		}
		entries = append(entries,
			alpaca.StateEntry{Name: switchStateName(id), Value: alpaca.RawBool(v != switchMin(id))},
			alpaca.StateEntry{Name: switchValueName(id), Value: alpaca.RawFloat(v)},
		)
	}

	// TimeStamp records when this DeviceState response was constructed (UTC), not
	// the measurement acquisition instant — each channel's value derives from its
	// provider's shared STATE snapshot, whose exact acquisition time is not
	// exposed (mirrors ALP23 for the Focuser).
	entries = append(entries, alpaca.StateEntry{
		Name:  "TimeStamp",
		Value: alpaca.RawJSON(time.Now().UTC().Format(time.RFC3339Nano)),
	})

	value, _ := json.Marshal(entries)
	alpaca.WriteValue(c, value, cid, stx)
}
