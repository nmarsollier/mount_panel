package mountproto

// Command ids (MOUNT v7, PROTO01_SPECIFICATION §5). id 6 is the unified TRACKING;
// id 7 (TRACKING_UPDATE) is retired and unassigned; id 18 is the Fine/High
// startup-policy selector; id 19 loads the RA-only PEC model and id 20
// activates/deactivates it.
const (
	CmdHandshake     uint32 = 0
	CmdCaps          uint32 = 1
	CmdState         uint32 = 2
	CmdConfigGet     uint32 = 3
	CmdConfigLimits  uint32 = 4
	CmdSlewTo        uint32 = 5
	CmdTracking      uint32 = 6
	CmdTrackingStop  uint32 = 8
	CmdSlewAndTrack  uint32 = 9
	CmdMoveAxis      uint32 = 10
	CmdMoveAxisRenew uint32 = 11
	CmdPulseGuide    uint32 = 12
	CmdStop          uint32 = 13
	CmdSetHome       uint32 = 14
	CmdPark          uint32 = 15
	CmdUnpark        uint32 = 16
	CmdReset         uint32 = 17
	CmdSelectConfig  uint32 = 18
	CmdPecConfig     uint32 = 19
	CmdPecEnable     uint32 = 20
)

// ProtoVersion is the CSV wire protocol version the gateway speaks (MOUNT v7).
const ProtoVersion = 7

// Result codes (MOUNT v7, PROTO01_SPECIFICATION §8).
const (
	ResultOK                   uint8 = 0
	ResultInvalidRequest       uint8 = 1
	ResultHandshakeRequired    uint8 = 2
	ResultIncompatibleProtocol uint8 = 3
	ResultInternal             uint8 = 4
	ResultOutOfRange           uint8 = 10
	ResultInvalidState         uint8 = 11
	ResultPositionUncertain    uint8 = 12
	ResultInvalidAuthorization uint8 = 13
)

var resultNames = map[uint8]string{
	ResultOK:                   "ok",
	ResultInvalidRequest:       "invalid_request",
	ResultHandshakeRequired:    "handshake_required",
	ResultIncompatibleProtocol: "incompatible_protocol",
	ResultInternal:             "internal",
	ResultOutOfRange:           "out_of_range",
	ResultInvalidState:         "invalid_state",
	ResultPositionUncertain:    "position_uncertain",
	ResultInvalidAuthorization: "invalid_authorization",
}

// Wire enum ↔ readable name mappings. The wire is numeric; the model exposes the
// readable names so the layers above keep the familiar vocabulary. Wire state 0 is
// REST (the firmware's MOTORS_STATUS_READY); it is exposed as "ready" to preserve
// the historical UI/Alpaca vocabulary.
var (
	stateNames        = map[uint8]string{0: "ready", 1: "slewing", 2: "tracking", 3: "parked", 4: "error"}
	geometryNames     = map[uint8]string{0: "german", 1: "fork"}
	terminationNames  = map[uint8]string{0: "none", 1: "completed", 2: "stopped", 3: "limit", 4: "fault"}
	policyNames       = map[uint8]string{0: "fine", 1: "high"}
	activeConfigNames = map[uint8]string{0: "fine", 1: "high", 2: "none"}
)

// responseArity is the success-field count per command (the response is
// cmd,id,result + this many fields).
var responseArity = map[uint32]int{
	CmdHandshake:     5,
	CmdCaps:          16,
	CmdState:         26,
	CmdConfigGet:     5,
	CmdConfigLimits:  1,
	CmdSlewTo:        0,
	CmdTracking:      0,
	CmdTrackingStop:  0,
	CmdSlewAndTrack:  0,
	CmdMoveAxis:      0,
	CmdMoveAxisRenew: 2,
	CmdPulseGuide:    0,
	CmdStop:          0,
	CmdSetHome:       0,
	CmdPark:          0,
	CmdUnpark:        0,
	CmdReset:         0,
	CmdSelectConfig:  0,
	CmdPecConfig:     0,
	CmdPecEnable:     0,
}
