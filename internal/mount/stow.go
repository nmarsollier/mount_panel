package mount

import (
	"errors"
	"math"
	"time"
)

// SetStow captures the current mechanical axis position (ra_deg/dec_deg) and
// persists it as the configured storage position for the current mount identity.
// It follows SET HOME admission exactly: the mount must be at confirmed rest and
// not parked (an active fault or motion is therefore excluded), and it never
// modifies HOME, PARK or the astronomical synchronization reference. Position
// uncertainty does not gate SET STOW, matching SET HOME — establishing the
// reference is the operator's separate, explicit act.
func (m *Mount) SetStow() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	cap := m.captureSession()
	if cap.c == nil {
		return errNotConnected
	}
	if cap.caps == nil || cap.caps.DeviceID == "" {
		return invalidOperation("set stow rejected: mount identity unavailable")
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return err
	}
	if s.State != "ready" {
		return invalidOperation("set stow rejected: mount not at rest")
	}

	deviceID := cap.caps.DeviceID
	ra, dec := s.RaDeg, s.DecDeg

	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	// Copy-on-write: build an independent map so a failed persist leaves m.stow
	// unchanged, and other mounts' entries are preserved.
	stow := make(map[string]StowAxisDeg, len(next.Stow)+1)
	for k, v := range next.Stow {
		stow[k] = v
	}
	stow[deviceID] = StowAxisDeg{RaDeg: &ra, DecDeg: &dec}
	next.Stow = stow
	if err := m.updateConfig(next); err != nil {
		return err
	}
	// An explicit successful SET STOW re-establishes a valid persisted position for
	// this device, recovering an unavailable stored position without a restart. Only
	// SET STOW clears the flag: an unrelated site or guide-rate update must not
	// silently recover a position that was unavailable at startup.
	m.mu.Lock()
	m.configLoadFailed = false
	m.mu.Unlock()
	return nil
}

// GoToStow moves the mount to the configured mechanical storage position. It is
// a single opMu-serialized composite: unpark from PARKED, terminate maintained
// tracking, then a mechanical SLEW_TO. On successful arrival the mount is IDLE
// (stationary, operational), tracking is not resumed and the mount is not parked.
func (m *Mount) GoToStow() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.goToStowLocked()
}

// goToStowLocked performs the composite under opMu. Caller holds opMu.
func (m *Mount) goToStowLocked() error {
	cap := m.captureSession()
	if cap.c == nil {
		return errNotConnected
	}
	if cap.caps == nil || cap.caps.DeviceID == "" {
		return invalidOperation("go to stow rejected: mount identity unavailable")
	}
	raDeg, decDeg, err := m.stowPositionLocked(cap.caps.DeviceID)
	if err != nil {
		return err
	}

	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return err
	}
	// Admission: the owner-approved contract rejects active manual motion, finite
	// positioning, active PulseGuide, a fault, and an uncertain reference.
	if s.State == "error" {
		return invalidOperation("go to stow rejected: mount is in error state")
	}
	if s.PositionUncertain {
		return invalidOperation("go to stow rejected: position uncertain")
	}
	if slewingState(s) {
		return invalidOperation("go to stow rejected: mount is moving")
	}
	if s.PulseGuideRaActive || s.PulseGuideDecActive {
		return invalidOperation("go to stow rejected: guide pulse in progress")
	}

	// Unpark from PARKED (each command keeps its own side effect).
	if s.State == "parked" {
		if err := cap.c.Unpark(); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.invalidateState(cap.c)
	}

	// Terminate a maintained tracking session.
	if trackingState(s) {
		if err := cap.c.TrackingStop(); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.clearAuth(cap.c)
		m.invalidateState(cap.c)
	}

	// Mechanical absolute positioning to the stored coordinates.
	if err := cap.c.SlewTo(raDeg, decDeg); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.clearAuth(cap.c)
	m.invalidateState(cap.c)
	m.revokePec("go to stow")
	return nil
}

// stowPositionLocked returns the stored mechanical storage position for deviceID,
// or the default (0,0) when none has been stored. A position that is unavailable
// because the persisted configuration could not be read is an error, never a
// silent default.
func (m *Mount) stowPositionLocked(deviceID string) (float64, float64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.configLoadFailed {
		return 0, 0, errors.New("stored position unavailable: configuration failed to load")
	}
	e, ok := m.stow[deviceID]
	if !ok {
		return 0, 0, nil // default (0,0)
	}
	if e.RaDeg == nil || e.DecDeg == nil || !isFinite(*e.RaDeg) || !isFinite(*e.DecDeg) {
		return 0, 0, errors.New("stored position unavailable: invalid entry")
	}
	return *e.RaDeg, *e.DecDeg, nil
}

// unstowPollInterval is the completion-poll cadence for the UNSTOW slew.
const unstowPollInterval = 250 * time.Millisecond

// unstowTimeout bounds the UNSTOW completion wait from the distance to move and
// the mount's High velocity capability, with a floor and a safety margin for
// acceleration/deceleration and serial round-trip latency.
const (
	unstowTimeoutFactor   = 4.0
	unstowTimeoutOverhead = 20 * time.Second
	unstowTimeoutFloor    = 30 * time.Second
)

// unstowPlan is the result of the UNSTOW admission: the session, the captured
// lifecycle identity, and the flag for the no-movement default-(0,0) case.
type unstowPlan struct {
	cap           sessionCapture
	opID          uint32
	bootID        uint32
	epoch         uint64
	timeout       time.Duration
	directSetHome bool // default (0,0) storage: no movement, SET_HOME directly
}

// Unstow recovers HOME after the mount was powered on physically at its stored
// STOW position (the firmware then initialises its counters to (0,0)). It issues
// the inverse mechanical movement SLEW_TO(-stow) and, only after that specific
// positioning operation is confirmed complete, re-establishes the reference with
// SET_HOME. It blocks (in its Wails binding goroutine) through the whole
// sequence, releasing opMu during the completion wait so STOP stays available.
func (m *Mount) Unstow() error {
	m.opMu.Lock()
	plan, err := m.unstowAdmitLocked()
	if err != nil {
		m.opMu.Unlock()
		return err
	}
	if plan.directSetHome {
		// The default (0,0) storage position needs no movement: SET_HOME is
		// applied within the same admission opMu critical section (no release
		// and reacquire), so no operation can interleave before the reference is
		// established.
		err := m.setHomeLocked(plan.cap.c)
		m.opMu.Unlock()
		return err
	}
	m.opMu.Unlock()
	return m.unstowAwait(plan)
}

// unstowAdmitLocked validates the admission and issues the inverse SLEW_TO.
// Caller holds opMu.
func (m *Mount) unstowAdmitLocked() (unstowPlan, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return unstowPlan{}, errNotConnected
	}
	if cap.caps == nil || cap.caps.DeviceID == "" {
		return unstowPlan{}, invalidOperation("unstow rejected: mount identity unavailable")
	}
	raDeg, decDeg, err := m.stowPositionLocked(cap.caps.DeviceID)
	if err != nil {
		return unstowPlan{}, err
	}

	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return unstowPlan{}, err
	}
	// Admission: stationary at rest, at the startup (0,0) reference, and no
	// principal movement since boot (operation_id == 0). position_uncertain is
	// never bypassed — at_home already requires it false.
	if s.State != "ready" {
		return unstowPlan{}, invalidOperation("unstow rejected: mount not at rest")
	}
	if !s.AtHome {
		return unstowPlan{}, invalidOperation("unstow rejected: mount not at the startup reference")
	}
	if s.OperationID != 0 {
		return unstowPlan{}, invalidOperation("unstow rejected: movement already occurred this boot")
	}

	// The default (0,0) storage position is HOME itself: no inverse movement.
	if raDeg == 0 && decDeg == 0 {
		return unstowPlan{cap: cap, directSetHome: true}, nil
	}

	if err := cap.c.SlewTo(-raDeg, -decDeg); err != nil {
		m.onSessionError(cap.c, err)
		return unstowPlan{}, err
	}
	m.clearAuth(cap.c)
	m.invalidateState(cap.c)

	s2, err := m.loadStateLocked(cap.c)
	if err != nil {
		return unstowPlan{}, err
	}
	if s2.OperationID == 0 {
		return unstowPlan{}, invalidOperation("unstow: positioning operation not observed")
	}

	return unstowPlan{
		cap:     cap,
		opID:    s2.OperationID,
		bootID:  s2.BootID,
		epoch:   m.stopEpochRead(),
		timeout: unstowTimeout(raDeg, decDeg, cap.caps.Caps.HighVelocityDps),
	}, nil
}

// unstowAwait polls until the captured positioning operation completes, then
// re-verifies and applies SET_HOME. It never holds opMu across the poll sleeps,
// so STOP and the status poll can proceed.
func (m *Mount) unstowAwait(plan unstowPlan) error {
	deadline := time.Now().Add(plan.timeout)
	for {
		st, err := m.fetchState()
		if err != nil {
			return err
		}
		if st.BootID != plan.bootID || st.OperationID != plan.opID {
			return invalidOperation("unstow: operation superseded or firmware restarted")
		}
		// A power loss after COMPLETED latches position_uncertain while the
		// termination reason is preserved, so power and reference validity are
		// re-checked on every poll, not only at completion.
		if !st.Power || st.PositionUncertain {
			return invalidOperation("unstow: power lost or reference uncertain")
		}
		if st.PositioningCompleted && st.TerminationReason == "completed" {
			break
		}
		if st.TerminationReason == "stopped" || st.TerminationReason == "limit" || st.TerminationReason == "fault" {
			return invalidOperation("unstow: positioning did not complete (" + st.TerminationReason + ")")
		}
		if time.Now().After(deadline) {
			return invalidOperation("unstow: positioning timed out")
		}
		time.Sleep(unstowPollInterval)
	}

	// Final verification and SET_HOME, serialized under opMu.
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if !m.current(plan.cap.c) {
		return errNotConnected
	}
	st, err := m.loadStateLocked(plan.cap.c)
	if err != nil {
		return err
	}
	if st.BootID != plan.bootID || st.OperationID != plan.opID {
		return invalidOperation("unstow: operation superseded or firmware restarted")
	}
	if !st.Power || st.PositionUncertain {
		return invalidOperation("unstow: power lost or reference uncertain before SET_HOME")
	}
	if !st.PositioningCompleted || st.TerminationReason != "completed" || st.State != "ready" {
		return invalidOperation("unstow: positioning not confirmed complete")
	}
	if m.stopEpochRead() != plan.epoch {
		return invalidOperation("unstow: stopped before the reference was established")
	}
	return m.setHomeLocked(plan.cap.c)
}

// stopEpochRead returns the current STOP epoch under mu.
func (m *Mount) stopEpochRead() uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.stopEpoch
}

// unstowTimeout bounds the completion wait from the distance to move and the
// mount's High velocity capability.
func unstowTimeout(raDeg, decDeg, highDps float64) time.Duration {
	if !isFinite(highDps) || highDps <= 0 {
		highDps = 1 // defensive: never zero-divide or produce a zero timeout
	}
	secs := (math.Abs(raDeg)+math.Abs(decDeg))/highDps*unstowTimeoutFactor + unstowTimeoutOverhead.Seconds()
	if secs < unstowTimeoutFloor.Seconds() {
		secs = unstowTimeoutFloor.Seconds()
	}
	return time.Duration(secs * float64(time.Second))
}
