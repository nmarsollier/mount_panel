package mount

// Policy values for the Fine/High continuous-motion startup policy (MOUNT v6
// SELECT_CONFIG). They select the configuration used when the next continuous
// session starts from REST; they never reconfigure an active session (D38).
const (
	PolicyFine = 0
	PolicyHigh = 1
)

// SelectPolicy sets the continuous-motion startup policy (PolicyFine / PolicyHigh),
// serialized under opMu. It changes only the selected policy — the firmware owns the
// active mechanical configuration and never reconfigures an active session on a
// policy change. STATE is invalidated so the next read reflects the new
// selected_policy; the reported active configuration is observed, never overwritten.
func (m *Mount) SelectPolicy(policy uint8) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if err := c.SelectConfig(policy); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	m.invalidatePecPhase("tracking policy changed")
	return nil
}

// SelectedPolicy returns the current selected continuous-motion startup policy
// (PolicyFine / PolicyHigh) from the authoritative firmware STATE. It never reports
// the active configuration and never fabricates Fine when the policy is
// unavailable.
func (m *Mount) SelectedPolicy() (uint8, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	switch s.SelectedPolicy {
	case "high":
		return PolicyHigh, nil
	case "fine":
		return PolicyFine, nil
	default:
		return 0, invalidOperation("selected policy unavailable")
	}
}
