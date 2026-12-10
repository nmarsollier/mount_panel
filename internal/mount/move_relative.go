package mount

// MoveAxisBy moves one axis a relative number of axis degrees (positive or
// negative). The v4 wire has no relative move (D14), so this reimplements the nudge
// as an absolute slew from the current mechanical position read fresh under opMu;
// the speed parameter is ignored (the firmware uses max_slew_dps). Maintained
// tracking is preserved via SLEW_AND_TRACK when the maintained intent is active
// (K.3.152, superseding the GO-CP0 §6 point 8 deferral), otherwise SLEW_TO. No
// preliminary STOP or TRACKING_STOP is issued. The whole operation is serialized
// under opMu.
func (m *Mount) MoveAxisBy(axis string, degrees float64, speed int) error {
	if axis != "ra" && axis != "dec" {
		return invalidValue("Axis not supported")
	}
	if !isFinite(degrees) {
		return invalidValue("Non-finite degrees")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	s, err := m.loadStateLocked(c)
	if err != nil {
		return err
	}
	ra, dec := s.RaDeg, s.DecDeg
	if axis == "ra" {
		ra += degrees
	} else {
		dec += degrees
	}
	if trackingState(s) {
		err = c.SlewAndTrack(ra, dec, m.currentTrackingRaRateDps(), 0)
	} else {
		err = c.SlewTo(ra, dec)
	}
	if err != nil {
		m.onSessionError(c, err)
		return err
	}
	// The firmware invalidates the manual authorization on admission (manual-cancel,
	// termination matrix C.5); clear the local copy. Preserved on rejection, which
	// disturbs no motion.
	m.clearAuth(c)
	m.invalidateState(c)
	return nil
}
