package alpaca

// Alpaca error numbers (ASCOM standard).
const (
	ErrNotImplemented    = 1024
	ErrInvalidValue      = 1025
	ErrNotConnected      = 1027 // ASCOM "Not Connected" (0x403)
	ErrInvalidOperation  = 1035 // ASCOM "InvalidOperationException" (0x40B)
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
