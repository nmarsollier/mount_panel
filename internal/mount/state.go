package mount

import (
	"errors"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// ErrSiteNotConfigured is returned when the gateway has no confirmed site and the
// equatorial reconstruction cannot be trusted. It is exported so the Alpaca layer
// maps it to ValueNotSet (1026), never NotConnected (ALP16).
var ErrSiteNotConfigured = errors.New("site not configured")

// ErrPositionUncertain is returned when the firmware reports an uncertain
// mechanical reference (position_uncertain), so the reconstructed astronomical
// coordinates cannot be trusted. It is exported so the Alpaca layer maps it to
// InvalidOperation (1035), never a fabricated coordinate (CP5-R03/R04). It is a
// presentation/contract condition, not a physical disconnection.
var ErrPositionUncertain = errors.New("mechanical reference uncertain")

// slewingState reports whether the mount is publicly "slewing" (E534): a finite
// positioning in progress, or an active manual MoveAxis component. Maintained base
// tracking alone and PulseGuide alone do not imply slewing.
func slewingState(s *mountproto.StateResponse) bool {
	if s.State == "slewing" {
		return true
	}
	return s.MoveAxisRaActive || s.MoveAxisDecActive
}

// trackingState reports whether a maintained astronomical tracking session is
// active. It uses the normative tracking_maintained field (D23), not the continuous
// execution state: a manual-only MoveAxis session has state == TRACKING but
// tracking_maintained == false and must not be reported as maintained tracking.
func trackingState(s *mountproto.StateResponse) bool {
	if s.State == "error" {
		return false
	}
	return s.TrackingMaintained
}

// pierUnknown is the ASCOM PierSide value for a fork mount (no side of pier).
const pierUnknown = -1

// sideOfPier reports the ASCOM PierSide (0 east / 1 west) from the mechanical DEC
// axis sign for a German equatorial; pierUnknown for a fork or an uncertain
// reference.
func sideOfPier(s *mountproto.StateResponse, meridianFlip bool) int {
	if !meridianFlip || s.PositionUncertain {
		return pierUnknown
	}
	return pierSideFromDecAxis(GeometryGerman, s.DecDeg)
}

// siteTime is a coherent snapshot of the gateway-owned site and time.
type siteTime struct {
	lat     float64
	lon     float64
	unixSec float64
}

// astroContext is one coherent, mu-guarded snapshot of the gateway-owned
// astronomical context: the site/time, the single-point correction, its revision and
// the session identity (R14/R16). A single RLock acquisition makes the site, the
// manual-time offset, the correction, the revision and the session mutually
// consistent.
type astroContext struct {
	site    siteTime
	siteSet bool
	sync    *syncRotation
	rev     uint64
	conn    *mountproto.Client
}

// captureAstro reads the site, the advancing manual-time offset, the sync correction,
// its revision and the session identity in one pass.
func (m *Mount) captureAstro() astroContext {
	m.mu.RLock()
	var lat, lon float64
	if m.site.lat != nil {
		lat = *m.site.lat
	}
	if m.site.lon != nil {
		lon = *m.site.lon
	}
	offset := m.manualUTCOffset
	set := m.site.lat != nil && m.site.lon != nil
	sync := m.sync
	rev := m.astroRev
	conn := m.conn
	m.mu.RUnlock()
	now := time.Now().UTC().Add(offset)
	return astroContext{
		site:    siteTime{lat: lat, lon: lon, unixSec: float64(now.UnixNano()) / 1e9},
		siteSet: set,
		sync:    sync,
		rev:     rev,
		conn:    conn,
	}
}

// observation is a coherent logical observation: the session STATE, its caps, the
// gateway-owned site/time, the meridian flip and the single-point astronomical
// correction, all bound to one session (E280).
type observation struct {
	state        *mountproto.StateResponse
	caps         *mountproto.CapabilitiesResponse
	site         siteTime
	siteSet      bool
	meridianFlip bool
	sync         *syncRotation
}

// observe captures one coherent observation of the mount.
func (m *Mount) observe(maxAge time.Duration) (observation, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return observation{}, errNotConnected
	}
	s, err := m.readState(cap.c, cap.stateCache, maxAge)
	if err != nil {
		return observation{}, err
	}
	astro := m.captureAstro()
	if astro.conn != cap.c {
		// The session changed between the STATE read and the astro capture; the
		// mechanical observation and the astronomical reference no longer belong to
		// the same session (R16).
		return observation{}, errNotConnected
	}
	return observation{state: s, caps: cap.caps, site: astro.site, siteSet: astro.siteSet, meridianFlip: cap.meridianFlip, sync: astro.sync}, nil
}

// equatorial reconstructs the astronomical coordinates from the mechanical axis
// position via the Go geometry, using one coherent (caps, site/time) context, and
// applies the single-point astronomical correction when one is established (nil
// sync = uncorrected, the ASTRO01 behaviour).
func equatorial(caps *mountproto.CapabilitiesResponse, site siteTime, s *mountproto.StateResponse, sync *syncRotation) EquatorialCoordinates {
	ctx := GeometryContext{LatDeg: site.lat, LonDeg: site.lon, UnixSeconds: site.unixSec}
	axis := AxisCoordinates{RaAxisDeg: s.RaDeg, DecAxisDeg: s.DecDeg}
	var eq EquatorialCoordinates
	if caps.Caps.Geometry == "german" {
		eq = germanAxisToEquatorial(ctx, caps.Caps.RaReferenceOffsetDeg, axis)
	} else {
		eq = forkAxisToEquatorial(ctx, axis)
	}
	if sync != nil {
		eq = applySyncForward(eq, sync, lstHours(site.lon, site.unixSec))
	}
	return eq
}

// requireSite reports an error when the site is unconfigured (D08: an unconfigured
// zero site is not a confirmed astronomical reference).
func (o observation) requireSite() error {
	if !o.siteSet {
		return ErrSiteNotConfigured
	}
	return nil
}

// RightAscension returns the current right ascension in hours (reconstructed).
// An uncertain mechanical reference yields ErrPositionUncertain, never a
// fabricated coordinate (CP5-R03/R04).
func (m *Mount) RightAscension() (float64, error) {
	o, err := m.observe(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	if err := o.requireSite(); err != nil {
		return 0, err
	}
	if o.state.PositionUncertain {
		return 0, ErrPositionUncertain
	}
	return equatorial(o.caps, o.site, o.state, o.sync).RaHours, nil
}

// Declination returns the current declination in degrees (reconstructed).
// An uncertain mechanical reference yields ErrPositionUncertain (CP5-R03/R04).
func (m *Mount) Declination() (float64, error) {
	o, err := m.observe(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	if err := o.requireSite(); err != nil {
		return 0, err
	}
	if o.state.PositionUncertain {
		return 0, ErrPositionUncertain
	}
	return equatorial(o.caps, o.site, o.state, o.sync).DecDeg, nil
}

// SideOfPier returns pierUnknown (-1) for a fork or an uncertain reference,
// otherwise 0 (pierEast) / 1 (pierWest) from the mechanical DEC axis sign.
func (m *Mount) SideOfPier() (int, error) {
	o, err := m.observe(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	return sideOfPier(o.state, o.meridianFlip), nil
}

// DestinationSideOfPier predicts, without moving, which pier side a slew to the
// given coordinates would select, using the same planner as SlewTo. A fork always
// returns pierUnknown; an unconfigured site is refused.
func (m *Mount) DestinationSideOfPier(raHours, decDeg float64) (int, error) {
	if !m.MeridianFlip() {
		return pierUnknown, nil
	}
	if !m.siteConfigured() {
		return 0, ErrSiteNotConfigured
	}
	cap := m.captureSession()
	if cap.c == nil {
		return 0, errNotConnected
	}
	s, err := m.readState(cap.c, cap.stateCache, alpacaFreshness)
	if err != nil {
		return 0, err
	}
	cfg, err := m.readConfig(cap.c, cap.configCache, configFreshness)
	if err != nil {
		return 0, err
	}
	astro := m.captureAstro()
	if astro.conn != cap.c {
		return 0, errNotConnected
	}
	axis, ok := planDestination(cap.caps, s, cfg, astro.site, raHours, decDeg, astro.sync)
	if !ok {
		return 0, &mountproto.Error{Code: mountproto.ResultOutOfRange, Name: "target unreachable"}
	}
	if axis.PierSide < 0 {
		return pierUnknown, nil
	}
	return axis.PierSide, nil
}

// DestinationSideOfPierJ2000 predicts, without moving, which pier side a slew to
// the given J2000 coordinates (RA hours, DEC degrees) would select, precessing to
// mean-of-date first. It reuses the same planner as SlewTo, so the destination
// side is determined by the full German geometry rather than inferred from hour
// angle alone. A fork always returns pierUnknown; an unconfigured site or a
// disconnected mount is refused.
func (m *Mount) DestinationSideOfPierJ2000(raJ2000Hours, decJ2000Deg float64) (int, error) {
	astro := m.captureAstro()
	raMD, decMD := precessJ2000ToDate(raJ2000Hours, decJ2000Deg, 0, 0, astro.site.unixSec)
	return m.DestinationSideOfPier(raMD, decMD)
}

// Slewing reports whether a finite slew is in progress.
func (m *Mount) Slewing() (bool, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return slewingState(s), nil
}

// Tracking reports whether maintained astronomical tracking is active.
func (m *Mount) Tracking() (bool, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return trackingState(s), nil
}

// AtPark reports whether the mount is parked.
func (m *Mount) AtPark() (bool, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return s.State == "parked", nil
}

// AtHome reports whether the mount is at the exact home position.
func (m *Mount) AtHome() (bool, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return s.AtHome, nil
}

// IsPulseGuiding reports whether a guide pulse is active on either axis.
func (m *Mount) IsPulseGuiding() (bool, error) {
	s, err := m.state(pulseFreshness)
	if err != nil {
		return false, err
	}
	return s.PulseGuideRaActive || s.PulseGuideDecActive, nil
}
