// Package dual_scope implements the dual-scope optical alignment: it calibrates
// the relative pointing between a main telescope and a wide-field guidescope from
// two N.I.N.A. plate-solves and computes adjusted guidescope coordinates so the
// main telescope centres a chosen object. It never moves or syncs a mount.
package dual_scope

// Instrument identifies one optical configuration by its stable N.I.N.A. profile
// ID (preferred) plus the profile name and camera name for display/fallback.
type Instrument struct {
	ProfileID   string `json:"profile_id"`
	ProfileName string `json:"profile_name"`
	CameraName  string `json:"camera_name"`
}

// Calibration is the single persisted dual-scope optical calibration.
type Calibration struct {
	Main             Instrument `json:"main"`
	Guide            Instrument `json:"guide"`
	Offset           Offset     `json:"offset"`
	ThetaM           float64    `json:"theta_m"`       // main position angle (deg)
	GuidePA          float64    `json:"guide_pa"`      // guide position angle (deg)
	MainRADeg        float64    `json:"main_ra_deg"`   // J2000
	MainDecDeg       float64    `json:"main_dec_deg"`  // J2000
	GuideRADeg       float64    `json:"guide_ra_deg"`  // J2000
	GuideDecDeg      float64    `json:"guide_dec_deg"` // J2000
	AngularOffsetDeg float64    `json:"angular_offset_deg"`
	SideOfPier       string     `json:"side_of_pier"`   // mount side at calibration
	AlignmentMode    string     `json:"alignment_mode"` // mount geometry
	MountName        string     `json:"mount_name"`     // controlled telescope identity
	MountDisplayName string     `json:"mount_display_name"`
	MountDeviceId    string     `json:"mount_device_id"`
}

// Object is a resolved astronomical object in J2000 coordinates (degrees).
type Object struct {
	Name string  `json:"name"`
	RA   float64 `json:"ra_deg"`
	Dec  float64 `json:"dec_deg"`
}

// Adjustment is the original vs adjusted coordinate pair for one target.
type Adjustment struct {
	OriginalRA  float64 `json:"original_ra_deg"`
	OriginalDec float64 `json:"original_dec_deg"`
	AdjustedRA  float64 `json:"adjusted_ra_deg"`
	AdjustedDec float64 `json:"adjusted_dec_deg"`
	Offset      Offset  `json:"offset"`
	Flipped     bool    `json:"flipped"`    // the 180° flip rotation was applied
	FlipKnown   bool    `json:"flip_known"` // whether the flip decision is reliable
}
