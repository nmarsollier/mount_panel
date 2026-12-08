package mount

import "github.com/nmarsollier/mount_panel/internal/mountproto"

// Park moves the mount to the park position and marks it parked. It is a global
// invalidator: it advances the intent epoch before the transport call and clears
// both per-axis authorization identities on success (PARK terminates the continuous
// session, C.5). After PARK the firmware is PARKED and refuses movement itself.
func (m *Mount) Park() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if !m.beginInvalidation(c) {
		return errNotConnected
	}
	if err := c.Park(mountproto.RequestHooks{OnResponse: m.clearAuth(c)}); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	return nil
}

// Unpark takes the mount out of the parked state.
func (m *Mount) Unpark() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.Unpark(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	return nil
}

// FindHome starts the home-finding sequence: an absolute finite slew to the
// mechanical origin (D04/D06). It does not restore tracking. It is a motion
// operation whose slew carries the admission predicate.
func (m *Mount) FindHome() error {
	cap, err := m.captureMotionIntent()
	if err != nil {
		return err
	}
	if err := cap.c.SlewTo(0, 0, m.motionHooks(cap.c, cap.epoch)); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.invalidateState(cap.c)
	return nil
}
