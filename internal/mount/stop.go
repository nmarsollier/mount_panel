package mount

// Stop halts everything (slew, tracking and manual motion).
func (m *Mount) Stop() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.Stop(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	return nil
}
