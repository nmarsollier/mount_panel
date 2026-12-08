package mount

import "github.com/nmarsollier/mount_panel/internal/mountproto"

// SetTracking enables or disables maintained tracking at the currently selected
// rate. Enable is a motion operation (captured intent, admission-validated);
// disable is a global invalidator: it advances the intent epoch and clears both
// per-axis authorization identities on success (tracking termination, C.5).
func (m *Mount) SetTracking(enabled bool) error {
	if !enabled {
		c, err := m.getConn()
		if err != nil {
			return err
		}
		if !m.beginInvalidation(c) {
			return errNotConnected
		}
		err = c.TrackingStop(mountproto.RequestHooks{OnResponse: m.clearAuth(c)})
		if err != nil {
			m.onSessionError(c, err)
			return err
		}
		m.invalidateState(c)
		return nil
	}

	cap, err := m.captureMotionIntent()
	if err != nil {
		return err
	}
	rate := m.currentTrackingRaRateDps()
	if err := cap.c.TrackingStart(rate, 0, cap.caps.Caps.MaxContinuousDps, m.motionHooks(cap.c, cap.epoch)); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.invalidateState(cap.c)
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
// applies it immediately as a hot base-velocity update on the captured session. It
// does not start tracking on its own. The setpoint is stored even when the mount is
// not connected; the update carries the admission predicate, so a concurrent
// invalidator (including a pending STOP) vetoes it rather than re-applying a stale
// rate.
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
		if err := cap.c.TrackingUpdate(trackingRaRateDps(rate), 0, m.motionHooks(cap.c, cap.epoch)); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.invalidateState(cap.c)
	}
	return nil
}
