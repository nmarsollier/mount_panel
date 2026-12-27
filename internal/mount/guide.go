package mount

import (
	"time"

	"github.com/nmarsollier/mount_panel/internal/pec"
)

// PulseGuide executes a guide pulse in the given direction (0 North, 1 South,
// 2 East, 3 West) for the given duration in milliseconds. The gateway translates
// the astronomical direction to a mechanical axis and signed correction velocity
// via the ASTRO01.6 guide-direction transform (D34), using the captured session's
// caps and a fresh position read under opMu. The whole operation is serialized under
// opMu, so a concurrent STOP/tracking disable cannot interleave with the pulse.
func (m *Mount) PulseGuide(direction, durationMs int) error {
	if direction < 0 || direction > 3 {
		return invalidValue("Invalid guide direction")
	}
	if durationMs <= 0 || durationMs > 30000 {
		return invalidValue("Duration out of range (1-30000 ms)")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	cap := m.captureSession()
	if cap.c == nil {
		return errNotConnected
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return err
	}
	geometry := GeometryFork
	if cap.caps.Caps.Geometry == "german" {
		geometry = GeometryGerman
	}
	// The fork hemisphere depends on the site latitude; a german mount does not.
	if geometry == GeometryFork && !m.siteConfigured() {
		return ErrSiteNotConfigured
	}
	axis, velocityDps, ok := guideDirectionCorrection(geometry, m.SiteLatitude(), s.DecDeg, m.GuideRateRA(), m.GuideRateDec(), direction)
	if !ok {
		return invalidValue("Invalid guide direction")
	}
	sendTime := time.Now()
	if err := cap.c.PulseGuide(uint8(axis), velocityDps, uint32(durationMs)); err != nil {
		m.onSessionError(cap.c, err)
		return err
	}
	acceptTime := time.Now()
	m.invalidateState(cap.c)
	// Capture accepted RA pulses for supervised PEC learning (CP4.2.1). The
	// pre-pulse STATE s is still valid here and the send succeeded (accepted);
	// an accepted request is not proof of executed displacement.
	if axis == 0 {
		o := pec.Observation{
			SendWallClockMs:   sendTime.UnixMilli(),
			AcceptWallClockMs: acceptTime.UnixMilli(),
			PhaseDeg:          s.RaDeg,
			VelocityDps:       velocityDps,
			DurationMs:        uint32(durationMs),
			PierSide:          pierSideLabel(sideOfPier(s, cap.meridianFlip)),
			BootID:            s.BootID,
			Tracking:          s.TrackingMaintained,
			Uncertain:         s.PositionUncertain,
		}
		// Never collect learning observations while PEC is (or may be) compensating:
		// use the actual pre-pulse STATE.PecActive plus the runtime state.
		if !m.pecCompensating() && !s.PecActive {
			m.pecObserve(o)
		}
		// Feed the runtime activation service (phase recovery + circuit breaker); a
		// non-empty trip reason withdraws PEC under the already-held opMu (never
		// re-acquiring it — see pecWithdrawLocked).
		if reason := m.pecFeedRuntime(o, s.PecActive); reason != "" {
			m.pecWithdrawLocked(reason)
		}
	}
	return nil
}

// SetGuideRateRA stores the RA guide rate in deg/s (gateway-owned) and persists it.
func (m *Mount) SetGuideRateRA(rate float64) error {
	if !isFinite(rate) || rate < 0 || rate > 1 {
		return invalidValue("GuideRateRightAscension out of range (0-1 deg/s)")
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.GuideRateRa = &rate
	return m.updateConfig(next)
}

// SetGuideRateDec stores the DEC guide rate in deg/s (gateway-owned) and persists it.
func (m *Mount) SetGuideRateDec(rate float64) error {
	if !isFinite(rate) || rate < 0 || rate > 1 {
		return invalidValue("GuideRateDeclination out of range (0-1 deg/s)")
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.GuideRateDec = &rate
	return m.updateConfig(next)
}

// SetGuideRates stores the RA and DEC guide rates from their sidereal fractions
// (1.0 = the sidereal rate) and persists them as deg/s. This is the UI-facing
// entry point: the Settings form edits a multiple of the sidereal rate, while the
// persisted value (and the ASCOM/Alpaca setters SetGuideRateRA/SetGuideRateDec)
// use deg/s.
func (m *Mount) SetGuideRates(raFraction, decFraction float64) error {
	if !isFinite(raFraction) || raFraction < 0 || !isFinite(decFraction) || decFraction < 0 {
		return invalidValue("Guide rate out of range (>= 0 × sidereal)")
	}
	raDps := siderealDps * raFraction
	decDps := siderealDps * decFraction
	if raDps > 1 || decDps > 1 {
		return invalidValue("Guide rate out of range (0-1 deg/s)")
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	next := m.currentConfig()
	next.GuideRateRa = &raDps
	next.GuideRateDec = &decDps
	return m.updateConfig(next)
}
