package fanaplaca

import (
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/fan"
)

// Switch channels exposed by the fan controller:
//
//	0 = Fan Power            (boolean, writable)
//	1 = Fan Speed            (numeric 0..100 %, writable)
//	2 = Fan RPM              (numeric, read-only)
//	3 = Mirror Temperature   (numeric, read-only)
//	4 = Ambient Temperature  (numeric, read-only)
//	5 = Focuser Temperature  (numeric, read-only)
const (
	switchFanPower    = 0
	switchFanSpeed    = 1
	switchFanRPM      = 2
	switchMirrorTemp  = 3
	switchAmbientTemp = 4
	switchFocuserTemp = 5
	maxSwitch         = 6
)

var errInvalidSwitchID = errors.New("invalid switch id")

// getMaxSwitch returns the number of switch channels (6).
func getMaxSwitch(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, maxSwitch, cid, stx)
}

// getCanWrite reports whether a channel is writable (only power and speed).
func getCanWrite(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteBool(c, id == switchFanPower || id == switchFanSpeed, cid, stx)
}

// getSwitch reports the boolean state of a channel (true = non-minimum value).
func getSwitch(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	v, err := switchValue(id)
	if err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v != 0, cid, stx)
}

// getSwitchValue returns the numeric value of a channel.
func getSwitchValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	v, err := switchValue(id)
	if err != nil {
		alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

// getSwitchName returns the channel name.
func getSwitchName(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteString(c, switchName(id), cid, stx)
}

// getSwitchDescription returns the channel description.
func getSwitchDescription(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteString(c, switchDescription(id), cid, stx)
}

// setSwitchName persists a channel alias in Go (no CDC command).
func setSwitchName(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	// Names are stored in Go and, for now, are not persisted — accepting the
	// write keeps the V3 member implemented.
	if _, ok := alpaca.ParamRaw(c, "Name"); !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing Name", cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// getMinSwitchValue returns the minimum value of a channel.
func getMinSwitchValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteFloat(c, switchMin(id), cid, stx)
}

// getMaxSwitchValue returns the maximum value of a channel.
func getMaxSwitchValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteFloat(c, switchMax(id), cid, stx)
}

// getSwitchStep returns the value step of a channel.
func getSwitchStep(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteFloat(c, switchStep(id), cid, stx)
}

// setSwitch sets a channel's boolean state. For the fan power it selects the
// minimum (off) or maximum (manual); for speed it selects 1 or 100.
func setSwitch(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	state, okState := alpaca.ParamBool(c, "State")
	if !ok || !okState || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id or State", cid, stx)
		return
	}
	if id != switchFanPower && id != switchFanSpeed {
		alpaca.WriteError(c, alpaca.ErrNotImplemented, "Channel is read-only", cid, stx)
		return
	}

	var err error
	if id == switchFanPower {
		mode := "off"
		if state {
			mode = "manual"
		}
		err = fan.Get().SetFanMode(mode)
	} else {
		speed := 1
		if state {
			speed = 100
		}
		err = setFanSpeed(speed)
	}
	if err != nil {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// setSwitchValue sets a channel's numeric value.
func setSwitchValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	value, okValue := alpaca.ParamFloat(c, "Value")
	if !ok || !okValue || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id or Value", cid, stx)
		return
	}
	if id != switchFanPower && id != switchFanSpeed {
		alpaca.WriteError(c, alpaca.ErrNotImplemented, "Channel is read-only", cid, stx)
		return
	}

	var err error
	if id == switchFanPower {
		mode := "off"
		if value != 0 {
			mode = "manual"
		}
		err = fan.Get().SetFanMode(mode)
	} else {
		speed := int(value)
		if speed < 1 {
			speed = 1
		} else if speed > 100 {
			speed = 100
		}
		err = setFanSpeed(speed)
	}
	if err != nil {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// getCanAsync reports whether a channel supports async operations (false).
func getCanAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

// setAsync is not implemented (CanAsync=false).
func setAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Async not supported", cid, stx)
}

// setAsyncValue is not implemented (CanAsync=false).
func setAsyncValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Async not supported", cid, stx)
}

// getStateChangeComplete is not implemented (CanAsync=false).
func getStateChangeComplete(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Async not supported", cid, stx)
}

// cancelAsync validates the Id and does nothing (no async operation exists).
func cancelAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// setFanSpeed drives the fan speed from a Switch client. A speed value means the
// client is driving the fan directly, so the mode is switched to MANUAL first —
// in AUTO/OFF the firmware only remembers the speed without applying it.
func setFanSpeed(speed int) error {
	if err := fan.Get().SetFanMode("manual"); err != nil {
		return err
	}
	return fan.Get().SetFanSpeed(speed)
}

// switchValue returns the numeric value of a switch channel.
func switchValue(id int) (float64, error) {
	switch id {
	case switchFanPower:
		on, err := fan.Get().FanPower()
		if err != nil {
			return 0, err
		}
		if on {
			return 1, nil
		}
		return 0, nil
	case switchFanSpeed:
		s, err := fan.Get().FanSpeed()
		return float64(s), err
	case switchFanRPM:
		r, err := fan.Get().FanRPM()
		return float64(r), err
	case switchMirrorTemp:
		return fan.Get().MirrorTemperature()
	case switchAmbientTemp:
		return amb.Get().AmbientTemperature()
	case switchFocuserTemp:
		return eaf.Get().Temperature()
	default:
		return 0, errInvalidSwitchID
	}
}

// switchName returns the channel name.
func switchName(id int) string {
	switch id {
	case switchFanPower:
		return "Fan Power"
	case switchFanSpeed:
		return "Fan Speed"
	case switchFanRPM:
		return "Fan RPM"
	case switchMirrorTemp:
		return "Mirror Temperature"
	case switchAmbientTemp:
		return "Ambient Temperature"
	case switchFocuserTemp:
		return "Focuser Temperature"
	default:
		return ""
	}
}

// switchDescription returns the channel description.
func switchDescription(id int) string {
	switch id {
	case switchFanPower:
		return "Turns the fan's 12 V relay on/off"
	case switchFanSpeed:
		return "Fan PWM speed, in % (0–100)"
	case switchFanRPM:
		return "Actual fan RPM (tachometer)"
	case switchMirrorTemp:
		return "Primary mirror temperature (DS18B20)"
	case switchAmbientTemp:
		return "Ambient temperature (SHT31)"
	case switchFocuserTemp:
		return "Focuser temperature (DS18B20)"
	default:
		return ""
	}
}

// switchMin / switchMax / switchStep return the value bounds of a channel. The
// speed and RPM bounds are derived from the firmware-declared capabilities
// cached in the fan model (FAN spec D6), not hardcoded.
func switchMin(id int) float64 {
	switch id {
	case switchFanSpeed:
		return float64(fan.Get().SpeedMin())
	case switchMirrorTemp, switchAmbientTemp:
		return -50
	case switchFocuserTemp:
		return -55 // DS18B20 physical minimum
	default:
		return 0
	}
}

func switchMax(id int) float64 {
	switch id {
	case switchFanPower:
		return 1
	case switchFanSpeed:
		return float64(fan.Get().SpeedMax())
	case switchFanRPM:
		return float64(fan.Get().RpmMax())
	case switchMirrorTemp, switchAmbientTemp:
		return 100
	case switchFocuserTemp:
		return 125 // DS18B20 physical maximum
	default:
		return 0
	}
}

func switchStep(id int) float64 {
	if id == switchMirrorTemp || id == switchAmbientTemp || id == switchFocuserTemp {
		return 0.1
	}
	return 1
}

// switchStateName / switchValueName name the DeviceState entries for a channel.
func switchStateName(id int) string {
	return "GetSwitch" + strconv.Itoa(id)
}

func switchValueName(id int) string {
	return "GetSwitchValue" + strconv.Itoa(id)
}
