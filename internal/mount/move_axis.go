package mount

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// MoveAxis moves a single axis (0 = RA, 1 = DEC) continuously at the given rate in
// deg/s. The firmware rejects a rate beyond the MoveAxis functional ceiling
// (OUT_OF_RANGE). A nonzero rate establishes/replaces that axis's renewable
// authorization (published as a direct, session-bound write under opMu); a zero
// rate cancels it. The whole operation is serialized under opMu.
func (m *Mount) MoveAxis(axis int, rate float64) error {
	if axis != 0 && axis != 1 {
		return invalidValue("Axis not supported")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	authID, err := c.MoveAxis(uint8(axis), rate)
	if err != nil {
		m.invalidateState(c)
		m.onSessionError(c, err)
		return err
	}
	m.storeAuth(c, uint8(axis), rate, authID)
	m.invalidateState(c)
	if rate != 0 {
		m.invalidatePecPhase("manual movement")
		m.ensureRenewal(c)
		m.kickRenewal(c)
	}
	return nil
}

// MoveAxisSpeed sets both axes' manual rates at once (deg/s); a zero rate stops
// that axis. The v4 wire has no atomic both-axis update (D27), so this issues two
// per-axis MOVE_AXIS commands, not atomic. STATE is invalidated after either
// command. A terminal, ambiguous or session-invalidating first-command outcome
// stops here — no further movement is issued; an ordinary domain rejection leaves
// the second axis independent and is still attempted. Each accepted nonzero
// authorization starts (or kicks) renewal independently of the other axis's
// outcome. The whole composite is serialized under opMu.
func (m *Mount) MoveAxisSpeed(raRate, decRate float64) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return err
	}
	raAuth, errRa := c.MoveAxis(0, raRate)
	if errRa == nil {
		m.storeAuth(c, 0, raRate, raAuth)
		if raRate != 0 {
			m.ensureRenewal(c)
			m.kickRenewal(c)
		}
	} else if !isDomainRejection(errRa) {
		m.invalidateState(c)
		m.onSessionError(c, errRa)
		return errRa
	}
	decAuth, errDec := c.MoveAxis(1, decRate)
	if errDec == nil {
		m.storeAuth(c, 1, decRate, decAuth)
		if decRate != 0 {
			m.ensureRenewal(c)
			m.kickRenewal(c)
		}
	}
	m.invalidateState(c)
	// Process the session-relevant outcome of every executed request, independently
	// of which error is returned: a session-invalidating result (handshake_required)
	// from either axis must invalidate the logical session even when the other axis
	// produced the error the caller sees.
	if errRa != nil {
		m.onSessionError(c, errRa)
	}
	if errDec != nil {
		m.onSessionError(c, errDec)
	}
	// Preserve the existing public error-reporting priority: first-axis error first.
	if errRa != nil {
		return errRa
	}
	if errDec != nil {
		return errDec
	}
	return nil
}

// isDomainRejection reports whether err is an explicit per-axis mount domain
// rejection (a stable result code) that leaves the second axis independent, as
// opposed to a terminal, ambiguous, vetoed, session-invalidating or protocol
// failure. handshake_required invalidates the session and is therefore not a benign
// domain rejection: it must stop the composite.
func isDomainRejection(err error) bool {
	var pe *mountproto.Error
	if !errors.As(err, &pe) {
		return false
	}
	return pe.Code != mountproto.ResultHandshakeRequired
}
