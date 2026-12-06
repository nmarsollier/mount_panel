package mount

import (
	"fmt"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// slewingState reports whether the state snapshot shows a slew in progress.
func slewingState(s *mountproto.StateResponse) bool {
	return s.State == "slewing"
}

// trackingState reports whether any automatic tracking mode is active.
func trackingState(s *mountproto.StateResponse) bool {
	if s.State == "error" {
		return false
	}
	return s.Tracking != "none"
}

// pierUnknown is the ASCOM PierSide value for a fork mount: it has no side of
// pier, so SideOfPier and DestinationSideOfPier return it.
const pierUnknown = -1

// pierSideState returns the ASCOM PierSide (0 pierEast / 1 pierWest) parsed
// from the protocol pier_side string, for a German equatorial.
func pierSideState(s *mountproto.StateResponse) int {
	if s.PierSide == "west" {
		return 1
	}
	return 0
}

// RightAscension returns the current right ascension in hours.
func (m *Mount) RightAscension() (float64, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	return s.Ra, nil
}

// Declination returns the current declination in degrees.
func (m *Mount) Declination() (float64, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return 0, err
	}
	return s.Dec, nil
}

// SideOfPier returns pierUnknown (-1) for a fork, or 0 (pierEast) / 1
// (pierWest) for a German equatorial. It returns pierUnknown when the mechanical
// reference is uncertain (position_uncertain) — after an aborted move the
// reported side is not trustworthy. The state is still fetched so a disconnected
// mount reports Not Connected. The meridian flip is captured with the snapshot so
// the interpretation belongs to the same session (E287).
func (m *Mount) SideOfPier() (int, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return 0, errNotConnected
	}
	s, err := m.readState(cap.c, cap.stateCache, alpacaFreshness)
	if err != nil {
		return 0, err
	}
	return sideOfPier(s, cap.meridianFlip), nil
}

// sideOfPier reports the pier side from a fresh state snapshot: pierUnknown for
// a fork or when the position is uncertain, otherwise east (0) / west (1).
func sideOfPier(s *mountproto.StateResponse, meridianFlip bool) int {
	if !meridianFlip || s.PositionUncertain {
		return pierUnknown
	}
	return pierSideState(s)
}

// destinationSideFromResponse maps the firmware's side string to the ASCOM
// PierSide, rejecting anything that is not a known side so an unexpected
// firmware response surfaces as an error instead of a fabricated EAST.
func destinationSideFromResponse(side string) (int, error) {
	switch side {
	case "east":
		return 0, nil
	case "west":
		return 1, nil
	default:
		return pierUnknown, fmt.Errorf("invalid destination pier side: %q", side)
	}
}

// DestinationSideOfPier asks the firmware which pier side a slew to the given
// coordinates would select at this instant — the same selection a real goto
// would make. A fork (no meridian flip) always returns pierUnknown. No
// astronomy is computed here: the firmware is the single source of truth, and
// an unreachable destination is propagated as an error.
func (m *Mount) DestinationSideOfPier(raHours, decDeg float64) (int, error) {
	if !m.MeridianFlip() {
		return pierUnknown, nil
	}
	c, err := m.getConn()
	if err != nil {
		return 0, err
	}
	resp, err := c.DestinationSideOfPier(raHours, decDeg)
	if err != nil {
		m.onSessionError(c, err)
		return 0, err
	}
	return destinationSideFromResponse(resp.Side)
}

// Slewing reports whether a slew is in progress.
func (m *Mount) Slewing() (bool, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return slewingState(s), nil
}

// Tracking reports whether any automatic tracking mode is active.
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
	return s.AtPark, nil
}

// AtHome reports whether the mount is at the home position.
func (m *Mount) AtHome() (bool, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return s.AtHome, nil
}

// IsPulseGuiding reports whether a guide pulse is active.
func (m *Mount) IsPulseGuiding() (bool, error) {
	s, err := m.state(pulseFreshness)
	if err != nil {
		return false, err
	}
	return s.Guiding, nil
}
