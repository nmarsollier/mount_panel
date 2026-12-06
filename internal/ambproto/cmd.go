package ambproto

// Command ids (AMB spec §5). Id 1 is the reserved CAPABILITIES slot and has no
// command; any other id answers INVALID_REQUEST.
const (
	CmdHandshake        uint32 = 0
	CmdStateDevice      uint32 = 2
	CmdStateEnvironment uint32 = 3
	CmdStateVibration   uint32 = 4
	CmdStateOrientation uint32 = 5
	CmdReset            uint32 = 17
	CmdBootloader       uint32 = 24
)

// ProtoVersion is the CSV wire protocol version the gateway speaks.
const ProtoVersion = 2

// Result codes (AMB spec §8). Codes 0–4 are the common catalog; AMB emits no
// domain codes beyond INTERNAL (4).
const (
	ResultOK                   uint8 = 0
	ResultInvalidRequest       uint8 = 1
	ResultHandshakeRequired    uint8 = 2
	ResultIncompatibleProtocol uint8 = 3
	ResultInternal             uint8 = 4
)

var resultNames = map[uint8]string{
	ResultOK:                   "ok",
	ResultInvalidRequest:       "invalid_request",
	ResultHandshakeRequired:    "handshake_required",
	ResultIncompatibleProtocol: "incompatible_protocol",
	ResultInternal:             "internal",
}

// Wire enum name maps (§6). The sensor `error` enum is not mapped to a plain
// name here: it maps to an external error string (nil/"SENSOR_ABSENT"/
// "SENSOR_FAULT") via parseState.sensorError.
var (
	healthNames = map[uint8]string{0: "ok", 1: "fault"}

	resetReasonNames = map[uint8]string{
		0: "power_on", 1: "software", 2: "panic", 3: "brownout",
		4: "watchdog", 5: "usb", 6: "unknown",
	}

	isoZoneNames = map[uint8]string{0: "A", 1: "B", 2: "C", 3: "D"}
)

// responseArity is the success-field count per command (the response is
// cmd,id,result + this many fields).
var responseArity = map[uint32]int{
	CmdHandshake:        5,
	CmdStateDevice:      4,
	CmdStateEnvironment: 5,
	CmdStateVibration:   20,
	CmdStateOrientation: 6,
	CmdReset:            0,
	CmdBootloader:       0,
}
