package eafproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// CapabilitiesResponse is the focuser identity (from the handshake) plus the
// focuser-specific capabilities (from the CAPABILITIES command): the mechanical
// scale and the firmware-authoritative movement limits.
type CapabilitiesResponse struct {
	Proto             int
	DeviceType        uint8
	DeviceID          string
	Name              string
	FirmwareVersion   string
	BootID            uint32
	Flags             CapFlags
	Microsteps        uint32
	MaxSpeedHz        uint32
	ReferencePosition int64
	MaxTravelSteps    uint32
	MinCounter        int64
	MaxCounter        int64
}

// CapFlags decodes the capability bitfield (LSB first: relative_move,
// signed_counter, stop, enable, local_buttons, tmc_uart, encoder, home_sensor,
// temp_comp, temperature_sensor). Unknown bits are forward-compatible and left
// uninterpreted.
type CapFlags struct {
	RelativeMove      bool
	SignedCounter     bool
	Stop              bool
	Enable            bool
	LocalButtons      bool
	TMCUART           bool
	Encoder           bool
	HomeSensor        bool
	TempComp          bool
	TemperatureSensor bool
}

// Capabilities asks the focuser for its static capabilities, caches them for the
// session (guarded, immutable within the session), and returns an independent
// copy so a caller cannot mutate the cached snapshot.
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
// response, rejecting malformed fields instead of substituting zeros. The only
// normative relationship enforced is min_counter <= max_counter (the firmware
// reports the travel range as reference_position ∓ max_travel_steps); the values
// themselves are authoritative and not hardcoded.
func (c *Client) parseCapabilities(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	ident := c.Identity()
	flags := ps.U32(f[1], "flags")

	caps := &CapabilitiesResponse{
		Proto:             ident.Proto,
		DeviceType:        ident.DeviceType,
		DeviceID:          ident.DeviceID,
		Name:              ps.Text(f[0], maxName, "name"),
		FirmwareVersion:   ident.FirmwareVersion,
		BootID:            ident.BootID,
		Microsteps:        ps.U32(f[2], "microsteps"),
		MaxSpeedHz:        ps.U32(f[3], "max_speed_hz"),
		ReferencePosition: ps.I64(f[4], "reference_position"),
		MaxTravelSteps:    ps.U32(f[5], "max_travel_steps"),
		MinCounter:        ps.I64(f[6], "min_counter"),
		MaxCounter:        ps.I64(f[7], "max_counter"),
		Flags: CapFlags{
			RelativeMove:      flags&(1<<0) != 0,
			SignedCounter:     flags&(1<<1) != 0,
			Stop:              flags&(1<<2) != 0,
			Enable:            flags&(1<<3) != 0,
			LocalButtons:      flags&(1<<4) != 0,
			TMCUART:           flags&(1<<5) != 0,
			Encoder:           flags&(1<<6) != 0,
			HomeSensor:        flags&(1<<7) != 0,
			TempComp:          flags&(1<<8) != 0,
			TemperatureSensor: flags&(1<<9) != 0,
		},
	}
	// An inconsistent declared range is rejected before it is published. Unknown
	// capability flag bits are forward-compatible and left uninterpreted.
	//
	// The only guaranteed normative relationship is min_counter <= max_counter
	// (the firmware reports the travel range as reference_position ∓
	// max_travel_steps, so the minimum cannot exceed the maximum). The spec
	// declares all four limit fields authoritative and "reported directly (no
	// derivation)", so the gateway deliberately does not re-derive or validate
	// reference_position/max_travel_steps against min_counter/max_counter, and
	// does not hardcode the example values (EAF-G05-B).
	if ps.Err() == nil && caps.MinCounter > caps.MaxCounter {
		ps.Fail("min_counter %d > max_counter %d", caps.MinCounter, caps.MaxCounter)
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return caps, nil
}
