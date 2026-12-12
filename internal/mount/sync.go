package mount

// SyncToCoordinates establishes (or replaces) the single-point astronomical
// reference: the shortest-arc rotation that carries the current uncorrected
// mechanical-derived direction onto the supplied true-sky reference (AST01). It is
// read-only with respect to the firmware — one fresh STATE, no motion, no tracking
// change, no firmware mutation. A successful Sync replaces the previous reference and
// publishes the target coordinates; a rejected Sync preserves the previous reference
// unless an independent invalidation cleared it.
func (m *Mount) SyncToCoordinates(ra, dec float64) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.syncToCoordinatesLocked(ra, dec)
}

// SyncToTarget synchronizes to the previously configured target coordinates. It reads
// the target under the same opMu hold as the establishment, so it cannot apply one
// session's target to a replacement session (R16/R18).
func (m *Mount) SyncToTarget() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	ra, dec := m.targetRa, m.targetDec
	raSet, decSet := m.targetRaSet, m.targetDecSet
	m.mu.RUnlock()
	if !raSet || !decSet {
		return ErrTargetNotSet
	}
	return m.syncToCoordinatesLocked(ra, dec)
}

// syncToCoordinatesLocked establishes or replaces the reference. Caller holds opMu.
func (m *Mount) syncToCoordinatesLocked(ra, dec float64) error {
	if !isFinite(ra) || ra < 0 || ra >= 24 {
		return invalidValue("RightAscension out of range [0,24)")
	}
	if !isFinite(dec) || dec < -90 || dec > 90 {
		return invalidValue("Declination out of range [-90,90]")
	}

	cap := m.captureSession()
	if cap.c == nil {
		return errNotConnected
	}

	// Fresh, session-bound STATE (read-only); also detects a mid-session restart and
	// a latched position_uncertain.
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return err
	}

	// Operational preconditions (R03/R04/R19): a valid, stationary, un-parked mount
	// with a confirmed astronomical context. Maintained tracking is permitted.
	if s.State == "parked" {
		return ErrParked
	}
	if s.State == "error" {
		return invalidOperation("sync rejected: mount is in error state")
	}
	if s.PositionUncertain {
		return invalidOperation("sync rejected: position uncertain")
	}
	if slewingState(s) || s.PulseGuideRaActive || s.PulseGuideDecActive {
		return invalidOperation("sync rejected: mount is moving")
	}

	// One coherent astronomical context (site, time, correction, revision, session).
	astro := m.captureAstro()
	if astro.conn != cap.c {
		return errNotConnected
	}
	if !astro.siteSet {
		return invalidOperation("sync rejected: site not configured")
	}

	// Establish the correction from the UNCORRECTED reconstruction (never from a
	// previously corrected coordinate): each new Sync replaces the prior reference.
	uncorrected := equatorial(cap.caps, astro.site, s, nil)
	lst := lstHours(astro.site.lon, astro.site.unixSec)
	rot, ok := computeSyncRotation(uncorrected.RaHours, uncorrected.DecDeg, ra, dec, lst)
	if !ok {
		return invalidValue("sync rejected: antipodal or non-finite reference")
	}

	// Atomic publication (R12): re-verify the captured revision and session, then
	// publish the rotation and the target coordinates under one mu.Lock.
	m.mu.Lock()
	if m.astroRev != astro.rev || m.conn != cap.c {
		m.mu.Unlock()
		return invalidOperation("sync rejected: astronomical context changed")
	}
	m.sync = rot
	m.targetRa, m.targetDec = ra, dec
	m.targetRaSet, m.targetDecSet = true, true
	m.mu.Unlock()
	return nil
}
