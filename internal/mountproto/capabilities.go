package mountproto

import "context"

// CapabilitiesResponse is the answer to a capabilities request: the shared
// identification header (device_type, device_id, name, firmware_version) plus
// mount-specific capabilities, read once at connection time.
type CapabilitiesResponse struct {
	Type            string    `json:"type"`
	ID              uint32    `json:"id"`
	OK              bool      `json:"ok"`
	Error           string    `json:"error"`
	BootID          string    `json:"boot_id"`
	Proto           int       `json:"proto"`
	DeviceType      string    `json:"device_type"`
	DeviceID        string    `json:"device_id"`
	Name            string    `json:"name"`
	FirmwareVersion string    `json:"firmware_version"`
	Capabilities    MountCaps `json:"capabilities"`
}

// MountCaps is the mount-specific part of the capabilities response.
type MountCaps struct {
	Axes                []string  `json:"axes"`
	Geometry            string    `json:"geometry"`
	GearRatio           float64   `json:"gear_ratio"`
	FullStepDeg         float64   `json:"full_step_deg"`
	CanonicalMicrosteps uint      `json:"canonical_microsteps"`
	SlewMicrosteps      uint      `json:"slew_microsteps"`
	SlewSpeedsDps       []float64 `json:"slew_speeds_dps"`
	MoveAxisSpeedsDps   []float64 `json:"move_axis_speeds_dps"`
	TrackingModes       []string  `json:"tracking_modes"`
	Slew                SlewRamp  `json:"slew"`
	MechanicalLimits    LimitsDeg `json:"mechanical_limits_deg"`
	DefaultLimits       LimitsDeg `json:"default_limits_deg"`
	Caps                struct {
		Guide    bool `json:"guide"`
		Home     bool `json:"home"`
		Park     bool `json:"park"`
		Unpark   bool `json:"unpark"`
		MoveAxis bool `json:"move_axis"`
		Slew     bool `json:"slew"`
		Tracking bool `json:"tracking"`
		Sync     bool `json:"sync"`
		// MeridianFlip is a pointer so an absent field (old firmware) is
		// distinguishable from an explicit false (fork).
		MeridianFlip *bool `json:"meridian_flip"`
		PierSide     bool  `json:"pier_side"`
		MotorsSwitch bool  `json:"motors_switch"`
	} `json:"caps"`
}

// SlewRamp is the slew acceleration/deceleration envelope, read straight from
// the firmware's mount profile so the client can predict slew duration.
type SlewRamp struct {
	MinSpeedDps       float64 `json:"min_speed_dps"`
	ShortDistanceDeg  float64 `json:"short_distance_deg"`
	GentleDistanceDeg float64 `json:"gentle_distance_deg"`
	GentleMaxDps      float64 `json:"gentle_max_dps"`
	AccelDistanceDeg  float64 `json:"accel_distance_deg"`
	DecelDistanceDeg  float64 `json:"decel_distance_deg"`
}

// LimitsDeg is a per-axis envelope in degrees (mechanical or default), also read
// from the mount profile.
type LimitsDeg struct {
	RaMin  float64 `json:"ra_min"`
	RaMax  float64 `json:"ra_max"`
	DecMin float64 `json:"dec_min"`
	DecMax float64 `json:"dec_max"`
}

// Capabilities asks the mount for its identity and static capabilities.
func (c *Client) Capabilities() (*CapabilitiesResponse, error) {
	out := &CapabilitiesResponse{}
	if err := c.request(context.Background(), "capabilities", nil, out); err != nil {
		return nil, err
	}
	return out, nil
}
