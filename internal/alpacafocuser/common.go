package alpacafocuser

import (
	"encoding/json"
	"math"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/eaf"
)

// getConnected reports the effective Alpaca connection (ALP20).
func getConnected(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteBool(c, eaf.Get().Connected(), cid, stx)
}

// putConnected tracks the client's logical connection intent; connecting requires
// physical availability. Connect/disconnect never move the focuser (ALP20).
func putConnected(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()

	connected, ok := alpaca.ParamBool(c, "Connected")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Connected", cid, stx)
		return
	}
	if err := eaf.Get().SetConnected(connected); err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putConnect establishes the logical connection intent (requiring physical
// availability); putDisconnect clears it. Neither touches the physical link.
func putConnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if err := eaf.Get().SetConnected(true); err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putDisconnect drops the logical connection intent.
func putDisconnect(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	_ = eaf.Get().SetConnected(false)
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

// getInterfaceVersion returns the ASCOM interface version (IFocuserV4 = 4).
func getInterfaceVersion(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteInt(c, interfaceVersion, cid, stx)
}

// getName returns the focuser device name.
func getName(c *gin.Context) {
	cid := alpaca.ClientTransactionID(c)
	stx := alpaca.NextServerTx()
	alpaca.WriteString(c, deviceName, cid, stx)
}

// getDeviceState returns the Focuser operational properties in one call.
func getDeviceState(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	entries := []alpaca.StateEntry{}

	// One shared snapshot for the operational properties, so IsMoving and
	// Position derive from the same STATE acquisition (E275). A property that
	// would raise an error (a motor fault, a failed operation, or an invalid
	// position reference) is omitted rather than silently published as a
	// misleading value — the client reads the individual property to learn why.
	if st, err := eaf.Get().StateSnapshot(); err == nil {
		if st.State != "error" && st.OpStatus != "failed" {
			entries = append(entries, alpaca.StateEntry{
				Name:  "IsMoving",
				Value: alpaca.RawBool(st.State == "busy"),
			})
		}
		// Mirror Position()'s checks: an invalid reference or an
		// unrepresentable counter is omitted, never fabricated (EAF-G10-B).
		if st.State != "error" && st.CounterValid &&
			st.CounterSteps <= math.MaxInt32 && st.CounterSteps >= math.MinInt32 {
			entries = append(entries, alpaca.StateEntry{
				Name:  "Position",
				Value: alpaca.RawInt(int(st.CounterSteps)),
			})
		}
	}
	if v, err := reportedTemperature(); err == nil {
		entries = append(entries, alpaca.StateEntry{
			Name:  "Temperature",
			Value: alpaca.RawFloat(v),
		})
	}

	// TimeStamp records when this DeviceState response was constructed (UTC), not
	// the measurement acquisition instant — IsMoving/Position derive from a shared
	// STATE snapshot whose exact acquisition time is not exposed (ALP23).
	entries = append(entries, alpaca.StateEntry{
		Name:  "TimeStamp",
		Value: alpaca.RawJSON(time.Now().UTC().Format(time.RFC3339Nano)),
	})

	value, _ := json.Marshal(entries)
	alpaca.WriteValue(c, value, cid, stx)
}
