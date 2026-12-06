package fanproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// CapabilitiesResponse is the fan identity (from the handshake) plus the
// fan-specific capabilities (from the CAPABILITIES command).
type CapabilitiesResponse struct {
	Proto           int
	DeviceType      uint8
	DeviceID        string
	Name            string
	FirmwareVersion string
	BootID          uint32
	SpeedMin        uint32
	SpeedMax        uint32
	RpmMin          uint32
	RpmMax          uint32
	Flags           CapFlags
}

// CapFlags decodes the capability bitfield (LSB first: rpm, mirror_sensor,
// reset, bootloader).
type CapFlags struct {
	Rpm          bool
	MirrorSensor bool
	Reset        bool
	Bootloader   bool
}

// Capabilities asks the fan for its static capabilities, caches them for the
// session (guarded, immutable within the session), and returns an independent
// copy so a caller cannot mutate the cached snapshot (FAN03-B).
func (c *Client) Capabilities() (*CapabilitiesResponse, error) {
	_, out, err := c.request(context.Background(), CmdCapabilities, nil, c.parseCapabilities)
	if err != nil {
		return nil, err
	}
	caps := out.(*CapabilitiesResponse)
	c.capsMu.Lock()
	c.caps = caps
	c.capsMu.Unlock()
	cp := *caps
	return &cp, nil
}

// parseCapabilities parses the CAPABILITIES success fields into the typed
// response, rejecting malformed fields instead of substituting zeros.
func (c *Client) parseCapabilities(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	ident := c.Identity()
	flags := ps.U32(f[5], "flags")

	caps := &CapabilitiesResponse{
		Proto:           ident.Proto,
		DeviceType:      ident.DeviceType,
		DeviceID:        ident.DeviceID,
		Name:            ps.Text(f[0], maxName, "name"),
		FirmwareVersion: ident.FirmwareVersion,
		BootID:          ident.BootID,
		SpeedMin:        ps.U32(f[1], "speed_min"),
		SpeedMax:        ps.U32(f[2], "speed_max"),
		RpmMin:          ps.U32(f[3], "rpm_min"),
		RpmMax:          ps.U32(f[4], "rpm_max"),
		Flags: CapFlags{
			Rpm:          flags&(1<<0) != 0,
			MirrorSensor: flags&(1<<1) != 0,
			Reset:        flags&(1<<2) != 0,
			Bootloader:   flags&(1<<3) != 0,
		},
	}
	// Inconsistent declared ranges are rejected before they are published (FAN03).
	// Unknown capability flag bits are forward-compatible and left uninterpreted.
	if ps.Err() == nil {
		if caps.SpeedMin > caps.SpeedMax {
			ps.Fail("speed_min %d > speed_max %d", caps.SpeedMin, caps.SpeedMax)
		}
		if caps.RpmMin > caps.RpmMax {
			ps.Fail("rpm_min %d > rpm_max %d", caps.RpmMin, caps.RpmMax)
		}
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return caps, nil
}
