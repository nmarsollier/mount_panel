package eafproto

// Command ids (EAF spec §5). Note BOOTLOADER is 22 — the EAF-specific number,
// distinct from the FAN (7) and AMB (24) ids.
const (
	CmdHandshake    uint32 = 0
	CmdCapabilities uint32 = 1
	CmdState        uint32 = 2
	CmdStop         uint32 = 10
	CmdReset        uint32 = 17
	CmdMove         uint32 = 18
	CmdEnable       uint32 = 21
	CmdBootloader   uint32 = 22
)

// ProtoVersion is the CSV wire protocol version the gateway speaks.
const ProtoVersion = 3

// Result codes (EAF spec §6). Codes 0–4 are the common catalog; 13, 18, 20 are
// reused from the mount domain; 30 and 31 are EAF-specific.
const (
	ResultOK                   uint8 = 0
	ResultInvalidRequest       uint8 = 1
	ResultHandshakeRequired    uint8 = 2
	ResultIncompatibleProtocol uint8 = 3
	ResultInternal             uint8 = 4
	ResultErrorState           uint8 = 13
	ResultOutOfRange           uint8 = 18
	ResultBusy                 uint8 = 20
	ResultDisabled             uint8 = 30
	ResultCounterChanged       uint8 = 31
)

var resultNames = map[uint8]string{
	ResultOK:                   "ok",
	ResultInvalidRequest:       "invalid_request",
	ResultHandshakeRequired:    "handshake_required",
	ResultIncompatibleProtocol: "incompatible_protocol",
	ResultInternal:             "internal",
	ResultErrorState:           "error_state",
	ResultOutOfRange:           "out_of_range",
	ResultBusy:                 "busy",
	ResultDisabled:             "disabled",
	ResultCounterChanged:       "counter_changed",
}

// Fault codes (EAF spec §7.2): the three-value fault, preserving the
// recoverable-vs-latched distinction. Exposed as numeric codes so the model can
// map them to the owner-approved Status.Health strings.
const (
	FaultNone        uint8 = 0
	FaultRecoverable uint8 = 1
	FaultLatched     uint8 = 2
)

// Wire enum name maps (§7.2). state and op_status map to stable strings; fault
// is exposed as its numeric code (see FaultNone/Recoverable/Latched above).
var (
	stateNames = map[uint8]string{
		0: "ready", 1: "busy", 2: "disabled", 3: "error",
	}
	opStatusNames = map[uint8]string{
		0: "idle", 1: "running", 2: "completed", 3: "cancelled", 4: "failed",
	}
)

// responseArity is the success-field count per command (the response is
// cmd,id,result + this many fields).
var responseArity = map[uint32]int{
	CmdHandshake:    5,
	CmdCapabilities: 8,
	CmdState:        12,
	CmdStop:         0,
	CmdReset:        0,
	CmdMove:         0,
	CmdEnable:       0,
	CmdBootloader:   0,
}
