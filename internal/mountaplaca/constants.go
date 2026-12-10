package mountaplaca

// Telescope device identity — app-level constants.  This is the logical gateway
// telescope, independent of the physical mount profile (H300, BFT, Monturita all
// expose the same logical identity); the physical mount identity is reported
// separately by the firmware CAPS/STATE.
const (
	deviceName        = "NRM - MOUNT"
	deviceDescription = "NRM - MOUNT — Telescope Controller"
	deviceType        = "Telescope"
	deviceNumber      = 0
	uniqueID          = "nrm-telescope-001"

	apertureArea     = 0.0113 // m^2 (120mm)
	apertureDiameter = 0.120  // m (120mm)
	focalLength      = 0.900  // m (900mm)
)
