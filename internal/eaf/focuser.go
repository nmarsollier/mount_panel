package eaf

import (
	"errors"
	"math"
)

// maxMoveRetries bounds the COUNTER_CHANGED reconciliation loop, so a counter
// that keeps changing (a local button held down) does not spin forever. The
// bounded loop also means a queued STOP is delayed by at most this many round
// trips (EAF-G04-B: a bounded queue delay, not immediate STOP execution).
const maxMoveRetries = 3

// ErrCounterChanged is returned when the focuser counter kept changing across
// the bounded retries, so the move could not be accepted safely, and when a
// cached STATE acquisition is invalidated by a concurrent MOVE/STOP/ENABLE while
// the session stays valid (E274). It is exported so the Alpaca layer maps it to
// the invalid-value error (1025), never not-connected (EAF-G10-B). It is a
// distinct Go error from the firmware's *eafproto.Error{ResultCounterChanged},
// which alone triggers COUNTER_CHANGED recovery (isCounterChanged).
var ErrCounterChanged = errors.New("focuser counter keeps changing (local control active?)")

// MoveBy moves the focuser a relative number of steps. The sign follows the
// firmware STEP counter (positive and negative are both valid). The requested
// relative displacement is preserved across COUNTER_CHANGED retries; the move is
// guarded by a fresh counter each attempt.
func (e *EAF) MoveBy(deltaSteps int64) error {
	return e.moveWith(func(int64) (int64, error) {
		return deltaSteps, nil
	})
}

// MoveTo moves the focuser to an absolute virtual position. The requested
// absolute destination is preserved across COUNTER_CHANGED retries: the delta is
// recomputed from a fresh counter each attempt with overflow-safe subtraction
// (EAF-G09-B), never reused from an obsolete counter.
func (e *EAF) MoveTo(position int32) error {
	return e.moveWith(func(counter int64) (int64, error) {
		delta, ok := subInt64(int64(position), counter)
		if !ok {
			return 0, ErrPositionRange
		}
		return delta, nil
	})
}

// moveWith executes a move whose requested delta is recomputed each attempt from
// destFor(currentCounter). It serialises the whole logical operation under opMu
// (EAF-G04): acquire the session, read fresh STATE, validate identity and
// counter validity, compute and validate the movement, transmit MOVE, reconcile
// COUNTER_CHANGED within the bound, and release the operation lock. A MOVE
// invalidates the STATE cache so the next read fetches fresh state, never an
// optimistically assigned position (EAF-G02); a non-COUNTER_CHANGED failure
// invalidates the session where the contract requires it (EAF-G06-B).
func (e *EAF) moveWith(destFor func(counter int64) (int64, error)) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	c, minCounter, maxCounter, err := e.getSession()
	if err != nil {
		return err
	}

	for attempt := 0; attempt < maxMoveRetries; attempt++ {
		s, err := e.stateLocked(c)
		if err != nil {
			return err
		}
		// A motor error (external power absent, driver unavailable, or a
		// hardware fault) is the primary operational failure and takes
		// precedence over the secondary invalid-reference consequence: report
		// the hardware fault, not "no reference".
		if s.State == "error" {
			return ErrMotorError
		}
		if !s.CounterValid {
			return ErrNoReference
		}
		delta, err := destFor(s.CounterSteps)
		if err != nil {
			return err
		}
		// Validate before the zero-displacement short-circuit, so an invalid
		// target can never bypass range validation merely because its computed
		// displacement is zero (EAF-G09-B).
		if err := validateMove(delta, s.CounterSteps, minCounter, maxCounter); err != nil {
			return err
		}
		if delta == 0 {
			return nil // zero-displacement no-op (already validated as in-range)
		}
		err = c.Move(delta, s.CounterSteps)
		e.invalidateState(c) // a MOVE was attempted; the operational state changed
		if err == nil {
			return nil // admission acknowledged; position stays as last reported
		}
		if isCounterChanged(err) {
			continue // bounded reconciliation; fresh STATE + fresh id next attempt
		}
		// A non-COUNTER_CHANGED failure (HANDSHAKE_REQUIRED, a terminal closure,
		// or another domain rejection) must apply session invalidation before the
		// operation lock is released (EAF-G06-B).
		e.onSessionError(c, err)
		return err
	}
	return ErrCounterChanged
}

// validateMove checks a computed delta against the firmware's |delta| ≤ 2^32−1
// bound and the session's counter limits (EAF-G05). It is a local fast-fail
// mirror of the firmware's own validation; the firmware remains authoritative.
// For MoveTo the destination is exactly the requested absolute target (delta is
// the exact difference), so this also validates the absolute target directly.
func validateMove(delta, counter, minCounter, maxCounter int64) error {
	if delta > math.MaxUint32 || delta < -math.MaxUint32 {
		return ErrPositionRange
	}
	dest, ok := addCounter(counter, delta)
	if !ok || dest < minCounter || dest > maxCounter {
		return ErrPositionRange
	}
	return nil
}

// addCounter returns counter + delta, or false on int64 overflow.
func addCounter(counter, delta int64) (int64, bool) {
	sum := counter + delta
	if (delta > 0 && sum < counter) || (delta < 0 && sum > counter) {
		return 0, false
	}
	return sum, true
}

// subInt64 returns a − b, or false on int64 overflow.
func subInt64(a, b int64) (int64, bool) {
	diff := a - b
	if (b > 0 && diff > a) || (b < 0 && diff < a) {
		return 0, false
	}
	return diff, true
}

// Stop stops the focuser. The operation is serialised under opMu, so it queues
// behind an in-progress logical movement operation (including its bounded
// COUNTER_CHANGED reconciliation) and transmits only after that operation
// completes; it does not interleave with an in-flight move (EAF-G04-B).
func (e *EAF) Stop() error {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	c, err := e.getConn()
	if err != nil {
		return err
	}
	err = c.Stop()
	e.invalidateState(c) // the state changed (busy → not busy)
	e.onSessionError(c, err)
	return err
}

// SetEnabled enables or disables the focuser driver (TMC2209 EN pin).
func (e *EAF) SetEnabled(enabled bool) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	c, err := e.getConn()
	if err != nil {
		return err
	}
	err = c.Enable(enabled)
	e.invalidateState(c) // the enabled state changed
	e.onSessionError(c, err)
	return err
}

// Enabled reports the focuser driver enable state — the TMC2209 EN pin — from
// the shared STATE snapshot. It reports the enable intent the firmware has
// actually applied to the hardware (the EN pin state), not a gateway-side stored
// intent, and not motor health: a driver fault or motor error is reported
// separately through DriverOK/Fault/State, never through Enabled.
func (e *EAF) Enabled() (bool, error) {
	s, err := e.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return s.Enabled, nil
}
