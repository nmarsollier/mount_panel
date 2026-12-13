package mount

// SetSite updates the gateway-owned site location (D08) and persists it atomically
// with the in-memory publication. Setting both coordinates establishes a confirmed
// astronomical site.
func (m *Mount) SetSite(lat, lon, elevation float64) error {
	if !isFinite(lat) || lat < -90 || lat > 90 {
		return invalidValue("SiteLatitude out of range [-90,90]")
	}
	if !isFinite(lon) || lon < -180 || lon > 180 {
		return invalidValue("SiteLongitude out of range [-180,180]")
	}
	if !isFinite(elevation) || elevation < minSiteElevation || elevation > maxSiteElevation {
		return invalidValue("SiteElevation out of range [-300,10000]")
	}
	// Serialize the site change with opMu so the astronomical reference invalidation
	// is atomic with respect to GOTO planning/admission and Sync (R20).
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.SiteLat = &lat
	next.SiteLon = &lon
	next.SiteElevation = &elevation
	return m.updateConfig(next)
}

// SetSiteLatitude updates the site latitude (degrees) and persists it. A latitude
// alone does not establish a configured site until the longitude is also set.
func (m *Mount) SetSiteLatitude(lat float64) error {
	if !isFinite(lat) || lat < -90 || lat > 90 {
		return invalidValue("SiteLatitude out of range [-90,90]")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.SiteLat = &lat
	return m.updateConfig(next)
}

// SetSiteLongitude updates the site longitude (degrees, east +) and persists it.
func (m *Mount) SetSiteLongitude(lon float64) error {
	if !isFinite(lon) || lon < -180 || lon > 180 {
		return invalidValue("SiteLongitude out of range [-180,180]")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.SiteLon = &lon
	return m.updateConfig(next)
}

// SetSiteElevation updates the site elevation (metres) and persists it. Elevation
// alone does not establish a configured site.
func (m *Mount) SetSiteElevation(elev float64) error {
	if !isFinite(elev) || elev < minSiteElevation || elev > maxSiteElevation {
		return invalidValue("SiteElevation out of range [-300,10000]")
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.SiteElevation = &elev
	return m.updateConfig(next)
}

// siteConfigured reports whether both geographical coordinates are set (a confirmed
// astronomical site).
func (m *Mount) siteConfigured() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.site.lat != nil && m.site.lon != nil
}
