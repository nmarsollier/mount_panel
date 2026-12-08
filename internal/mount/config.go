package mount

import "github.com/nmarsollier/mount_panel/internal/mountproto"

// Limits returns the operational limits (deg) with the config revision, from the
// cached CONFIG_GET snapshot.
func (m *Mount) Limits() (*mountproto.ConfigResponse, error) {
	return m.config(configFreshness)
}

// SiteLatitude returns the configured site latitude in degrees (gateway-owned), or
// zero when not configured.
func (m *Mount) SiteLatitude() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.site.lat == nil {
		return 0
	}
	return *m.site.lat
}

// SiteLongitude returns the configured site longitude in degrees (east +), or zero
// when not configured.
func (m *Mount) SiteLongitude() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.site.lon == nil {
		return 0
	}
	return *m.site.lon
}

// SiteElevation returns the configured site elevation in metres.
func (m *Mount) SiteElevation() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.site.elevation
}

// GuideRateRA returns the RA guide rate in deg/s (gateway-owned).
func (m *Mount) GuideRateRA() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.guideRateRa
}

// GuideRateDec returns the DEC guide rate in deg/s (gateway-owned).
func (m *Mount) GuideRateDec() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.guideRateDec
}
