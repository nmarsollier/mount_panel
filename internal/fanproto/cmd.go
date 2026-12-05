package fanproto

// Command ids (FAN spec §6).
const (
	CmdHandshake    uint32 = 0
	CmdCapabilities uint32 = 1
	CmdState        uint32 = 2
	CmdConfigGet    uint32 = 3
	CmdMode         uint32 = 4
	CmdSpeed        uint32 = 5
	CmdBootloader   uint32 = 7
	CmdReset        uint32 = 17
)

// ProtoVersion is the CSV wire protocol version the gateway speaks.
const ProtoVersion = 2

// Result codes (FAN spec §9). Common codes 0–3 are shared; 13, 18, 20 are the
// fan-domain codes it reuses from the mount catalog.
const (
	ResultOK                   uint8 = 0
	ResultInvalidRequest       uint8 = 1
	ResultHandshakeRequired    uint8 = 2
	ResultIncompatibleProtocol uint8 = 3
	ResultErrorState           uint8 = 13
	ResultOutOfRange           uint8 = 18
	ResultBusy                 uint8 = 20
)

var resultNames = map[uint8]string{
	ResultOK:                   "ok",
	ResultInvalidRequest:       "invalid_request",
	ResultHandshakeRequired:    "handshake_required",
	ResultIncompatibleProtocol: "incompatible_protocol",
	ResultErrorState:           "error_state",
	ResultOutOfRange:           "out_of_range",
	ResultBusy:                 "busy",
}

// modeNames maps the wire mode enum to the model's readable names; modeCodes is
// the inverse for outbound requests.
var (
	modeNames = map[uint8]string{0: "off", 1: "auto", 2: "manual"}
	modeCodes = map[string]uint8{"off": 0, "auto": 1, "manual": 2}

	resetReasonNames = map[uint8]string{
		0: "power_on", 1: "software", 2: "panic", 3: "brownout",
		4: "watchdog", 5: "usb", 6: "unknown",
	}
)

// responseArity is the success-field count per command (the response is
// cmd,id,result + this many fields).
var responseArity = map[uint32]int{
	CmdHandshake:    5,
	CmdCapabilities: 6,
	CmdState:        12,
	CmdConfigGet:    1,
	CmdMode:         0,
	CmdSpeed:        0,
	CmdBootloader:   0,
	CmdReset:        0,
}
