package alpaca

// Alpaca error numbers (official ASCOM ErrorCodes registry, R19).
const (
	ErrNotImplemented     = 1024 // ASCOM "Not Implemented" (0x400)
	ErrInvalidValue       = 1025 // ASCOM "Invalid Value" (0x401)
	ErrValueNotSet        = 1026 // ASCOM "Value Not Set" (0x402)
	ErrNotConnected       = 1031 // ASCOM "Not Connected" (0x407)
	ErrInvalidWhileParked = 1032 // ASCOM "Invalid While Parked" (0x408)
	ErrInvalidOperation   = 1035 // ASCOM "InvalidOperationException" (0x40B)
)

// Alpaca server identity — shared across the device types served by this
// gateway.
const (
	ServerName        = "Mount Panel"
	DriverInfo        = "Mount Panel Alpaca Driver v1.0"
	DriverVersion     = "1.0.0"
	InterfaceVersion  = 4
)

// Fixed gateway bind configuration. The gateway listens on loopback only and
// serves Alpaca on the fixed default port.
const (
	Host = "127.0.0.1"
	Port = 11111
)
