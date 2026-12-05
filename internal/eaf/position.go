package eaf

import (
	"errors"
	"math"
)

var (
	// ErrNoReference is returned when an absolute move is requested but the
	// firmware's position reference is not established (counter_valid=false).
	ErrNoReference = errors.New("focuser position reference not established")
	// ErrPositionRange is returned when a movement is outside the firmware's
	// limits or cannot be represented by the external API. It is exported so the
	// Alpaca layer maps it to the invalid-value error (1025), never not-connected
	// (EAF-G10-B).
	ErrPositionRange   = errors.New("focuser position out of range")
	errStepSizeUnknown = errors.New("focuser step size not calibrated")
)

// Connected reports the logical client link (Alpaca Connected).
func (e *EAF) Connected() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.connected
}

// SetConnected sets the logical client link. It never moves the focuser.
func (e *EAF) SetConnected(connected bool) {
	e.mu.Lock()
	e.connected = connected
	e.mu.Unlock()
}

// Position returns the last firmware-reported absolute position (the cached
// counter, refreshed only from STATE reads — never optimistically assigned from
// a MOVE acceptance). It errors when disconnected or when the transport has
// terminally closed, and when the counter cannot be represented as the external
// int32 (an integer-representation failure, not a disconnection — EAF-G10-B).
func (e *EAF) Position() (int32, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.conn == nil || sessionDead(e.conn) {
		return 0, ErrNotConnected
	}
	if e.position > math.MaxInt32 || e.position < math.MinInt32 {
		return 0, ErrPositionRange
	}
	return int32(e.position), nil
}

// PositionValid reports whether the firmware's position reference is current. A
// terminally closed transport is not a valid reference (EAF-G08-C).
func (e *EAF) PositionValid() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.conn != nil && !sessionDead(e.conn) && e.positionValid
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

// IsMoving reports whether the focuser is currently moving (a live STATE read;
// state == busy). It never derives motion from a cached or optimistically
// assigned position (EAF spec §10.1).
func (e *EAF) IsMoving() (bool, error) {
	s, err := e.fetchState()
	if err != nil {
		return false, err
	}
	return s.State == "busy", nil
}
