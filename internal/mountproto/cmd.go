package mountproto

// Command ids (PROTO01 §5).
const (
	CmdHandshake    uint32 = 0
	CmdCapabilities uint32 = 1
	CmdState        uint32 = 2
	CmdConfigGet    uint32 = 3
	CmdConfigSite   uint32 = 4
	CmdConfigGuide  uint32 = 5
	CmdConfigUTC    uint32 = 6
	CmdTracking     uint32 = 7
	CmdMoveAxis     uint32 = 8
	CmdMoveAxisBoth uint32 = 9
	CmdStop         uint32 = 10
	CmdGoto         uint32 = 11
	CmdGuide        uint32 = 12
	CmdHome         uint32 = 13
	CmdPark         uint32 = 14
	CmdUnpark       uint32 = 15
	CmdSync         uint32 = 16
	CmdReset        uint32 = 17
	CmdMove         uint32 = 18
	CmdLimits       uint32 = 19
	CmdQuerySide    uint32 = 20
)

// ProtoVersion is the CSV wire protocol version the gateway speaks.
const ProtoVersion = 2

// Result codes (PROTO01 §8).
const (
	ResultOK                      uint8 = 0
	ResultInvalidRequest          uint8 = 1
	ResultHandshakeRequired       uint8 = 2
	ResultIncompatibleProtocol    uint8 = 3
	ResultInternal                uint8 = 4
	ResultTimeNotSynced           uint8 = 10
	ResultTargetUnreachable       uint8 = 11
	ResultMeridianFlipUnsupported uint8 = 12
	ResultErrorState              uint8 = 13
	ResultNotReady                uint8 = 14
	ResultGuideRateZero           uint8 = 15
	ResultDurationOutOfRange      uint8 = 16
	ResultDegreesZero             uint8 = 17
	ResultOutOfRange              uint8 = 18
	ResultParked                  uint8 = 19
	ResultBusy                    uint8 = 20
	ResultInvalidAxis             uint8 = 21
	ResultSyncUnsupported         uint8 = 22
	ResultGuideRateTooHigh        uint8 = 23
)

var resultNames = map[uint8]string{
	ResultOK:                      "ok",
	ResultInvalidRequest:          "invalid_request",
	ResultHandshakeRequired:       "handshake_required",
	ResultIncompatibleProtocol:    "incompatible_protocol",
	ResultInternal:                "internal",
	ResultTimeNotSynced:           "time_not_synced",
	ResultTargetUnreachable:       "target_unreachable",
	ResultMeridianFlipUnsupported: "meridian_flip_unsupported",
	ResultErrorState:              "error_state",
	ResultNotReady:                "not_ready",
	ResultGuideRateZero:           "guide_rate_zero",
	ResultDurationOutOfRange:      "duration_out_of_range",
	ResultDegreesZero:             "degrees_zero",
	ResultOutOfRange:              "out_of_range",
	ResultParked:                  "parked",
	ResultBusy:                    "busy",
	ResultInvalidAxis:             "invalid_axis",
	ResultSyncUnsupported:         "sync_unsupported",
	ResultGuideRateTooHigh:        "guide_rate_too_high",
}

// Wire enum ↔ readable name mappings. The wire is numeric; the model exposes the
// readable names so the layers above keep the familiar string vocabulary.
var (
	stateNames    = map[uint8]string{0: "ready", 1: "slewing", 2: "tracking", 3: "parked", 4: "error"}
	trackingNames = map[uint8]string{0: "none", 1: "sidereal", 2: "lunar", 3: "solar"}
	trackingCodes = map[string]uint8{"none": 0, "sidereal": 1, "lunar": 2, "solar": 3}
	geometryNames = map[uint8]string{0: "german", 1: "fork"}
	pierNames     = map[uint8]string{0: "east", 1: "west", 2: "unknown"}
	// querySideNames is the QUERY_SIDE result enum: east/west only (never
	// unknown), per the mount spec §5.19 (E199).
	querySideNames = map[uint8]string{0: "east", 1: "west"}

	axisCodes       = map[string]uint8{"ra": 0, "dec": 1}
	directionCodes  = map[string]uint8{"north": 0, "south": 1, "east": 2, "west": 3}
	sideCodes       = map[string]uint8{"auto": 0, "east": 1, "west": 2}
	scopeCodes      = map[string]uint8{"all": 0, "manual": 1}
	limitParamCodes = map[string]uint8{
		"set_home": 0, "set_ra_left": 1, "set_ra_right": 2,
		"set_dec_left": 3, "set_dec_right": 4, "clear_limits": 5,
	}
)

// responseArity is the success-field count per command (the response is
// cmd,id,result + this many fields).
var responseArity = map[uint32]int{
	CmdHandshake: 5, CmdCapabilities: 27, CmdState: 27,
	CmdConfigGet: 7, CmdConfigSite: 1, CmdConfigGuide: 1, CmdConfigUTC: 1,
	CmdTracking: 0, CmdMoveAxis: 0, CmdMoveAxisBoth: 0,
	CmdStop: 0, CmdGoto: 0, CmdGuide: 0, CmdHome: 0, CmdPark: 0,
	CmdUnpark: 0, CmdSync: 0, CmdReset: 0, CmdMove: 0, CmdLimits: 0,
	CmdQuerySide: 1,
}
