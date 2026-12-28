package mount

// Park moves the mount to the park position and marks it parked, serialized under
// opMu. On success it clears both per-axis authorization identities (PARK terminates
// the continuous session, C.5). After PARK the firmware is PARKED and refuses
// movement itself.
func (m *Mount) Park() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.Park(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.clearAuth(c)
	m.invalidateState(c)
	m.revokePec("park")
	return nil
}

// Unpark takes the mount out of the parked state.
func (m *Mount) Unpark() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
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
// mechanical origin (D04/D06). It does not restore tracking. Serialized under opMu.
// On admission the firmware invalidates the manual authorization (manual-cancel,
// termination matrix C.5), so the local copy is cleared on success and preserved on
// rejection.
func (m *Mount) FindHome() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.SlewTo(0, 0); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.clearAuth(c)
	m.invalidateState(c)
	m.revokePec("home")
	return nil
}
