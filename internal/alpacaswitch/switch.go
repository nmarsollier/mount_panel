package alpacaswitch

import (
	"errors"
	"math"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/fan"
	"github.com/nmarsollier/mount_panel/internal/fanproto"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// Unified logical Switch channels (owner-approved inventory). The physical
// distribution across FAN, AMB, EAF and MOUNT is an internal detail: the adapter
// reuses each model's existing operations and caches, never duplicating
// hardware control.
//
//	0 = Fan Mode            (numeric 0..2; 0=off, 1=auto, 2=manual; read/write)
//	1 = Manual Fan Speed    (numeric 1..100 %; read/write; no mode change)
//	2 = Fan RPM             (numeric; read-only)
//	3 = Mirror Temperature  (numeric; read-only)
//	4 = Ambient Temperature (numeric; read-only)
//	5 = Focuser Temperature (numeric; read-only)
//	6 = Focuser Enable      (boolean 0..1; read/write)
//	7 = High Motion Policy  (boolean 0..1; 0=Fine, 1=High; read/write)
const (
	switchFanMode       = 0
	switchManualSpeed   = 1
	switchFanRPM        = 2
	switchMirrorTemp    = 3
	switchAmbientTemp   = 4
	switchFocuserTemp   = 5
	switchFocuserEnable = 6
	switchHighPolicy    = 7
	maxSwitch           = 8
)

// The manual-speed percent contract is fixed by the firmware compile-time
// constants FAN_SPEED_MIN/FAN_SPEED_MAX (FAN spec §6.2); it is not a per-device
// capability, so the gateway publishes it statically (ALP29).
const (
	manualSpeedMin = 1
	manualSpeedMax = 100
)

var errInvalidSwitchID = errors.New("invalid switch id")

// errRPMRangeUnknown reports that the fan RPM capability is unknown because the
// FAN provider is not connected. The RPM maximum is firmware-declared (FAN spec
// D6) and must not be fabricated from a zero-initialised model field (ALP29).
var errRPMRangeUnknown = errors.New("fan RPM range unknown (fan controller not connected)")

// fanModeName maps a channel value to the FAN wire mode name (FAN spec §6.4).
func fanModeName(v int) (string, bool) {
	switch v {
	case 0:
		return "off", true
	case 1:
		return "auto", true
	case 2:
		return "manual", true
	default:
		return "", false
	}
}

// fanModeValue maps a FAN wire mode name to its channel value.
func fanModeValue(mode string) (float64, bool) {
	switch mode {
	case "off":
		return 0, true
	case "auto":
		return 1, true
	case "manual":
		return 2, true
	default:
		return 0, false
	}
}

// getMaxSwitch returns the number of switch channels (7).
func getMaxSwitch(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, maxSwitch, cid, stx)
}

// getCanWrite reports whether a channel is writable (the three control channels:
// Fan Mode, Manual Fan Speed and Focuser Enable). This is a static capability,
// never a live availability flag.
func getCanWrite(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteBool(c, id == switchFanMode || id == switchManualSpeed || id == switchFocuserEnable || id == switchHighPolicy, cid, stx)
}

// getSwitch reports the boolean state of a channel: true when the value is not
// at the channel's declared minimum (ISwitchV3, ALP24), false at the minimum.
func getSwitch(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if !switchConnected.Load() {
		alpaca.WriteError(c, alpaca.ErrNotConnected, "Switch not connected", cid, stx)
		return
	}
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	v, err := switchValue(id)
	if err != nil {
		alpaca.WriteError(c, switchErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v != switchMin(id), cid, stx)
}

// getSwitchValue returns the numeric value of a channel.
func getSwitchValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if !switchConnected.Load() {
		alpaca.WriteError(c, alpaca.ErrNotConnected, "Switch not connected", cid, stx)
		return
	}
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	v, err := switchValue(id)
	if err != nil {
		alpaca.WriteError(c, switchErrorNumber(err), err.Error(), cid, stx)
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

// setSwitchName rejects the request: the gateway does not support renaming switch
// channels, so it never returns a false success (ALP26).
func setSwitchName(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "SetSwitchName not supported", cid, stx)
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
	max, err := switchMax(id)
	if err != nil {
		alpaca.WriteError(c, switchErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, max, cid, stx)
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

// setSwitch sets a channel's boolean state. Per the ISwitchV3 min/max
// relationship, true selects the maximum numeric value and false the minimum.
// A physical operation requires the effective logical Switch connection (ALP20).
func setSwitch(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if !switchConnected.Load() {
		alpaca.WriteError(c, alpaca.ErrNotConnected, "Switch not connected", cid, stx)
		return
	}
	id, ok := alpaca.ParamInt(c, "Id")
	state, okState := alpaca.ParamBool(c, "State")
	if !ok || !okState || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id or State", cid, stx)
		return
	}

	var err error
	switch id {
	case switchFanMode:
		mode := "off" // minimum
		if state {
			mode = "manual" // maximum
		}
		err = fan.Get().SetFanMode(mode)
	case switchManualSpeed:
		speed := manualSpeedMin
		if state {
			speed = manualSpeedMax
		}
		err = fan.Get().SetFanSpeed(speed)
	case switchFocuserEnable:
		err = eaf.Get().SetEnabled(state)
	case switchHighPolicy:
		policy := uint8(mount.PolicyFine)
		if state {
			policy = mount.PolicyHigh
		}
		err = mount.Get().SelectPolicy(policy)
	default:
		alpaca.WriteError(c, alpaca.ErrNotImplemented, "Channel is read-only", cid, stx)
		return
	}
	if err != nil {
		alpaca.WriteError(c, switchErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// setSwitchValue sets a channel's numeric value. Invalid values are rejected
// without touching hardware (never clamped or truncated, ALP25); each control
// channel maps to its model's existing operation. A physical operation requires
// the effective logical Switch connection (ALP20).
func setSwitchValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if !switchConnected.Load() {
		alpaca.WriteError(c, alpaca.ErrNotConnected, "Switch not connected", cid, stx)
		return
	}
	id, ok := alpaca.ParamInt(c, "Id")
	value, okValue := alpaca.ParamFloat(c, "Value")
	if !ok || !okValue || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id or Value", cid, stx)
		return
	}
	// The control channels are discrete or integer; a fractional value is an
	// invalid request, never silently truncated (ALP25). ParamFloat already
	// rejects non-finite values.
	if value != math.Trunc(value) {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Value must be an integer", cid, stx)
		return
	}

	var err error
	switch id {
	case switchFanMode:
		// Validate the discrete mode set before any integer conversion so an
		// out-of-range or overflow value is rejected, never truncated (R01).
		if value != 0 && value != 1 && value != 2 {
			alpaca.WriteError(c, alpaca.ErrInvalidValue, "Fan Mode must be 0, 1 or 2", cid, stx)
			return
		}
		mode, _ := fanModeName(int(value))
		err = fan.Get().SetFanMode(mode)
	case switchManualSpeed:
		// Pre-check the declared manual-speed contract (1..100) before integer
		// conversion; the fan model remains the authoritative capability-range
		// validator for the current session (R01).
		if value < 1 || value > 100 {
			alpaca.WriteError(c, alpaca.ErrInvalidValue, "Manual Fan Speed must be 1-100", cid, stx)
			return
		}
		err = fan.Get().SetFanSpeed(int(value))
	case switchFocuserEnable:
		if value != 0 && value != 1 {
			alpaca.WriteError(c, alpaca.ErrInvalidValue, "Focuser Enable must be 0 or 1", cid, stx)
			return
		}
		err = eaf.Get().SetEnabled(value == 1)
	case switchHighPolicy:
		if value != 0 && value != 1 {
			alpaca.WriteError(c, alpaca.ErrInvalidValue, "High Motion Policy must be 0 or 1", cid, stx)
			return
		}
		err = mount.Get().SelectPolicy(uint8(value))
	default:
		alpaca.WriteError(c, alpaca.ErrNotImplemented, "Channel is read-only", cid, stx)
		return
	}
	if err != nil {
		alpaca.WriteError(c, switchErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// getCanAsync reports whether a channel supports async operations (false). It
// validates the requested identifier first (ALP28).
func getCanAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteBool(c, false, cid, stx)
}

// setAsync is not implemented (CanAsync=false); the identifier is still
// validated (ALP28).
func setAsync(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Async not supported", cid, stx)
}

// setAsyncValue is not implemented (CanAsync=false).
func setAsyncValue(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Async not supported", cid, stx)
}

// getStateChangeComplete is not implemented (CanAsync=false).
func getStateChangeComplete(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	id, ok := alpaca.ParamInt(c, "Id")
	if !ok || id < 0 || id >= maxSwitch {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Id", cid, stx)
		return
	}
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

// switchValue returns the numeric value of a switch channel from its physical
// provider's model and shared cache.
func switchValue(id int) (float64, error) {
	switch id {
	case switchFanMode:
		mode, err := fan.Get().FanMode()
		if err != nil {
			return 0, err
		}
		v, ok := fanModeValue(mode)
		if !ok {
			return 0, errors.New("unknown fan mode " + mode)
		}
		return v, nil
	case switchManualSpeed:
		s, err := fan.Get().FanManualSpeed()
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
	case switchFocuserEnable:
		enabled, err := eaf.Get().Enabled()
		if err != nil {
			return 0, err
		}
		if enabled {
			return 1, nil
		}
		return 0, nil
	case switchHighPolicy:
		p, err := mount.Get().SelectedPolicy()
		if err != nil {
			return 0, err
		}
		return float64(p), nil
	default:
		return 0, errInvalidSwitchID
	}
}

// switchName returns the channel name.
func switchName(id int) string {
	switch id {
	case switchFanMode:
		return "Fan Mode"
	case switchManualSpeed:
		return "Manual Fan Speed"
	case switchFanRPM:
		return "Fan RPM"
	case switchMirrorTemp:
		return "Mirror Temperature"
	case switchAmbientTemp:
		return "Ambient Temperature"
	case switchFocuserTemp:
		return "Focuser Temperature"
	case switchFocuserEnable:
		return "Focuser Enable"
	case switchHighPolicy:
		return "High Motion Policy"
	default:
		return ""
	}
}

// switchDescription returns the channel description. The Fan Mode description
// carries the numeric meanings so a client presenting a numeric control can
// identify them.
func switchDescription(id int) string {
	switch id {
	case switchFanMode:
		return "Fan operating mode: 0=OFF, 1=AUTO, 2=MANUAL"
	case switchManualSpeed:
		return "Configured manual fan speed, in % (1–100); does not change the operating mode"
	case switchFanRPM:
		return "Theoretical fan RPM estimate (commanded speed; tachometer not wired)"
	case switchMirrorTemp:
		return "Primary mirror temperature (DS18B20)"
	case switchAmbientTemp:
		return "Ambient temperature (SHT31)"
	case switchFocuserTemp:
		return "Focuser temperature (DS18B20)"
	case switchFocuserEnable:
		return "Focuser driver enable (TMC2209 EN pin; 0=disabled, 1=enabled)"
	case switchHighPolicy:
		return "Selects the continuous-motion startup policy. Off = Fine; On = High. Changing the policy does not reconfigure an active motion session."
	default:
		return ""
	}
}

// switchMin / switchMax / switchStep return the value bounds of a channel. The
// mode, enable, manual-speed and temperature bounds are fixed by their physical
// contracts (the manual-speed 1..100 and the sensor ranges are compile-time
// constants); only the RPM maximum is firmware-declared (FAN spec D6) and is
// unavailable while the FAN provider is not connected (ALP29).
func switchMin(id int) float64 {
	switch id {
	case switchManualSpeed:
		return manualSpeedMin
	case switchMirrorTemp, switchFocuserTemp:
		return -55 // DS18B20 physical minimum
	case switchAmbientTemp:
		return -40 // SHT31 physical minimum
	default:
		return 0
	}
}

func switchMax(id int) (float64, error) {
	switch id {
	case switchFanMode:
		return 2, nil
	case switchManualSpeed:
		return manualSpeedMax, nil
	case switchFanRPM:
		// The RPM maximum is firmware-declared (FAN spec D6). When the FAN
		// provider is not connected the capability is unknown; report it as
		// unavailable rather than fabricating a range from a zero-initialised
		// model field (ALP29).
		if m := fan.Get().RpmMax(); m != 0 {
			return float64(m), nil
		}
		return 0, errRPMRangeUnknown
	case switchMirrorTemp, switchAmbientTemp, switchFocuserTemp:
		return 125, nil // DS18B20/SHT31 physical maximum
	case switchFocuserEnable:
		return 1, nil
	case switchHighPolicy:
		return 1, nil
	default:
		return 0, errInvalidSwitchID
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

// switchErrorNumber maps a Switch channel error to the Alpaca error number,
// distinguishing the categories required by ALP27:
//
//   - a temporarily unavailable measurement (sensor absent or no valid reading)
//     and a missing/in-flux position reference (no reference, or the counter kept
//     changing under local control) → InvalidOperation — the ISwitchV3
//     GetSwitch/GetSwitchValue "temporary condition that prevents the value being
//     returned" exception (never a driver error, never an invalid value);
//   - an EAF hardware fault (motor error / external power absent / driver fault)
//     → the driver-specific hardware error (0x500);
//   - a locally rejected position representation (out of range) → InvalidValue;
//   - an EAF/FAN domain rejection (invalid request, out of range, busy) →
//     InvalidValue, except a lost session (HANDSHAKE_REQUIRED / INCOMPATIBLE) →
//     NotConnected and an EAF/FAN ERROR_STATE → the driver-specific hardware error;
//   - a physical link down → NotConnected.
func switchErrorNumber(err error) int {
	if errors.Is(err, fan.ErrUnavailable) || errors.Is(err, amb.ErrUnavailable) || errors.Is(err, eaf.ErrUnavailable) {
		return alpaca.ErrInvalidOperation
	}
	if errors.Is(err, eaf.ErrNoReference) || errors.Is(err, eaf.ErrCounterChanged) {
		return alpaca.ErrInvalidOperation
	}
	if errors.Is(err, eaf.ErrMotorError) {
		return alpaca.ErrDriverError
	}
	if errors.Is(err, eaf.ErrPositionRange) {
		return alpaca.ErrInvalidValue
	}
	var pe *eafproto.Error
	if errors.As(err, &pe) {
		switch pe.Code {
		case eafproto.ResultHandshakeRequired, eafproto.ResultIncompatibleProtocol:
			return alpaca.ErrNotConnected
		case eafproto.ResultErrorState:
			return alpaca.ErrDriverError
		default:
			return alpaca.ErrInvalidValue
		}
	}
	var fe *fanproto.Error
	if errors.As(err, &fe) {
		switch fe.Code {
		case fanproto.ResultHandshakeRequired, fanproto.ResultIncompatibleProtocol:
			return alpaca.ErrNotConnected
		case fanproto.ResultErrorState:
			return alpaca.ErrDriverError
		default:
			return alpaca.ErrInvalidValue
		}
	}
	// The Fine/High policy channel reads the mount STATE and writes the policy via
	// Mount.SelectPolicy; its errors follow the same taxonomy as the Telescope.
	if errors.Is(err, mount.ErrSnapshotInvalidated) {
		return alpaca.ErrInvalidValue
	}
	var me *mountproto.Error
	if errors.As(err, &me) {
		switch me.Code {
		case mountproto.ResultHandshakeRequired, mountproto.ResultIncompatibleProtocol:
			return alpaca.ErrNotConnected
		case mountproto.ResultInvalidRequest, mountproto.ResultOutOfRange:
			return alpaca.ErrInvalidValue
		default:
			return alpaca.ErrInvalidOperation
		}
	}
	var mpe *mountproto.ProtocolError
	if errors.As(err, &mpe) {
		return alpaca.ErrInvalidOperation
	}
	return alpaca.ErrNotConnected
}
