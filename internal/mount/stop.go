package mount

// Stop halts everything (slew, tracking and manual motion), serialized under opMu
// with every other operation. On success it clears both per-axis authorization
// identities (STOP terminates the continuous session, C.5). A rejected STOP still
// returns its error; the firmware independently refuses new motion: a latched ERROR
// (`internal` ← HARDWARE_ERROR) or a closed admission without ERROR (`invalid_state`
// ← NOT_READY).
func (m *Mount) Stop() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.Stop(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.clearAuth(c)
	m.invalidateState(c)
	return nil
}
