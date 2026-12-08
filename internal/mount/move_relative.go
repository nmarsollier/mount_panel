package mount

// MoveAxisBy moves one axis a relative number of axis degrees (positive or
// negative). The v3 wire has no relative move (D14), so this reimplements the nudge
// as an absolute slew from the captured session's current mechanical position; the
// speed parameter is ignored (the firmware uses max_slew_dps). The slew carries the
// admission predicate, so a concurrent invalidator vetoes it.
func (m *Mount) MoveAxisBy(axis string, degrees float64, speed int) error {
	if axis != "ra" && axis != "dec" {
		return invalidValue("Axis not supported")
	}
	if !isFinite(degrees) {
		return invalidValue("Non-finite degrees")
	}
	cap, err := m.captureMotionIntent()
	if err != nil {
		return err
	}
	s, err := m.readState(cap.c, cap.stateCache, alpacaFreshness)
	if err != nil {
		return err
	}
	ra, dec := s.RaDeg, s.DecDeg
	if axis == "ra" {
		ra += degrees
	} else {
		dec += degrees
	}
	if err := cap.c.SlewTo(ra, dec, m.motionHooks(cap.c, cap.epoch)); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.invalidateState(cap.c)
	return nil
}
