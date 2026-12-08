package mount

// SetTracking enables or disables maintained tracking at the currently selected
// rate. The gateway computes the astronomical tracking rate (D34) and dimensions
// the session with the captured session's continuous ceiling.
func (m *Mount) SetTracking(enabled bool) error {
	cap := m.captureSession()
	if cap.c == nil {
		return errNotConnected
	}
	var err error
	if enabled {
		rate := m.currentTrackingRaRateDps()
		err = cap.c.TrackingStart(rate, 0, cap.caps.Caps.MaxContinuousDps)
	} else {
		err = cap.c.TrackingStop()
	}
	m.invalidateState(cap.c)
	m.onSessionError(cap.c, err)
	return err
}

// SelectedTrackingRate returns the last-set DriveRates value (the setpoint, not
// the active mode).
func (m *Mount) SelectedTrackingRate() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.selectedTrackingRate
}

// SetTrackingRate stores a DriveRates value and, if maintained tracking is active,
// applies it immediately as a hot base-velocity update on the captured session. It
// does not start tracking on its own.
func (m *Mount) SetTrackingRate(rate int) error {
	if rate < 0 || rate > 2 {
		return invalidValue("Tracking rate out of range [0..2]")
	}
	m.mu.Lock()
	m.selectedTrackingRate = rate
	m.mu.Unlock()

	cap := m.captureSession()
	if cap.c == nil {
		return nil // not connected: only the setpoint is stored
	}
	s, err := m.readState(cap.c, cap.stateCache, alpacaFreshness)
	if err != nil {
		return err
	}
	if trackingState(s) {
		if err := cap.c.TrackingUpdate(trackingRaRateDps(rate), 0); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.invalidateState(cap.c)
	}
	return nil
}
