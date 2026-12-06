package mount

// DeviceState is a coherent snapshot of the Alpaca DeviceState properties,
// built from a single state read (plus one config read for altitude/azimuth).
type DeviceState struct {
	Altitude       float64
	AtHome         bool
	AtPark         bool
	Azimuth        float64
	Declination    float64
	IsPulseGuiding bool
	RightAscension float64
	SideOfPier     int
	Slewing        bool
	Tracking       bool
}

// DeviceState reads the mount once and returns the operational properties the
// Alpaca DeviceState endpoint aggregates, avoiding one serial round-trip per
// property and a mix of different instants. The STATE, CONFIG_GET and meridian
// flip are all bound to the same session (E280, E287).
func (m *Mount) DeviceState() (DeviceState, error) {
	s, cfg, flip, err := m.stateConfig(alpacaFreshness, configFreshness)
	if err != nil {
		return DeviceState{}, err
	}
	alt, az := horizontal(s.Ra, s.Dec, cfg.Config.Lat, s.Lst)

	side := sideOfPier(s, flip)

	return DeviceState{
		Altitude:       alt,
		AtHome:         s.AtHome,
		AtPark:         s.AtPark,
		Azimuth:        az,
		Declination:    s.Dec,
		IsPulseGuiding: s.Guiding,
		RightAscension: s.Ra,
		SideOfPier:     side,
		Slewing:        slewingState(s),
		Tracking:       trackingState(s),
	}, nil
}
