package mount

// Reset reboots the ESP. It acknowledges, then restarts ~200 ms later; the next
// state poll detects the boot_id change and invalidates the session.
func (m *Mount) Reset() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.Reset(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.disconnect(c)
	return nil
}
