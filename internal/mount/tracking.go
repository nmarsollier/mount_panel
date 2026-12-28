package mount

// SetTracking enables or disables maintained tracking at the currently selected
// rate, serialized under opMu. Enable issues the unified TRACKING command (the
// firmware owns the idempotence: from REST it establishes, from TRACKING it updates
// base velocities); disable issues TRACKING_STOP and, on success, clears both
// per-axis authorization identities (tracking termination, C.5). The setter is
// idempotent: a fresh STATE read short-circuits an enable that is already maintained
// and a disable at REST/PARKED/manual-only, so no command is issued when the target
// state is already established. A disable during a finite slew (a SLEW_AND_TRACK
// positioning phase pending a tracking resume) is surfaced as an error, never
// silently satisfied.
func (m *Mount) SetTracking(enabled bool) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if !enabled {
		s, err := m.loadStateLocked(c)
		if err != nil {
			return err
		}
		// Idempotent no-op only at REST, PARKED, or a manual-only continuous session
		// (no maintained base). Never no-op while a finite slew — a SLEW_AND_TRACK
		// positioning phase — is pending a tracking resume, so a disable is not
		// silently satisfied while an unwanted continuation is pending.
		if s.State == "ready" || s.State == "parked" ||
			(s.State == "tracking" && !s.TrackingMaintained) {
			return nil
		}
		if err := c.TrackingStop(); err != nil {
			m.onSessionError(c, err)
			return err
		}
		m.clearAuth(c)
		// A tracking stop is a lifecycle discontinuity for PEC capture; an ordinary
		// tracking pause suspends (authorization retained), it does not revoke.
		m.pecSplit()
		m.suspendPec("tracking stopped")
		m.invalidateState(c)
		return nil
	}

	s, err := m.loadStateLocked(c)
	if err != nil {
		return err
	}
	if trackingState(s) {
		// Already maintained: idempotent no-op. A manual-only mechanical TRACKING
		// session (maintained=false) is not maintained tracking, so it falls through
		// to the unified TRACKING command, which updates the base velocities while
		// preserving the manual/timed components.
		return nil
	}
	rate := m.currentTrackingRaRateDps()
	if err := c.Tracking(rate, 0); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	// A clean tracking (re)establishment while suspended re-enters recovery, verifying
	// the suspended slew's completion against the pre-TRACKING STATE s.
	m.resumePecFromTrackingLocked(s)
	return nil
}

// SelectedTrackingRate returns the last-set DriveRates value (the setpoint, not
// the active mode).
func (m *Mount) SelectedTrackingRate() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.selectedTrackingRate
}

// SetTrackingRate stores a DriveRates value and, if maintained tracking is active,
// applies it immediately as a hot base-velocity update, serialized under opMu. It
// does not start tracking on its own. The setpoint is stored even when the mount is
// not connected.
func (m *Mount) SetTrackingRate(rate int) error {
	if rate < 0 || rate > 2 {
		return invalidValue("Tracking rate out of range [0..2]")
	}
	m.mu.Lock()
	m.selectedTrackingRate = rate
	m.mu.Unlock()

	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.revokePec("tracking rate changed")
	cap := m.captureSession()
	if cap.c == nil {
		return nil // not connected: only the setpoint is stored
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return err
	}
	if trackingState(s) {
		if err := cap.c.Tracking(trackingRaRateDps(rate), 0); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.invalidateState(cap.c)
	}
	return nil
}
