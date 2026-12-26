package mountproto

import (
	"encoding/json"
	"strconv"

	"github.com/nmarsollier/mount_panel/internal/database"
)

// commandFamily maps a CSV command id to the audit family string. The family
// vocabulary matches the pre-CSV protocol (capabilities/state/config/control/
// action) so the external audit contract is unchanged. The handshake is connection
// establishment and is not audited.
var commandFamily = map[uint32]string{
	CmdCaps:          "capabilities",
	CmdState:         "state",
	CmdConfigGet:     "config",
	CmdConfigLimits:  "config",
	CmdSlewTo:        "action",
	CmdTracking:      "control",
	CmdTrackingStop:  "control",
	CmdSlewAndTrack:  "action",
	CmdMoveAxis:      "control",
	CmdMoveAxisRenew: "control",
	CmdPulseGuide:    "action",
	CmdStop:          "action",
	CmdSetHome:       "action",
	CmdPark:          "action",
	CmdUnpark:        "action",
	CmdReset:         "action",
	CmdSelectConfig:  "config",
	CmdPecConfig:     "config",
	CmdPecEnable:     "control",
}

// commandDetails builds the typed mount.command detail from the request family and
// the (possibly nil) typed payload. A read command (capabilities, state, config
// read) yields only the envelope columns.
func commandDetails(family string, id uint32, payload any) database.MountCommand {
	if p, ok := payload.(*database.MountCommand); ok {
		p.Family = family
		p.MsgID = id
		return *p
	}
	return database.MountCommand{Family: family, MsgID: id}
}

// recordResponse audits a parsed response with its correlation id.
func recordResponse(family string, id uint32, result uint8, out any) {
	database.Record(database.Event{
		Type:          database.TypeMountResponse,
		Source:        database.SourceMount,
		Subject:       family,
		CorrelationID: strconv.FormatUint(uint64(id), 10),
		Details:       responseDetails(family, id, result, out),
	})
}

// responseDetails builds the typed mount.response detail from the result code and
// the (already parsed) typed response, or only the envelope columns when the
// response carries no extra fields (write commands, error).
func responseDetails(family string, id uint32, result uint8, out any) database.MountResponse {
	resp := database.MountResponse{Family: family, MsgID: id, OK: result == ResultOK}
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
		resp.Capabilities = marshalCaps(o.Caps)
	case *StateResponse:
		resp.State = strPtr(o.State)
		resp.BootID = strPtr(strconv.FormatUint(uint64(o.BootID), 10))
		resp.RaDeg = floatPtr(o.RaDeg)
		resp.DecDeg = floatPtr(o.DecDeg)
		resp.TrackingMaintained = boolPtr(o.TrackingMaintained)
		resp.MoveAxisRaActive = boolPtr(o.MoveAxisRaActive)
		resp.MoveAxisDecActive = boolPtr(o.MoveAxisDecActive)
		resp.PulseGuideRaActive = boolPtr(o.PulseGuideRaActive)
		resp.PulseGuideDecActive = boolPtr(o.PulseGuideDecActive)
		resp.AtHome = boolPtr(o.AtHome)
		resp.PositionUncertain = boolPtr(o.PositionUncertain)
		resp.Power = boolPtr(o.Power)
		resp.OperationID = uint32Ptr(o.OperationID)
		resp.PositioningCompleted = boolPtr(o.PositioningCompleted)
		resp.TerminationReason = strPtr(o.TerminationReason)
		resp.ConfigRev = uint32Ptr(o.ConfigRev)
		resp.RaVelocityDps = floatPtr(o.RaVelocityDps)
		resp.DecVelocityDps = floatPtr(o.DecVelocityDps)
		resp.SelectedPolicy = strPtr(o.SelectedPolicy)
		resp.ActiveConfig = strPtr(o.ActiveConfig)
		resp.RaLimitedDps = floatPtr(o.RaLimitedDps)
		resp.DecLimitedDps = floatPtr(o.DecLimitedDps)
		resp.RaExecDps = floatPtr(o.RaExecDps)
		resp.DecExecDps = floatPtr(o.DecExecDps)
		resp.PecActive = boolPtr(o.PecActive)
		resp.PecVelocityDps = floatPtr(o.PecVelocityDps)
	case *ConfigResponse:
		resp.ConfigRev = uint32Ptr(o.ConfigRev)
		resp.RaMin = floatPtr(o.RaMin)
		resp.RaMax = floatPtr(o.RaMax)
		resp.DecMin = floatPtr(o.DecMin)
		resp.DecMax = floatPtr(o.DecMax)
	}
	return resp
}

// marshalCaps keeps the mechanical capabilities as raw JSON for the
// capabilities_json column.
func marshalCaps(c MountCaps) json.RawMessage {
	b, _ := json.Marshal(struct {
		Geometry             string  `json:"geometry"`
		RaReferenceOffsetDeg float64 `json:"ra_reference_offset_deg"`
		RaHardMin            float64 `json:"ra_hard_min"`
		RaHardMax            float64 `json:"ra_hard_max"`
		DecHardMin           float64 `json:"dec_hard_min"`
		DecHardMax           float64 `json:"dec_hard_max"`
		RaDefMin             float64 `json:"ra_def_min"`
		RaDefMax             float64 `json:"ra_def_max"`
		DecDefMin            float64 `json:"dec_def_min"`
		DecDefMax            float64 `json:"dec_def_max"`
		FineVelocityDps      float64 `json:"fine_velocity_dps"`
		HighVelocityDps      float64 `json:"high_velocity_dps"`
		FineResolutionArcsec float64 `json:"fine_resolution_arcsec"`
		HighResolutionArcsec float64 `json:"high_resolution_arcsec"`
		AccelDps2            float64 `json:"accel_dps2"`
	}{
		Geometry:             c.Geometry,
		RaReferenceOffsetDeg: c.RaReferenceOffsetDeg,
		RaHardMin:            c.RaHardMin,
		RaHardMax:            c.RaHardMax,
		DecHardMin:           c.DecHardMin,
		DecHardMax:           c.DecHardMax,
		RaDefMin:             c.RaDefMin,
		RaDefMax:             c.RaDefMax,
		DecDefMin:            c.DecDefMin,
		DecDefMax:            c.DecDefMax,
		FineVelocityDps:      c.FineVelocityDps,
		HighVelocityDps:      c.HighVelocityDps,
		FineResolutionArcsec: c.FineResolutionArcsec,
		HighResolutionArcsec: c.HighResolutionArcsec,
		AccelDps2:            c.AccelDps2,
	})
	return b
}

func strPtr(v string) *string     { return &v }
func intPtr(v int) *int           { return &v }
func boolPtr(v bool) *bool        { return &v }
func floatPtr(v float64) *float64 { return &v }
func uint32Ptr(v uint32) *uint32  { return &v }
