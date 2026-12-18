package ui

import (
	"strings"

	"github.com/nmarsollier/mount_panel/internal/alpacatelescope"
	"github.com/nmarsollier/mount_panel/internal/dual_scope"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// pierSideName maps the ASCOM PierSide integer to the N.I.N.A. side string.
func pierSideName(side int) string {
	switch side {
	case 0:
		return "pierEast"
	case 1:
		return "pierWest"
	default:
		return "pierUnknown"
	}
}

// dualScopeFlip determines whether the adjusted guidescope coordinates require
// the 180° meridian-flip rotation, and whether that determination is reliable.
//
// A fork (Polar) never flips. A German equatorial reuses our mount's
// destination-side planner only when the calibration's recorded N.I.N.A.
// telescope identity verifiably matches the mount this gateway controls; it is
// never assumed merely because the mount is connected. When that verification or
// the planner is unavailable (disconnected mount, unconfigured site, unreachable
// target) the result is reported as unknown rather than silently assuming the
// calibration side.
func dualScopeFlip(cal dual_scope.Calibration, raDeg, decDeg float64) (flipped, known bool) {
	switch cal.AlignmentMode {
	case "Polar":
		return false, true // fork: no meridian flip
	case "GermanPolar":
		// fall through to the mount planner
	default:
		return false, false // unknown geometry: limitation
	}

	m := mount.Get()
	if m == nil || !ninaControlsOurMount(cal) {
		return false, false // mount not initialized or not verifiably ours: limitation
	}
	side, err := m.DestinationSideOfPierJ2000(raDeg/15, decDeg)
	if err != nil || side < 0 {
		return false, false // not connected / no site / unreachable: limitation
	}
	if cal.SideOfPier == "" || cal.SideOfPier == "pierUnknown" {
		return false, false // no recorded calibration side: limitation
	}
	return pierSideName(side) != cal.SideOfPier, true
}

// ninaControlsOurMount reports whether the calibration's recorded N.I.N.A.
// telescope identity matches the logical Alpaca telescope this gateway exposes
// ("NRM TELESCOPE" / "nrm-telescope"). It is the identity N.I.N.A. sees, not the
// firmware profile identity; an empty or mismatched identity is never treated as
// a match.
func ninaControlsOurMount(cal dual_scope.Calibration) bool {
	if cal.MountDeviceId == "" && cal.MountName == "" && cal.MountDisplayName == "" {
		return false
	}
	name := alpacatelescope.TelescopeName()
	uniqueID := alpacatelescope.TelescopeUniqueID()
	return equalFold(cal.MountName, name) ||
		equalFold(cal.MountDisplayName, name) ||
		equalFold(cal.MountDeviceId, uniqueID) ||
		equalFold(cal.MountDeviceId, name)
}

func equalFold(a, b string) bool {
	return a != "" && strings.EqualFold(a, b)
}
