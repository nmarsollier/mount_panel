package mount

import (
	"math"
)

// julianDate converts a fractional unix instant (seconds, may be fractional) to a
// Julian Date. Sub-second precision is preserved so LST/GMST do not degrade at low
// tracking rates.
func julianDate(unixSeconds float64) float64 {
	return unixSeconds/86400.0 + 2440587.5
}

// gmstHours computes Greenwich Mean Sidereal Time in hours (USNO approximation).
func gmstHours(jd float64) float64 {
	T := (jd - 2451545.0) / 36525.0
	gmst := 280.46061837 + 360.98564736629*(jd-2451545.0) +
		0.000387933*T*T - (T*T*T)/38710000.0
	gmst = math.Mod(gmst, 360.0)
	if gmst < 0 {
		gmst += 360.0
	}
	return gmst / 15.0
}

// lstHours computes Local Mean Sidereal Time in hours at a longitude and a
// fractional unix instant. It is the single shared LST used by both the geometry
// and the disconnected-UI fallback.
func lstHours(lonDeg, unixSeconds float64) float64 {
	lst := gmstHours(julianDate(unixSeconds)) + lonDeg/15.0
	lst = math.Mod(lst, 24.0)
	if lst < 0 {
		lst += 24.0
	}
	return lst
}

// horizontal computes altitude and azimuth (degrees) from an equatorial
// position, site latitude and the local sidereal time.
func horizontal(raHours, decDeg, latDeg, lst float64) (alt, az float64) {
	haRad := (lst - raHours) * 15.0 * math.Pi / 180.0
	decRad := decDeg * math.Pi / 180.0
	latRad := latDeg * math.Pi / 180.0

	altRad := math.Asin(math.Sin(decRad)*math.Sin(latRad) +
		math.Cos(decRad)*math.Cos(latRad)*math.Cos(haRad))
	alt = altRad * 180.0 / math.Pi

	cosAz := (math.Sin(decRad) - math.Sin(altRad)*math.Sin(latRad)) /
		(math.Cos(altRad) * math.Cos(latRad))
	cosAz = math.Max(-1, math.Min(1, cosAz))
	azRad := math.Acos(cosAz)
	if math.Sin(haRad) > 0 {
		azRad = 2*math.Pi - azRad
	}
	az = azRad * 180.0 / math.Pi
	return alt, az
}

// Altitude returns the current telescope altitude in degrees, reconstructed from
// the mechanical axis position via the Go geometry. An uncertain mechanical
// reference yields ErrPositionUncertain (CP5-R03/R04).
func (m *Mount) Altitude() (float64, error) {
	o, err := m.observe(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	if err := o.requireSite(); err != nil {
		return 0, err
	}
	if o.state.PositionUncertain {
		return 0, ErrPositionUncertain
	}
	eq := equatorial(o.caps, o.site, o.state, o.sync)
	lst := lstHours(o.site.lon, o.site.unixSec)
	alt, _ := horizontal(eq.RaHours, eq.DecDeg, o.site.lat, lst)
	return alt, nil
}

// Azimuth returns the current telescope azimuth in degrees (0 = North).
// An uncertain mechanical reference yields ErrPositionUncertain (CP5-R03/R04).
func (m *Mount) Azimuth() (float64, error) {
	o, err := m.observe(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	if err := o.requireSite(); err != nil {
		return 0, err
	}
	if o.state.PositionUncertain {
		return 0, ErrPositionUncertain
	}
	eq := equatorial(o.caps, o.site, o.state, o.sync)
	lst := lstHours(o.site.lon, o.site.unixSec)
	_, az := horizontal(eq.RaHours, eq.DecDeg, o.site.lat, lst)
	return az, nil
}

// SiderealTime returns the local mean sidereal time in hours, computed from the
// gateway-owned site and time. An unconfigured site or a disconnected mount reads
// as an error, never a fabricated reading.
func (m *Mount) SiderealTime() (float64, error) {
	o, err := m.observe(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	if err := o.requireSite(); err != nil {
		return 0, err
	}
	return lstHours(o.site.lon, o.site.unixSec), nil
}
