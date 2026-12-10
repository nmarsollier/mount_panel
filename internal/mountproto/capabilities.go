package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// CapabilitiesResponse is the mount identity (from the handshake) plus the
// mount-specific mechanical capabilities (from the CAPS command).
type CapabilitiesResponse struct {
	Proto           int
	DeviceType      string
	DeviceID        string
	Name            string
	FirmwareVersion string
	BootID          uint32
	Caps            MountCaps
}

// MountCaps is the 16-field mechanical capability contract (D31 + MOUNT v5): geometry,
// the RA reference offset, the physical and default limits, the velocity/acceleration
// ceilings, and the static effective manual (MoveAxis) capability. Gear ratio, full-step
// angle, canonical resolution, MRES, chopper, pulse budget and speed tables are
// deliberately absent.
type MountCaps struct {
	Geometry             string
	RaReferenceOffsetDeg float64
	RaHardMin            float64
	RaHardMax            float64
	DecHardMin           float64
	DecHardMax           float64
	RaDefMin             float64
	RaDefMax             float64
	DecDefMin            float64
	DecDefMax            float64
	MaxSlewDps           float64
	MaxContinuousDps     float64
	AccelDps2            float64
	DecelDps2            float64
	MaxManualDps         float64
}

// Caps asks the mount for its static capabilities.
func (c *Client) Caps() (*CapabilitiesResponse, error) {
	_, out, err := c.request(context.Background(), CmdCaps, nil, nil, c.parseCaps)
	if err != nil {
		return nil, err
	}
	return out.(*CapabilitiesResponse), nil
}

// parseCaps parses the CAPS success fields into the typed response, rejecting
// malformed fields instead of substituting zeros.
func (c *Client) parseCaps(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	ident := c.Identity()
	caps := &CapabilitiesResponse{
		Proto:           ident.Proto,
		DeviceType:      "mount",
		DeviceID:        ident.DeviceID,
		Name:            ps.Text(f[0], maxName, "name"),
		FirmwareVersion: ident.FirmwareVersion,
		BootID:          ident.BootID,
		Caps: MountCaps{
			Geometry:             ps.Enum(f[1], geometryNames, "geometry"),
			RaReferenceOffsetDeg: ps.Float(f[2], "ra_reference_offset_deg"),
			RaHardMin:            ps.Float(f[3], "ra_hard_min"),
			RaHardMax:            ps.Float(f[4], "ra_hard_max"),
			DecHardMin:           ps.Float(f[5], "dec_hard_min"),
			DecHardMax:           ps.Float(f[6], "dec_hard_max"),
			RaDefMin:             ps.Float(f[7], "ra_def_min"),
			RaDefMax:             ps.Float(f[8], "ra_def_max"),
			DecDefMin:            ps.Float(f[9], "dec_def_min"),
			DecDefMax:            ps.Float(f[10], "dec_def_max"),
			MaxSlewDps:           ps.nonNegative(f[11], "max_slew_dps"),
			MaxContinuousDps:     ps.nonNegative(f[12], "max_continuous_dps"),
			AccelDps2:            ps.positive(f[13], "accel_dps2"),
			DecelDps2:            ps.positive(f[14], "decel_dps2"),
			MaxManualDps:         ps.nonNegative(f[15], "max_manual_dps"),
		},
	}
	/* The static effective manual capability is derived by the firmware as
	 * min(max_manual_dps, max_continuous_dps, pulse budget), so it can never exceed the
	 * continuous ceiling; a report that violates this is inconsistent, never silently
	 * clamped. */
	if caps.Caps.MaxManualDps > caps.Caps.MaxContinuousDps {
		ps.Fail("max_manual_dps %v exceeds max_continuous_dps %v",
			caps.Caps.MaxManualDps, caps.Caps.MaxContinuousDps)
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return caps, nil
}
