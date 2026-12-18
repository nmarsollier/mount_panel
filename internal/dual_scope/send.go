package dual_scope

import (
	"context"
	"errors"

	"github.com/nmarsollier/mount_panel/internal/nina"
)

// SendAdjusted verifies the destination's instrument identity against the
// calibration, computes the adjusted guidescope coordinates and sends them to the
// guidescope's Framing Assistant. It never sends a calibration's correction to a
// different optical configuration.
func SendAdjusted(ctx context.Context, cal Calibration, guideEndpoint string, raDeg, decDeg float64, flipped bool) error {
	if !validCoord(raDeg, decDeg) {
		return errors.New("dual_scope: target coordinates out of range")
	}

	// Re-discover immediately before sending and verify the destination identity,
	// so a calibration correction is never sent to another optical configuration.
	instances := nina.Discover(ctx)
	var guide *nina.Instance
	for i := range instances {
		if instances[i].Endpoint == guideEndpoint {
			guide = &instances[i]
			break
		}
	}
	if guide == nil {
		return errors.New("dual_scope: guidescope instance not found")
	}
	if !identityMatches(cal.Guide, *guide) {
		return errors.New("dual_scope: guidescope identity does not match the calibration")
	}

	theta := cal.ThetaM
	if flipped {
		theta += 180
	}
	adjRA, adjDec := Adjust(cal.Offset, raDeg, decDeg, theta)
	return nina.SetCoordinates(ctx, guideEndpoint, adjRA, adjDec)
}

// identityMatches reports whether a freshly discovered instance matches the
// instrument identity stored at calibration. The camera is the physical optical
// configuration and must match whenever both are known; the stable N.I.N.A.
// profile ID (else the profile name) must match too. An unverifiable match is
// never treated as a match.
func identityMatches(stored Instrument, inst nina.Instance) bool {
	if stored.CameraName != "" && inst.CameraName != stored.CameraName {
		return false
	}
	if stored.ProfileID != "" {
		return inst.ProfileID == stored.ProfileID
	}
	return stored.ProfileName != "" && inst.ProfileName == stored.ProfileName
}
