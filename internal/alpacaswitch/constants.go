package alpacaswitch

// Switch device identity — app-level constants. The unified logical Switch
// device exposes capabilities contributed by FAN, AMB and EAF under one
// ISwitchV3 device; the name reflects the logical device, not a single physical
// provider.
const (
	deviceName        = "NRM SWITCH"
	deviceDescription = "NRM SWITCH — Unified Switch Controller"
	uniqueID          = "nrm-switch"
	interfaceVersion  = 3 // ISwitchV3
)
