package mount

import "errors"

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
