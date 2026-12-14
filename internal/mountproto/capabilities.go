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

// MountCaps is the 16-field mechanical capability contract (MOUNT v6): geometry,
// the RA reference offset, the physical and default limits, the effective Fine/High
// velocity ceilings and resolutions, and the derived symmetric acceleration. Gear
// ratio, full-step angle, canonical resolution, MRES, chopper, pulse budget and
// speed tables are deliberately absent; the firmware is the single mechanical
// authority and the gateway consumes its results.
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
	FineVelocityDps      float64
	HighVelocityDps      float64
	FineResolutionArcsec float64
	HighResolutionArcsec float64
	AccelDps2            float64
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
			FineVelocityDps:      ps.nonNegative(f[11], "fine_velocity_dps"),
			HighVelocityDps:      ps.nonNegative(f[12], "high_velocity_dps"),
			FineResolutionArcsec: ps.positive(f[13], "fine_resolution_arcsec"),
			HighResolutionArcsec: ps.positive(f[14], "high_resolution_arcsec"),
			AccelDps2:            ps.positive(f[15], "accel_dps2"),
		},
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return caps, nil
}
