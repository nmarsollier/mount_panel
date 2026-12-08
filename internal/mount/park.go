package mount

// Park moves the mount to the park position and marks it parked.
func (m *Mount) Park() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.Park(); err != nil {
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
// mechanical origin (D04/D06). It does not restore tracking.
func (m *Mount) FindHome() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.SlewTo(0, 0); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	return nil
}
