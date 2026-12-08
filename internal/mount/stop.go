package mount

import "github.com/nmarsollier/mount_panel/internal/mountproto"

// Stop halts everything (slew, tracking and manual motion). It is a global
// invalidator: it advances the intent epoch and increments the pending-STOP gate
// before the transport call, and clears both per-axis authorization identities on
// success (inside the transport's serialized boundary). The pending gate is
// decremented on completion — success or explicit rejection — so a failed STOP
// never leaves a cumulative residue; a rejected STOP still returns its error, and
// the firmware independently refuses new motion: a latched ERROR (`internal` ←
// HARDWARE_ERROR) or a closed admission without ERROR (`invalid_state` ← NOT_READY).
func (m *Mount) Stop() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if !m.beginStop(c) {
		return errNotConnected
	}
	err = c.Stop(mountproto.RequestHooks{OnResponse: m.clearAuth(c)})
	m.finishStop(c)
	if err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	return nil
}
