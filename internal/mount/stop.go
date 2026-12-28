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
	// Bump the STOP epoch before issuing the command so that a failed STOP also
	// cancels a pending UNSTOW SET_HOME; the original command error is preserved.
	m.mu.Lock()
	m.stopEpoch++
	m.mu.Unlock()
	// Revoke authorization locally BEFORE the STOP, without any PEC communication, so
	// the revocation survives even a failed STOP. The firmware withdrawal is attempted
	// after the STOP, never before it.
	m.revokePecLocal("stop")
	if err := c.Stop(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.clearAuth(c)
	m.invalidateState(c)
	m.revokePecFirmware("stop")
	return nil
}
