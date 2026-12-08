package mount

import "github.com/nmarsollier/mount_panel/internal/mountproto"

// SetLimits handles the limit actions the UI exposes. `set_home` maps to SET_HOME;
// `clear_limits` restores the profile defaults; the per-axis "set from current
// position" actions reimplement the removed v2 LIMITS operations as a CONFIG_LIMITS
// read-modify-write against the current mechanical position and limits.
func (m *Mount) SetLimits(param string) error {
	c, err := m.getConn()
	if err != nil {
		return err
	}

	switch param {
	case "set_home":
		if err := c.SetHome(); err != nil {
			m.onSessionError(c, err)
			return err
		}
	case "clear_limits":
		caps, err := m.capsForRead()
		if err != nil {
			return err
		}
		if _, err := c.ConfigLimits(caps.Caps.RaDefMin, caps.Caps.RaDefMax, caps.Caps.DecDefMin, caps.Caps.DecDefMax); err != nil {
			m.onSessionError(c, err)
			return err
		}
	case "set_ra_left", "set_ra_right", "set_dec_left", "set_dec_right":
		if err := m.setLimitFromCurrent(c, param); err != nil {
			return err
		}
	default:
		return invalidValue("invalid limits param " + param)
	}
	m.invalidateStateAndConfig(c)
	return nil
}

// setLimitFromCurrent sets one axis limit to the current mechanical position,
// preserving the other three limits.
func (m *Mount) setLimitFromCurrent(c *mountproto.Client, param string) error {
	s, err := m.fetchState()
	if err != nil {
		return err
	}
	cfg, err := m.Limits()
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
	return nil
}
