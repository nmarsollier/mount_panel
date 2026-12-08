package mount

import (
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// SlewToCoordinates starts an asynchronous slew to equatorial coordinates.
func (m *Mount) SlewToCoordinates(ra, dec float64) error {
	return m.SlewTo(ra, dec, 4)
}

// planDestination is the single astronomical GOTO planner (ASTRO01.6): it computes
// the mechanical destination for a target from one coherent observation — caps,
// position, limits, site and time. Pure: no session or gateway reads.
func planDestination(caps *mountproto.CapabilitiesResponse, s *mountproto.StateResponse, cfg *mountproto.ConfigResponse, site siteTime, raHours, decDeg float64) (AxisCoordinates, bool) {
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
	}
	current := AxisCoordinates{RaAxisDeg: s.RaDeg, DecAxisDeg: s.DecDeg}
	eq := EquatorialCoordinates{RaHours: raHours, DecDeg: decDeg}
	plan := SlewPlan{SpeedDps: caps.Caps.MaxSlewDps, AccelDps2: caps.Caps.AccelDps2, DecelDps2: caps.Caps.DecelDps2}
	if geometry == GeometryGerman {
		return germanPlanGoto(ctx, caps.Caps.RaReferenceOffsetDeg, eq, current, pierSideAuto, plan)
	}
	return forkPlanGoto(ctx, eq, current, plan)
}

// SlewTo starts an asynchronous slew to the given equatorial coordinates (RA in
// hours, DEC in degrees). The speed parameter is ignored (D14); the firmware uses
// max_slew_dps. Maintained tracking is preserved via SLEW_AND_TRACK, which requires
// REST — a continuous session is closed first (TRACKING_STOP) before the composite.
// The captured intent is validated at transport admission, so a concurrent global
// STOP / tracking disable / PARK / RESET / session replacement vetoes both the
// prerequisite and the final motion command.
func (m *Mount) SlewTo(ra, dec float64, speed int) error {
	if !isFinite(ra) || ra < 0 || ra >= 24 {
		return invalidValue("RightAscension out of range [0,24)")
	}
	if !isFinite(dec) || dec < -90 || dec > 90 {
		return invalidValue("Declination out of range [-90,90]")
	}
	// Pre-validate before interrupting maintained tracking: a confirmed site is
	// required to plan the destination (D08).
	if !m.siteConfigured() {
		return errSiteNotConfigured
	}

	cap, err := m.captureMotionIntent()
	if err != nil {
		return err
	}
	s, err := m.readState(cap.c, cap.stateCache, alpacaFreshness)
	if err != nil {
		return err
	}
	cfg, err := m.readConfig(cap.c, cap.configCache, configFreshness)
	if err != nil {
		return err
	}
	site, _ := m.captureSiteTime()
	maintained := trackingState(s)

	// Pre-validate reachability BEFORE interrupting tracking: an unreachable target
	// must not stop a valid maintained session.
	if _, ok := planDestination(cap.caps, s, cfg, site, ra, dec); !ok {
		return &mountproto.Error{Code: mountproto.ResultOutOfRange, Name: "target unreachable"}
	}

	// SLEW_TO/SLEW_AND_TRACK are admitted from REST only (D28). Close a continuous
	// session, then re-plan with the post-transition position and time. The
	// prerequisite carries the admission predicate and clears the authorizations
	// (tracking termination, C.5); an obsolete composite is vetoed here.
	if s.State == "tracking" {
		if err := cap.c.TrackingStop(mountproto.RequestHooks{
			Admit:      m.admissionHook(cap.c, cap.epoch),
			OnResponse: m.clearAuth(cap.c),
		}); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.invalidateState(cap.c)
		s, err = m.loadState(cap.c)
		if err != nil {
			return err
		}
		site, _ = m.captureSiteTime()
	}

	dest, ok := planDestination(cap.caps, s, cfg, site, ra, dec)
	if !ok {
		return &mountproto.Error{Code: mountproto.ResultOutOfRange, Name: "target unreachable"}
	}

	if maintained {
		rate := m.currentTrackingRaRateDps()
		err = cap.c.SlewAndTrack(dest.RaAxisDeg, dest.DecAxisDeg, rate, 0, cap.caps.Caps.MaxContinuousDps, m.motionHooks(cap.c, cap.epoch))
	} else {
		err = cap.c.SlewTo(dest.RaAxisDeg, dest.DecAxisDeg, m.motionHooks(cap.c, cap.epoch))
	}
	m.invalidateState(cap.c)
	m.onSessionError(cap.c, err)
	return err
}

// SlewToTarget slews to the previously stored target coordinates.
func (m *Mount) SlewToTarget() error {
	m.mu.RLock()
	ra, dec := m.targetRa, m.targetDec
	m.mu.RUnlock()

	if ra == 0 && dec == 0 {
		return invalidValue("Target not set")
	}
	return m.SlewTo(ra, dec, 2)
}

// AbortSlew aborts an in-progress finite slew while preserving maintained
// astronomical tracking when it is safe to do so (owner-approved policy). It is an
// application-level operation, distinct from the global firmware STOP (D18). Every
// command it issues — the internal STOP, the per-axis cancellation and the tracking
// restoration — carries the captured intent's admission predicate, so an obsolete
// AbortSlew cannot interfere with a newer unrelated operation; none of these
// internal commands advances the epoch, so the operation does not self-invalidate.
func (m *Mount) AbortSlew() error {
	cap, err := m.captureMotionIntent()
	if err != nil {
		return err
	}
	// A fresh session-bound STATE observation: the abort decision must not depend
	// on a stale cached snapshot (restart/session replacement are checked here).
	s, err := m.loadState(cap.c)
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
		if err := cap.c.Stop(mountproto.RequestHooks{
			Admit:      m.admissionHook(cap.c, cap.epoch),
			OnResponse: m.clearAuth(cap.c),
		}); err != nil {
			m.onSessionError(cap.c, err)
			return err
		}
		m.invalidateState(cap.c)
		return nil

	case "tracking":
		if !s.TrackingMaintained {
			// Manual-only continuous motion (independent MoveAxis): stop completely.
			if err := cap.c.Stop(mountproto.RequestHooks{
				Admit:      m.admissionHook(cap.c, cap.epoch),
				OnResponse: m.clearAuth(cap.c),
			}); err != nil {
				m.onSessionError(cap.c, err)
				return err
			}
			m.invalidateState(cap.c)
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
		if s.MoveAxisRaActive {
			_, err = cap.c.MoveAxis(0, 0, mountproto.RequestHooks{
				Admit:      m.admissionHook(cap.c, cap.epoch),
				OnResponse: m.storeAuth(cap.c, 0, 0),
			})
		}
		if err == nil && s.MoveAxisDecActive {
			_, err = cap.c.MoveAxis(1, 0, mountproto.RequestHooks{
				Admit:      m.admissionHook(cap.c, cap.epoch),
				OnResponse: m.storeAuth(cap.c, 1, 0),
			})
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
// and the same (non-replaced) session.
func (m *Mount) abortPreservingTracking(cap sessionCapture, s *mountproto.StateResponse) error {
	if err := cap.c.Stop(mountproto.RequestHooks{
		Admit:      m.admissionHook(cap.c, cap.epoch),
		OnResponse: m.clearAuth(cap.c),
	}); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.invalidateState(cap.c)

	s2, err := m.loadState(cap.c)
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
	if err := cap.c.TrackingStart(rate, 0, cap.caps.Caps.MaxContinuousDps, m.motionHooks(cap.c, cap.epoch)); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	m.invalidateState(cap.c)
	return nil
}

// TargetRA returns the stored target right ascension in hours.
func (m *Mount) TargetRA() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.targetRa
}

// TargetDec returns the stored target declination in degrees.
func (m *Mount) TargetDec() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.targetDec
}

// SetTargetRA stores the target right ascension (hours).
func (m *Mount) SetTargetRA(ra float64) error {
	if !isFinite(ra) || ra < 0 || ra >= 24 {
		return invalidValue("TargetRightAscension out of range [0,24)")
	}
	m.mu.Lock()
	m.targetRa = ra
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
