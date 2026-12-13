package eaf

import (
	"errors"
	"math"

	"github.com/nmarsollier/mount_panel/internal/eafproto"
)

var (
	// ErrNoReference is returned when an absolute move is requested but the
	// firmware's position reference is not established (counter_valid=false).
	ErrNoReference = errors.New("focuser position reference not established")
	// ErrMotorError is returned when the focuser motor is in an error state:
	// external power absent, the driver unavailable, or a hardware fault. It is
	// the primary operational failure (as opposed to the secondary
	// invalid-reference consequence); the Alpaca layer maps it to the
	// driver-specific hardware error (0x500).
	ErrMotorError = errors.New("focuser motor unavailable (external power or driver fault)")
	// ErrPositionRange is returned when a movement is outside the firmware's
	// limits or cannot be represented by the external API. It is exported so the
	// Alpaca layer maps it to the invalid-value error (1025), never not-connected
	// (EAF-G10-B).
	ErrPositionRange   = errors.New("focuser position out of range")
	errStepSizeUnknown = errors.New("focuser step size not calibrated")
)

// Connected reports the effective Alpaca connection (ALP20): the logical client
// intent AND the physical focuser communication being available. A physical loss
// or a terminally closed transport reads as disconnected even though the logical
// intent is preserved.
func (e *EAF) Connected() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.connected && e.conn != nil && !sessionDead(e.conn)
}

// SetConnected sets the logical connection intent. Connecting requires the
// physical provider to be available: a connect while the focuser is not reachable
// returns NotConnected (the intent is still recorded, so the effective connection
// restores automatically when the provider recovers). Disconnecting clears the
// intent and never touches the physical link (ALP20).
func (e *EAF) SetConnected(connected bool) error {
	e.mu.Lock()
	e.connected = connected
	up := e.conn != nil && !sessionDead(e.conn)
	e.mu.Unlock()
	if connected && !up {
		return ErrNotConnected
	}
	return nil
}

// StateSnapshot returns the current STATE snapshot through the shared cache at
// the Alpaca freshness. The aggregate DeviceState response obtains this single
// snapshot and derives Position and IsMoving from it, so both properties reflect
// one acquisition even if the snapshot expires or is invalidated between the two
// derivations (E275).
func (e *EAF) StateSnapshot() (*eafproto.StateResponse, error) {
	return e.state(alpacaFreshness)
}

// Position returns the firmware-reported absolute position through the shared
// STATE snapshot (100 ms freshness). It never derives position from a MOVE
// acceptance. It errors when the motor is in an error state, when the position
// reference is not established (counter_valid=false), when disconnected, or
// when the counter cannot be represented as the external int32 (EAF-G10-B). An
// invalid position is never published as a valid absolute focuser position.
func (e *EAF) Position() (int32, error) {
	s, err := e.state(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	if s.State == "error" {
		return 0, ErrMotorError
	}
	if !s.CounterValid {
		return 0, ErrNoReference
	}
	if s.CounterSteps > math.MaxInt32 || s.CounterSteps < math.MinInt32 {
		return 0, ErrPositionRange
	}
	return int32(s.CounterSteps), nil
}

// PositionValid reports whether the firmware's position reference is current,
// through the shared STATE snapshot (100 ms freshness). A terminally closed
// transport is not a valid reference (EAF-G08-C).
func (e *EAF) PositionValid() bool {
	s, err := e.state(alpacaFreshness)
	if err != nil {
		return false
	}
	return s.CounterValid
}

// MaxStep returns the absolute position ceiling, derived from the
// firmware-declared max_counter (EAF-G05). The limits are validated at session
// initialization to fit the external int32 representation (EAF-G05-B), so this
// narrowing is safe.
func (e *EAF) MaxStep() int32 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return int32(e.maxCounter)
}

// MaxIncrement returns the maximum per-move increment, derived from
// max_counter − min_counter (EAF-G05). It is the full soft-limit range, not a
// reference-relative bound. The limits are validated at session initialization
// (EAF-G05-B), so this narrowing is safe.
func (e *EAF) MaxIncrement() int32 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return int32(maxIncrement64(e.minCounter, e.maxCounter))
}

// maxIncrement64 returns maxCounter − minCounter, saturated at MaxInt64 on
// overflow. min_counter <= max_counter is validated at capability acquisition,
// so the difference is non-negative; overflow needs the pathological span
// greater than MaxInt64.
func maxIncrement64(minCounter, maxCounter int64) int64 {
	if minCounter < 0 && maxCounter > math.MaxInt64+minCounter {
		return math.MaxInt64
	}
	return maxCounter - minCounter
}

// limitsRepresentable reports whether the firmware-declared limits can be
// represented by the external Alpaca int32 API (Position/MaxStep/MaxIncrement).
// The external position is a non-negative int32 in [0, MaxStep], so a negative
// minimum, a maximum above int32, or a full range wider than int32 is refused at
// session initialization rather than silently saturated (EAF-G05-C). The wire
// parser still accepts signed int64 values; this is a gateway-external
// representation check, not a wire-domain constraint.
func limitsRepresentable(minCounter, maxCounter int64) bool {
	if minCounter < 0 || maxCounter > math.MaxInt32 {
		return false
	}
	return maxIncrement64(minCounter, maxCounter) <= math.MaxInt32
}

// StepSize returns the calibrated step size in microns, or an error while it
// is unknown.
func (e *EAF) StepSize() (float64, error) {
	return 0, errStepSizeUnknown
}

// IsMoving reports whether the focuser is currently moving, through the shared
// STATE snapshot (100 ms freshness). It never derives motion from a cached or
// optimistically assigned position (EAF spec §10.1).
//
// A motor error (state=error) or a failed operation (op_status=failed) is
// reported as an error, never as a false "not moving": an asynchronous Move
// interrupted by a hardware fault must not be mistaken for successful
// completion, including when power is restored before the next polling request
// (the failed op_status survives recovery until the next operation).
func (e *EAF) IsMoving() (bool, error) {
	s, err := e.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	if s.State == "error" || s.OpStatus == "failed" {
		return false, ErrMotorError
	}
	return s.State == "busy", nil
}
