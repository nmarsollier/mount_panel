package alpacatelescope

// Telescope device identity — app-level constants.  This is the logical gateway
// telescope, independent of the physical mount profile (H300, BFT, Monturita all
// expose the same logical identity); the physical mount identity is reported
// separately by the firmware CAPS/STATE.
const (
	deviceName        = "NRM TELESCOPE"
	deviceDescription = "NRM TELESCOPE — Telescope Controller"
	deviceType        = "Telescope"
	deviceNumber      = 0
	uniqueID          = "nrm-telescope"
	interfaceVersion  = 4 // ITelescopeV4
)

// TelescopeName returns the logical Alpaca telescope name — the identity the
// gateway exposes to N.I.N.A., independent of the physical mount profile.
func TelescopeName() string { return deviceName }

// TelescopeUniqueID returns the logical Alpaca telescope unique identifier.
func TelescopeUniqueID() string { return uniqueID }
