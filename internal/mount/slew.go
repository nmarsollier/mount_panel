package mount

import (
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// SlewToCoordinates starts an asynchronous slew to equatorial coordinates.
func (m *Mount) SlewToCoordinates(ra, dec float64) error {
	return m.SlewTo(ra, dec)
}

// planDestination is the single astronomical GOTO planner (ASTRO01.6): it computes
// the mechanical destination for a target from one coherent observation — caps,
// position, limits, site and time. Pure: no session or gateway reads.
func planDestination(caps *mountproto.CapabilitiesResponse, s *mountproto.StateResponse, cfg *mountproto.ConfigResponse, site siteTime, raHours, decDeg float64, sync *syncRotation) (AxisCoordinates, bool) {
	if caps == nil {
		return AxisCoordinates{}, false
	}
	geometry := GeometryFork
	if caps.Caps.Geometry == "german" {
		geometry = GeometryGerman
	}
	ctx := GeometryContext{
		LatDeg:      site.lat,
		LonDeg:      site.lon,
		UnixSeconds: site.unixSec,
		Limits:      GeometryLimits{RaMin: cfg.RaMin, RaMax: cfg.RaMax, DecMin: cfg.DecMin, DecMax: cfg.DecMax},
		Sync:        sync,
	}
	current := AxisCoordinates{RaAxisDeg: s.RaDeg, DecAxisDeg: s.DecDeg}
	eq := EquatorialCoordinates{RaHours: raHours, DecDeg: decDeg}
	plan := SlewPlan{SpeedDps: caps.Caps.HighVelocityDps, AccelDps2: caps.Caps.AccelDps2}
	if geometry == GeometryGerman {
		return germanPlanGoto(ctx, caps.Caps.RaReferenceOffsetDeg, eq, current, pierSideAuto, plan)
	}
	return forkPlanGoto(ctx, eq, current, plan)
}

// SlewTo starts an asynchronous slew to the given equatorial coordinates (RA in
// hours, DEC in degrees), serialized under opMu.
func (m *Mount) SlewTo(ra, dec float64) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.slewToLocked(ra, dec)
}

// slewToLocked starts an asynchronous slew to the given equatorial coordinates.
// Caller holds opMu. The firmware owns mechanical positioning speed and uses
// max_slew_dps (D14). The firmware owns mechanical admission: SLEW_TO and
// SLEW_AND_TRACK are admitted directly from REST or TRACKING, so no preliminary
// TRACKING_STOP is issued. Maintained tracking is preserved via SLEW_AND_TRACK when
// the maintained intent is active.
func (m *Mount) slewToLocked(ra, dec float64) error {
	if !isFinite(ra) || ra < 0 || ra >= 24 {
		return invalidValue("RightAscension out of range [0,24)")
	}
	if !isFinite(dec) || dec < -90 || dec > 90 {
		return invalidValue("Declination out of range [-90,90]")
	}
	// A confirmed site is required to plan the destination (D08).
	if !m.siteConfigured() {
		return ErrSiteNotConfigured
	}

	cap := m.captureSession()
	if cap.c == nil {
		return errNotConnected
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return err
	}
	cfg, err := m.loadConfigLocked(cap.c)
	if err != nil {
		return err
	}
	astro := m.captureAstro()

	dest, ok := planDestination(cap.caps, s, cfg, astro.site, ra, dec, astro.sync)
	if !ok {
		// A rejected GOTO issues no command, so a valid maintained session is
		// left intact.
		return &mountproto.Error{Code: mountproto.ResultOutOfRange, Name: "target unreachable"}
	}

	// The astronomical context cannot change during planning or admission: the site
	// and UTC setters now take opMu (R20), which this caller holds. This re-check is
	// a defensive invariant assertion.
	m.mu.RLock()
	revChanged := m.astroRev != astro.rev
	m.mu.RUnlock()
	if revChanged {
		return invalidOperation("astronomical context changed during planning")
	}

	// Withdraw PEC before the incompatible movement (best-effort; the firmware's motion
	// admission terminates PEC if the withdrawal cannot be confirmed).
	m.pecWithdrawBeforeMotionLocked()

	if trackingState(s) {
		rate := m.currentTrackingRaRateDps()
		err = cap.c.SlewAndTrack(dest.RaAxisDeg, dest.DecAxisDeg, rate, 0)
	} else {
		err = cap.c.SlewTo(dest.RaAxisDeg, dest.DecAxisDeg)
	}
	if err == nil {
		// On admission the firmware safely terminates the current motion (manual-cancel),
		// invalidating the manual authorization (termination matrix C.5). Clear the local
		// copy immediately rather than relying on renewal self-healing; a rejected GOTO
		// disturbs no motion, so the authorization is preserved on error.
		m.clearAuth(cap.c)
		// A slew is a lifecycle discontinuity for PEC capture (position jump, and a
		// possible meridian flip); the capture interval split is independent of PEC
		// authorization.
		m.pecSplit()
		// Only an authorized PEC session needs the post-slew STATE (for the D33
		// operation_id) and the suspension; a disabled session skips the extra read and
		// preserves the original command sequence.
		m.mu.RLock()
		authorized := m.pecRT.authorized
		m.mu.RUnlock()
		if authorized {
			var opID uint32
			if s2, serr := m.loadStateLocked(cap.c); serr == nil {
				opID = s2.OperationID
			}
			m.suspendPecSlew("slew", opID)
		}
	}
	m.invalidateState(cap.c)
	m.onSessionError(cap.c, err)
	return err
}

// SlewToTarget slews to the previously stored target coordinates. The target is read
// under the same opMu hold as the slew, so it cannot apply an old session's target to
// a replacement session (R22).
func (m *Mount) SlewToTarget() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	ra, dec := m.targetRa, m.targetDec
	raSet, decSet := m.targetRaSet, m.targetDecSet
	m.mu.RUnlock()

	if !raSet || !decSet {
		return ErrTargetNotSet
	}
	return m.slewToLocked(ra, dec)
}

// AbortSlew aborts an in-progress finite slew while preserving maintained
// astronomical tracking when it is safe to do so (owner-approved policy). It is an
// application-level operation, distinct from the global firmware STOP (D18). The
// whole sequence — the internal STOP, the per-axis cancellation and the tracking
// restoration — is serialized under opMu, so a concurrent STOP cannot interleave
// between AbortSlew's verified restoration preconditions and its TRACKING command.
func (m *Mount) AbortSlew() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	cap := m.captureSession()
	if cap.c == nil {
		return errNotConnected
	}
	// A fresh session-bound STATE observation: the abort decision must not depend
	// on a stale cached snapshot (restart/session replacement are checked here).
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return err
	}

	switch s.State {
	case "ready", "parked", "error":
		// No finite or manual motion to abort; remain in the current state.
		return nil

	case "slewing":
		// Finite slew (SLEW_TO, or the positioning phase of SLEW_AND_TRACK): stop
		// completely. Tracking was not established, so nothing is restored.
		// Revoke authorization before the STOP (no PEC communication), so it survives a
		// failed STOP; the firmware withdrawal runs after.
		m.revokePecLocal("abort slew")
		if err := cap.c.Stop(); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.clearAuth(cap.c)
		m.invalidateState(cap.c)
		m.revokePecFirmware("abort slew")
		return nil

	case "tracking":
		if !s.TrackingMaintained {
			// Manual-only continuous motion (independent MoveAxis): stop completely.
			m.revokePecLocal("abort slew")
			if err := cap.c.Stop(); err != nil {
				m.onSessionError(cap.c, err)
				return err
			}
			m.clearAuth(cap.c)
			m.invalidateState(cap.c)
			m.revokePecFirmware("abort slew")
			return nil
		}
		// Maintained tracking. A timed correction has no explicit cancel command,
		// so it is cancelled via the safety-guarded STOP + TRACKING_START path; a
		// manual correction is cancelled per-axis while the tracking session is
		// preserved.
		if s.PulseGuideRaActive || s.PulseGuideDecActive {
			return m.abortPreservingTracking(cap, s)
		}
		// Cancel active manual corrections, preserving the tracking session. STATE
		// is invalidated even on partial success: one axis may have been cancelled
		// before the other failed.
		var err error
		if s.MoveAxisRaActive {
			_, err = cap.c.MoveAxis(0, 0)
			if err == nil {
				m.storeAuth(cap.c, 0, 0, 0)
			}
		}
		if err == nil && s.MoveAxisDecActive {
			_, err = cap.c.MoveAxis(1, 0)
			if err == nil {
				m.storeAuth(cap.c, 1, 0, 0)
			}
		}
		m.invalidateState(cap.c)
		if err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		return nil
	}

	return nil
}

// abortPreservingTracking cancels a timed correction by stopping and then restoring
// the maintained tracking session, subject to the full safety conditions: a clean
// REST, valid mechanical reference, acceptable power, no limit/fault termination,
// and the same (non-replaced) session. Caller holds opMu.
func (m *Mount) abortPreservingTracking(cap sessionCapture, s *mountproto.StateResponse) error {
	// Revoke authorization before the STOP (no PEC communication), so it survives a
	// failed STOP; the firmware withdrawal runs after.
	m.revokePecLocal("abort slew")
	if err := cap.c.Stop(); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.clearAuth(cap.c)
	m.invalidateState(cap.c)
	m.revokePecFirmware("abort slew")

	s2, err := m.loadStateLocked(cap.c)
	if err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	// Safety + principal-lifecycle verification (D33): the STOP must have
	// terminated the SAME principal operation AbortSlew intended to interrupt,
	// from a clean REST with a valid reference and power. Never resume motion
	// after a safety termination or an unrelated operation's termination.
	if s2.State != "ready" || s2.PositionUncertain || !s2.Power ||
		s2.OperationID != s.OperationID || s2.TerminationReason != "stopped" {
		return nil
	}

	rate := m.currentTrackingRaRateDps()
	if err := cap.c.Tracking(rate, 0); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.invalidateState(cap.c)
	return nil
}

// TargetRA returns the stored target right ascension in hours, or an
// InvalidOperation error when the coordinate has not been configured (ASCOM).
func (m *Mount) TargetRA() (float64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.targetRaSet {
		return 0, invalidOperation("target not set")
	}
	return m.targetRa, nil
}

// TargetDec returns the stored target declination in degrees, or an InvalidOperation
// error when the coordinate has not been configured (ASCOM).
func (m *Mount) TargetDec() (float64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.targetDecSet {
		return 0, invalidOperation("target not set")
	}
	return m.targetDec, nil
}

// SetTargetRA stores the target right ascension (hours).
func (m *Mount) SetTargetRA(ra float64) error {
	if !isFinite(ra) || ra < 0 || ra >= 24 {
		return invalidValue("TargetRightAscension out of range [0,24)")
	}
	m.mu.Lock()
	m.targetRa = ra
	m.targetRaSet = true
	m.mu.Unlock()
	return nil
}

// SetTargetDec stores the target declination (degrees).
func (m *Mount) SetTargetDec(dec float64) error {
	if !isFinite(dec) || dec < -90 || dec > 90 {
		return invalidValue("TargetDeclination out of range [-90,90]")
	}
	m.mu.Lock()
	m.targetDec = dec
	m.targetDecSet = true
	m.mu.Unlock()
	return nil
}

// currentTrackingRaRateDps returns the signed RA tracking rate for the selected
// ASCOM DriveRate (gateway-owned astronomy).
func (m *Mount) currentTrackingRaRateDps() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return trackingRaRateDps(m.selectedTrackingRate)
}
