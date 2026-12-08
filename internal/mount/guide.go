package mount

// PulseGuide executes a guide pulse in the given direction (0 North, 1 South,
// 2 East, 3 West) for the given duration in milliseconds. The gateway translates
// the astronomical direction to a mechanical axis and signed correction velocity
// via the ASTRO01.6 guide-direction transform (D34), using the captured session's
// caps and position. The captured intent is validated at transport admission, so a
// concurrent global STOP / tracking disable vetoes the pulse rather than emitting a
// correction after the intent was invalidated.
func (m *Mount) PulseGuide(direction, durationMs int) error {
	if direction < 0 || direction > 3 {
		return invalidValue("Invalid guide direction")
	}
	if durationMs <= 0 || durationMs > 30000 {
		return invalidValue("Duration out of range (1-30000 ms)")
	}
	cap, err := m.captureMotionIntent()
	if err != nil {
		return err
	}
	s, err := m.readState(cap.c, cap.stateCache, alpacaFreshness)
	if err != nil {
		return err
	}
	geometry := GeometryFork
	if cap.caps.Caps.Geometry == "german" {
		geometry = GeometryGerman
	}
	// The fork hemisphere depends on the site latitude; a german mount does not.
	if geometry == GeometryFork && !m.siteConfigured() {
		return errSiteNotConfigured
	}
	axis, velocityDps, ok := guideDirectionCorrection(geometry, m.SiteLatitude(), s.DecDeg, m.GuideRateRA(), m.GuideRateDec(), direction)
	if !ok {
		return invalidValue("Invalid guide direction")
	}
	if err := cap.c.PulseGuide(uint8(axis), velocityDps, uint32(durationMs), m.motionHooks(cap.c, cap.epoch)); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.invalidateState(cap.c)
	return nil
}

// SetGuideRateRA stores the RA guide rate in deg/s (gateway-owned) and persists it.
func (m *Mount) SetGuideRateRA(rate float64) error {
	if !isFinite(rate) || rate < 0 || rate > 1 {
		return invalidValue("GuideRateRightAscension out of range (0-1 deg/s)")
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.GuideRateRa = &rate
	return m.updateConfig(next)
}

// SetGuideRateDec stores the DEC guide rate in deg/s (gateway-owned) and persists it.
func (m *Mount) SetGuideRateDec(rate float64) error {
	if !isFinite(rate) || rate < 0 || rate > 1 {
		return invalidValue("GuideRateDeclination out of range (0-1 deg/s)")
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.GuideRateDec = &rate
	return m.updateConfig(next)
}
