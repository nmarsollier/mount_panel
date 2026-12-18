package dual_scope

import (
	"context"
	"fmt"

	"github.com/nmarsollier/mount_panel/internal/nina"
)

// Calibrate captures and plate-solves both instruments and returns the optical
// alignment. It never issues mount SYNC or movement: the solve path only reads the
// mount's current position as a search hint.
func Calibrate(ctx context.Context, main, guide nina.Instance) (Calibration, error) {
	mainRes, err := nina.CaptureSolve(ctx, main.Endpoint, -1)
	if err != nil {
		return Calibration{}, fmt.Errorf("main telescope solve: %w", err)
	}
	guideRes, err := nina.CaptureSolve(ctx, guide.Endpoint, -1)
	if err != nil {
		return Calibration{}, fmt.Errorf("guidescope solve: %w", err)
	}
	mainRA, mainDec, mainPA, err := mainRes.Solved()
	if err != nil {
		return Calibration{}, fmt.Errorf("main telescope: %w", err)
	}
	guideRA, guideDec, guidePA, err := guideRes.Solved()
	if err != nil {
		return Calibration{}, fmt.Errorf("guidescope: %w", err)
	}

	offset := Transform(mainRA, mainDec, mainPA, guideRA, guideDec)

	// Record the mount geometry and current pier side (best effort). The API does
	// not expose a destination side of pier, so the flip is not auto-inferred.
	side, alignment := "", ""
	mountName, mountDisplay, mountDevice := "", "", ""
	if mi, err := nina.GetMountInfo(ctx, main.Endpoint); err == nil {
		side, alignment = mi.SideOfPier, mi.AlignmentMode
		mountName, mountDisplay, mountDevice = mi.Name, mi.DisplayName, mi.DeviceId
	}

	return Calibration{
		Main:             instrumentOf(main),
		Guide:            instrumentOf(guide),
		Offset:           offset,
		ThetaM:           mainPA,
		GuidePA:          guidePA,
		MainRADeg:        mainRA,
		MainDecDeg:       mainDec,
		GuideRADeg:       guideRA,
		GuideDecDeg:      guideDec,
		AngularOffsetDeg: angularOffsetDeg(offset),
		SideOfPier:       side,
		AlignmentMode:    alignment,
		MountName:        mountName,
		MountDisplayName: mountDisplay,
		MountDeviceId:    mountDevice,
	}, nil
}

func instrumentOf(i nina.Instance) Instrument {
	return Instrument{
		ProfileID:   i.ProfileID,
		ProfileName: i.ProfileName,
		CameraName:  i.CameraName,
	}
}
