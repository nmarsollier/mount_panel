package mount

import "github.com/nmarsollier/mount_panel/internal/mountproto"

// SetLimits handles the limit actions the UI exposes. `set_home` maps to SET_HOME;
// `clear_limits` restores the profile defaults; the per-axis "set from current
// position" actions issue a CONFIG_LIMITS read-modify-write against the current
// mechanical position and limits.
func (m *Mount) SetLimits(param string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}

	switch param {
	case "set_home":
		return m.setHomeLocked(c)
	case "clear_limits":
		return m.clearLimitsToDefault(c)
	case "set_ra_left", "set_ra_right", "set_dec_left", "set_dec_right":
		return m.setLimitFromCurrent(c, param)
	default:
		return invalidValue("invalid limits param " + param)
	}
}

// setHomeLocked establishes the mechanical reference from the current position and
// applies the associated invalidation (STATE/CONFIG caches and the astronomical
// SYNC). Caller holds opMu. Shared by the SET HOME action and UNSTOW.
func (m *Mount) setHomeLocked(c *mountproto.Client) error {
	if err := c.SetHome(); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateStateAndConfig(c)
	m.invalidateSync()
	return nil
}

// clearLimitsToDefault restores the profile-default limits. It participates in the
// same limitsMu serialization as the from-current setters so a reset cannot race a
// concurrent set and silently lose the other update. The profile defaults come from
// the same captured session that receives the write, so a replacement session's
// capabilities cannot feed an obsolete client's write.
func (m *Mount) clearLimitsToDefault(c *mountproto.Client) error {
	m.limitsMu.Lock()
	defer m.limitsMu.Unlock()
	cap := m.captureSession()
	if cap.c != c || cap.caps == nil {
		return errNotConnected
	}
	if _, err := c.ConfigLimits(cap.caps.Caps.RaDefMin, cap.caps.Caps.RaDefMax, cap.caps.Caps.DecDefMin, cap.caps.Caps.DecDefMax); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateStateAndConfig(c)
	return nil
}

// setLimitFromCurrent sets one axis limit to the current mechanical position,
// preserving the other three limits. The whole read-modify-write is serialized by
// limitsMu so two concurrent setters cannot each read a stale limit set and
// silently overwrite the other's update. The fresh STATE and CONFIG observations
// and the CONFIG_LIMITS write are all bound to the same captured client, so a
// replacement session's observations cannot feed an obsolete client's write.
func (m *Mount) setLimitFromCurrent(c *mountproto.Client, param string) error {
	m.limitsMu.Lock()
	defer m.limitsMu.Unlock()

	if !m.current(c) {
		return errNotConnected
	}
	s, err := m.loadStateLocked(c)
	if err != nil {
		return err
	}
	cfg, err := m.loadConfigLocked(c)
	if err != nil {
		return err
	}
	raMin, raMax, decMin, decMax := cfg.RaMin, cfg.RaMax, cfg.DecMin, cfg.DecMax
	switch param {
	case "set_ra_left":
		raMin = s.RaDeg
	case "set_ra_right":
		raMax = s.RaDeg
	case "set_dec_left":
		decMin = s.DecDeg
	case "set_dec_right":
		decMax = s.DecDeg
	}
	if _, err := c.ConfigLimits(raMin, raMax, decMin, decMax); err != nil {
		m.onSessionError(c, err)
		return err
	}
	m.invalidateStateAndConfig(c)
	return nil
}
