package mountproto

import (
	"encoding/json"
	"strconv"

	"github.com/nmarsollier/mount_panel/internal/events"
)

// commandFamily maps a CSV command id to the audit family string. The family
// vocabulary matches the pre-CSV protocol (capabilities/state/config/control/
// action/query) so the external audit contract is unchanged. The handshake is
// connection establishment and is not audited.
var commandFamily = map[uint32]string{
	CmdCapabilities: "capabilities",
	CmdState:        "state",
	CmdConfigGet:    "config",
	CmdConfigSite:   "config",
	CmdConfigGuide:  "config",
	CmdConfigUTC:    "config",
	CmdTracking:     "control",
	CmdMoveAxis:     "control",
	CmdMoveAxisBoth: "control",
	CmdStop:         "action",
	CmdGoto:         "action",
	CmdGuide:        "action",
	CmdHome:         "action",
	CmdPark:         "action",
	CmdUnpark:       "action",
	CmdSync:         "action",
	CmdReset:        "action",
	CmdMove:         "action",
	CmdLimits:       "action",
	CmdQuerySide:    "query",
}

// commandDetails builds the typed mount.command detail from the request family
// and its (possibly nil) typed payload. A family with a bare request
// (capabilities, state, config read, query) yields only the envelope columns.
func commandDetails(family string, id uint32, payload any) events.MountCommand {
	cmd := events.MountCommand{Family: family, MsgID: id}
	switch p := payload.(type) {
	case ConfigRequest:
		cmd.Lat = p.Lat
		cmd.Lon = p.Lon
		cmd.Elevation = p.Elevation
		cmd.GuideRateRa = p.GuideRateRa
		cmd.GuideRateDec = p.GuideRateDec
		cmd.Utc = p.Utc
	case ControlRequest:
		cmd.Tracking = p.Tracking
		cmd.ManualRaDps = p.ManualRaDps
		cmd.ManualDecDps = p.ManualDecDps
	case ActionRequest:
		cmd.Action = p.Action
		cmd.Scope = p.Scope
		cmd.Ra = p.Ra
		cmd.Dec = p.Dec
		cmd.Speed = p.Speed
		cmd.Direction = p.Direction
		cmd.DurationMs = p.DurationMs
		cmd.Axis = p.Axis
		cmd.Degrees = p.Degrees
		cmd.Param = p.Param
	}
	return cmd
}

// recordResponse audits a parsed response with its correlation id.
func recordResponse(family string, id uint32, result uint8, out any) {
	events.Record(events.Event{
		Type:          events.TypeMountResponse,
		Source:        events.SourceMount,
		Subject:       family,
		CorrelationID: strconv.FormatUint(uint64(id), 10),
		Details:       responseDetails(family, id, result, out),
	})
}

// responseDetails builds the typed mount.response detail from the result code
// and the (already parsed) typed response, or only the envelope columns when
// the response carries no extra fields (control, action, query, error).
func responseDetails(family string, id uint32, result uint8, out any) events.MountResponse {
	resp := events.MountResponse{Family: family, MsgID: id, OK: result == ResultOK}
	if result != ResultOK {
		resp.Error = resultNames[result]
	}
	switch o := out.(type) {
	case *CapabilitiesResponse:
		boot := strconv.FormatUint(uint64(o.BootID), 10)
		resp.BootID = &boot
		resp.Proto = intPtr(o.Proto)
		resp.DeviceType = strPtr(o.DeviceType)
		resp.DeviceID = strPtr(o.DeviceID)
		resp.Name = strPtr(o.Name)
		resp.FirmwareVersion = strPtr(o.FirmwareVersion)
		caps := o.Capabilities.Caps
		resp.CapGuide = boolPtr(caps.Guide)
		resp.CapHome = boolPtr(caps.Home)
		resp.CapPark = boolPtr(caps.Park)
		resp.CapUnpark = boolPtr(caps.Unpark)
		resp.CapMoveAxis = boolPtr(caps.MoveAxis)
		resp.CapSlew = boolPtr(caps.Slew)
		resp.CapTracking = boolPtr(caps.Tracking)
		resp.CapSync = boolPtr(caps.Sync)
		resp.CapMeridianFlip = boolPtr(caps.MeridianFlip)
		resp.Capabilities = marshalCaps(o.Capabilities)
	case *StateResponse:
		resp.State = strPtr(o.State)
		resp.Tracking = strPtr(o.Tracking)
		resp.RaSteps = int64Ptr(o.RaSteps)
		resp.DecSteps = int64Ptr(o.DecSteps)
		resp.RaAxisDeg = floatPtr(o.RaAxisDeg)
		resp.DecAxisDeg = floatPtr(o.DecAxisDeg)
		resp.Ra = floatPtr(o.Ra)
		resp.Dec = floatPtr(o.Dec)
		resp.Lst = floatPtr(o.Lst)
		resp.PierSide = strPtr(o.PierSide)
		resp.RaSpeedDps = floatPtr(o.RaSpeedDps)
		resp.DecSpeedDps = floatPtr(o.DecSpeedDps)
		resp.Guiding = boolPtr(o.Guiding)
		resp.AtHome = boolPtr(o.AtHome)
		resp.AtPark = boolPtr(o.AtPark)
		resp.Power = boolPtr(o.Power)
		resp.TimeValid = boolPtr(o.TimeValid)
		resp.PositionUncertain = boolPtr(o.PositionUncertain)
		resp.Microsteps = uint32Ptr(o.Microsteps)
		resp.GuideTruncated = boolPtr(o.GuideTruncated)
		resp.RaMin = floatPtr(o.Limits.RaMin)
		resp.RaMax = floatPtr(o.Limits.RaMax)
		resp.DecMin = floatPtr(o.Limits.DecMin)
		resp.DecMax = floatPtr(o.Limits.DecMax)
		resp.ConfigRev = uint32Ptr(o.ConfigRev)
		resp.UptimeMs = uint64Ptr(o.UptimeMs)
	case *ConfigResponse:
		resp.ConfigRev = uint32Ptr(o.ConfigRev)
		resp.Utc = strPtr(o.Utc)
		resp.Lat = floatPtr(o.Config.Lat)
		resp.Lon = floatPtr(o.Config.Lon)
		resp.Elevation = intPtr(o.Config.Elevation)
		resp.GuideRateRa = floatPtr(o.Config.GuideRateRa)
		resp.GuideRateDec = floatPtr(o.Config.GuideRateDec)
	}
	return resp
}

// marshalCaps keeps the non-boolean capabilities (the caps booleans are already
// columns) as raw JSON for the capabilities_json column.
func marshalCaps(c MountCaps) json.RawMessage {
	b, _ := json.Marshal(struct {
		Geometry            string    `json:"geometry"`
		GearRatio           float64   `json:"gear_ratio"`
		FullStepDeg         float64   `json:"full_step_deg"`
		CanonicalMicrosteps uint32    `json:"canonical_microsteps"`
		SlewSpeedsDps       []float64 `json:"slew_speeds_dps"`
		MoveAxisSpeedsDps   []float64 `json:"move_axis_speeds_dps"`
		MoveAxisMaxDps      float64   `json:"move_axis_max_dps"`
		Slew                SlewRamp  `json:"slew"`
		MechanicalLimits    LimitsDeg `json:"mechanical_limits_deg"`
		DefaultLimits       LimitsDeg `json:"default_limits_deg"`
		Caps                CapsFlags `json:"caps"`
	}{
		Geometry:            c.Geometry,
		GearRatio:           c.GearRatio,
		FullStepDeg:         c.FullStepDeg,
		CanonicalMicrosteps: c.CanonicalMicrosteps,
		SlewSpeedsDps:       c.SlewSpeedsDps,
		MoveAxisSpeedsDps:   c.MoveAxisSpeedsDps,
		MoveAxisMaxDps:      c.MoveAxisMaxDps,
		Slew:                c.Slew,
		MechanicalLimits:    c.MechanicalLimits,
		DefaultLimits:       c.DefaultLimits,
		Caps:                c.Caps,
	})
	return b
}

func strPtr(v string) *string     { return &v }
func intPtr(v int) *int           { return &v }
func boolPtr(v bool) *bool        { return &v }
func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }
func uint32Ptr(v uint32) *uint32  { return &v }
func uint64Ptr(v uint64) *uint64  { return &v }
