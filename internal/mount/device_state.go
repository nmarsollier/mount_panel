package mount

// DeviceState is a coherent snapshot of the Alpaca DeviceState properties, built
// from a single coherent observation (E280, E287). PositionUncertain reports the
// firmware mechanical-reference validity; the Alpaca layer omits the reconstructed
// coordinate properties when it is true (CP5-R03/R04).
type DeviceState struct {
	Altitude          float64
	AtHome            bool
	AtPark            bool
	Azimuth           float64
	Declination       float64
	IsPulseGuiding    bool
	PositionUncertain bool
	RightAscension    float64
	SideOfPier        int
	Slewing           bool
	Tracking          bool
}

// DeviceState reads the mount once and returns the operational properties the
// Alpaca DeviceState endpoint aggregates, avoiding one serial round-trip per
// property and a mix of different instants.
func (m *Mount) DeviceState() (DeviceState, error) {
	o, err := m.observe(alpacaFreshness)
	if err != nil {
		return DeviceState{}, err
	}
	if err := o.requireSite(); err != nil {
		return DeviceState{}, err
	}
	eq := equatorial(o.caps, o.site, o.state, o.sync)
	lst := lstHours(o.site.lon, o.site.unixSec)
	alt, az := horizontal(eq.RaHours, eq.DecDeg, o.site.lat, lst)

	return DeviceState{
		Altitude:          alt,
		AtHome:            o.state.AtHome,
		AtPark:            o.state.State == "parked",
		Azimuth:           az,
		Declination:       eq.DecDeg,
		IsPulseGuiding:    o.state.PulseGuideRaActive || o.state.PulseGuideDecActive,
		PositionUncertain: o.state.PositionUncertain,
		RightAscension:    eq.RaHours,
		SideOfPier:        sideOfPier(o.state, o.meridianFlip),
		Slewing:           slewingState(o.state),
		Tracking:          trackingState(o.state),
	}, nil
}
