package mount

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// MoveAxis moves a single axis (0 = RA, 1 = DEC) continuously at the given rate in
// deg/s. The firmware rejects a rate beyond the MoveAxis functional ceiling
// (OUT_OF_RANGE). The originating authorization id is consumed by the renewal
// scheduler in ASTRO01.7.5.4.
func (m *Mount) MoveAxis(axis int, rate float64) error {
	if axis != 0 && axis != 1 {
		return invalidValue("Axis not supported")
	}
	c, err := m.getConn()
	if err != nil {
		return err
	}
	if _, err := c.MoveAxis(uint8(axis), rate); err != nil {
		m.invalidateState(c)
		m.onSessionError(c, err)
		return err
	}
	m.invalidateState(c)
	return nil
}

// MoveAxisSpeed sets both axes' manual rates at once (deg/s); a zero rate stops
// that axis. The v3 wire has no atomic both-axis update (D27), so this issues two
// per-axis MOVE_AXIS commands, not atomic. STATE is invalidated after either
// command. A terminal or ambiguous first-command failure (transport, protocol,
// disconnect) stops here — no further movement is issued; an explicit domain
// rejection leaves the second axis independent and is still attempted.
func (m *Mount) MoveAxisSpeed(raRate, decRate float64) error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	_, errRa := c.MoveAxis(0, raRate)
	if errRa != nil && !isDomainRejection(errRa) {
		m.invalidateState(c)
		m.onSessionError(c, errRa)
		return errRa
	}
	_, errDec := c.MoveAxis(1, decRate)
	m.invalidateState(c)
	if errRa != nil {
		m.onSessionError(c, errRa)
		return errRa
	}
	if errDec != nil {
		m.onSessionError(c, errDec)
		return errDec
	}
	return nil
}

// isDomainRejection reports whether err is an explicit mount domain rejection
// (a stable result code), as opposed to a terminal, ambiguous or protocol failure.
func isDomainRejection(err error) bool {
	var pe *mountproto.Error
	return errors.As(err, &pe)
}
