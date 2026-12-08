package mount

// Reset reboots the ESP. It is a global invalidator: it advances the intent epoch
// before the transport call (so a concurrent composite is invalidated immediately,
// not only after the reboot is observed), then acknowledges, reboots ~200 ms later,
// and disconnects. The disconnect resets the pending gate and the authorization
// store; no onResponse clear is needed because the reboot clears all firmware state.
func (m *Mount) Reset() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if !m.beginInvalidation(c) {
		return errNotConnected
	}
	if err := c.Reset(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.disconnect(c)
	return nil
}
