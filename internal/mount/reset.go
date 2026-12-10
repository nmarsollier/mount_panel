package mount

// Reset reboots the ESP (~200 ms later) and disconnects, serialized under opMu. The
// disconnect resets the authorization store and the session-owned caches; no
// authorization clear is needed because the reboot clears all firmware state.
func (m *Mount) Reset() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.Reset(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.disconnectLocked(c)
	return nil
}
