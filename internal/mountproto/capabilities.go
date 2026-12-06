package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// CapabilitiesResponse is the mount identity (from the handshake) plus the
// mount-specific capabilities (from the CAPABILITIES command).
type CapabilitiesResponse struct {
	Proto           int
	DeviceType      string
	DeviceID        string
	Name            string
	FirmwareVersion string
	BootID          uint32
	Capabilities    MountCaps
}

// MountCaps is the mount-specific part of the capabilities: geometry, mechanical
// scale, speed tables, slew ramp and limits.
type MountCaps struct {
	Geometry            string
	GearRatio           float64
	FullStepDeg         float64
	CanonicalMicrosteps uint32
	SlewSpeedsDps       []float64
	MoveAxisSpeedsDps   []float64
	MoveAxisMaxDps      float64
	Slew                SlewRamp
	MechanicalLimits    LimitsDeg
	DefaultLimits       LimitsDeg
	Caps                CapsFlags
}

// CapsFlags decodes the capability bitfield.
type CapsFlags struct {
	Guide        bool
	Home         bool
	Park         bool
	Unpark       bool
	MoveAxis     bool
	Slew         bool
	Tracking     bool
	Sync         bool
	MeridianFlip bool
}

// SlewRamp is the slew acceleration/deceleration envelope.
type SlewRamp struct {
	AccelDps2         float64
	DecelDps2         float64
	GentleDistanceDeg float64
}

// LimitsDeg is a per-axis envelope in degrees (mechanical or default).
type LimitsDeg struct {
	RaMin  float64
	RaMax  float64
	DecMin float64
	DecMax float64
}

// Capabilities asks the mount for its static capabilities.
func (c *Client) Capabilities() (*CapabilitiesResponse, error) {
	_, out, err := c.request(context.Background(), CmdCapabilities, nil, nil, c.parseCapabilities)
	if err != nil {
		return nil, err
	}
	return out.(*CapabilitiesResponse), nil
}

// parseCapabilities parses the CAPABILITIES success fields into the typed
// response, rejecting malformed fields instead of substituting zeros.
func (c *Client) parseCapabilities(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	ident := c.Identity()
	flags := ps.U32(f[26], "flags")
	name := ps.Text(f[0], maxName, "name")
	caps := &CapabilitiesResponse{
		Proto:           ident.Proto,
		DeviceType:      "mount",
		DeviceID:        ident.DeviceID,
		Name:            name,
		FirmwareVersion: ident.FirmwareVersion,
		BootID:          ident.BootID,
		Capabilities: MountCaps{
			Geometry:            ps.Enum(f[1], geometryNames, "geometry"),
			GearRatio:           ps.positive(f[2], "gear_ratio"),
			FullStepDeg:         ps.positive(f[3], "full_step_deg"),
			CanonicalMicrosteps: ps.RangeU32(f[4], 1, 0xFFFFFFFF, "canonical_microsteps"),
			SlewSpeedsDps:       ps.nonNegativeSlice(f[5:9], "slew_speed"),
			MoveAxisSpeedsDps:   ps.nonNegativeSlice(f[9:14], "move_axis_speed"),
			MoveAxisMaxDps:      ps.nonNegative(f[14], "move_max"),
			Slew: SlewRamp{
				AccelDps2:         ps.nonNegative(f[15], "accel_dps2"),
				DecelDps2:         ps.nonNegative(f[16], "decel_dps2"),
				GentleDistanceDeg: ps.nonNegative(f[17], "gentle_distance_deg"),
			},
			MechanicalLimits: LimitsDeg{
				RaMin:  ps.Float(f[18], "mech_ra_min"),
				RaMax:  ps.Float(f[19], "mech_ra_max"),
				DecMin: ps.Float(f[20], "mech_dec_min"),
				DecMax: ps.Float(f[21], "mech_dec_max"),
			},
			DefaultLimits: LimitsDeg{
				RaMin:  ps.Float(f[22], "default_ra_min"),
				RaMax:  ps.Float(f[23], "default_ra_max"),
				DecMin: ps.Float(f[24], "default_dec_min"),
				DecMax: ps.Float(f[25], "default_dec_max"),
			},
			Caps: CapsFlags{
				Guide:        flags&(1<<0) != 0,
				Home:         flags&(1<<1) != 0,
				Park:         flags&(1<<2) != 0,
				Unpark:       flags&(1<<3) != 0,
				MoveAxis:     flags&(1<<4) != 0,
				Slew:         flags&(1<<5) != 0,
				Tracking:     flags&(1<<6) != 0,
				Sync:         flags&(1<<7) != 0,
				MeridianFlip: flags&(1<<8) != 0,
			},
		},
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return caps, nil
}
