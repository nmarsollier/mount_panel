package fan

import "github.com/nmarsollier/mount_panel/internal/fanproto"

// SetFanMode sets the fan mode: "off", "auto" or "manual". The full operation is
// serialised by opMu so it cannot transmit before a prior operation's session
// validity has been established (FAN06-B).
func (f *Fan) SetFanMode(mode string) error {
	f.opMu.Lock()
	defer f.opMu.Unlock()

	c, err := f.getConn()
	if err != nil {
		return err
	}
	err = c.SetMode(mode)
	f.onSessionError(c, err)
	return err
}

// SetFanSpeed sets the manual fan speed (1..100). The client and its capability
// snapshot are acquired coherently (same lock), so the validation applies the
// capabilities of the same session (FAN07). The full operation is serialised by
// opMu. Error precedence: NotConnected → INVALID_REQUEST (non-representable) →
// OUT_OF_RANGE (capability range).
func (f *Fan) SetFanSpeed(speed int) error {
	f.opMu.Lock()
	defer f.opMu.Unlock()

	f.mu.RLock()
	c := f.conn
	min, max := int(f.speedMin), int(f.speedMax)
	f.mu.RUnlock()

	if c == nil {
		return errNotConnected
	}
	if speed < 0 || uint64(speed) > 0xFFFFFFFF {
		return fanproto.InvalidRequest("invalid fan speed %d", speed)
	}
	if speed < min || speed > max {
		return fanproto.OutOfRange()
	}

	err := c.SetSpeed(speed)
	f.onSessionError(c, err)
	return err
}

// FanMode returns the current fan mode ("off", "auto" or "manual").
func (f *Fan) FanMode() (string, error) {
	s, err := f.fetchState()
	if err != nil {
		return "", err
	}
	return s.Mode, nil
}

// FanPower reports whether the fan relay is on.
func (f *Fan) FanPower() (bool, error) {
	s, err := f.fetchState()
	if err != nil {
		return false, err
	}
	return s.Power, nil
}

// FanSpeed returns the effective fan speed (0..100; 0 in OFF).
func (f *Fan) FanSpeed() (int, error) {
	s, err := f.fetchState()
	if err != nil {
		return 0, err
	}
	return int(s.Speed), nil
}

// FanManualSpeed returns the configured manual fan speed (1..100).
func (f *Fan) FanManualSpeed() (int, error) {
	s, err := f.fetchState()
	if err != nil {
		return 0, err
	}
	return int(s.ManualSpeed), nil
}

// FanRPM returns the theoretical fan RPM (0 = off). It is always present; the
// firmware reports 0 when the fan is off, never "unavailable".
func (f *Fan) FanRPM() (int, error) {
	s, err := f.fetchState()
	if err != nil {
		return 0, err
	}
	return int(s.RPM), nil
}
