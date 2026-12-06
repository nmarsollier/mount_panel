package fanproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// StateResponse is a coherent snapshot of the fan: the mode, relay power,
// effective and configured speeds, RPM estimate, and the mirror-temperature
// reading with its validity flag (FAN spec §6.2). MirrorC is the placeholder
// 0.00 when MirrorValid is false — the validity flag is authoritative, never the
// value.
type StateResponse struct {
	BootID        uint32
	Mode          string // off / auto / manual
	Power         bool   // relay on (mode != OFF)
	Speed         uint32 // effective user speed 0..100
	ManualSpeed   uint32 // configured manual speed 1..100
	RPM           uint32 // theoretical estimate; 0 = off
	MirrorValid   bool
	MirrorC       float64 // valid only when MirrorValid
	SensorPresent bool    // DS18B20 currently detected
	ResetReason   string
	ConfigRev     uint32
	UptimeMs      uint64
}

// State asks the fan for a coherent snapshot.
func (c *Client) State() (*StateResponse, error) {
	_, out, err := c.request(context.Background(), CmdState, nil, c.parseState)
	if err != nil {
		return nil, err
	}
	return out.(*StateResponse), nil
}

// parseState parses the STATE success fields into the typed response, rejecting
// malformed fields and inconsistent snapshots (FAN02, FAN03).
func (c *Client) parseState(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState

	// Read the session capabilities (if acquired) so the speed/manual-speed
	// bounds use the firmware-declared limits, not hardcoded defaults (FAN03-B).
	c.capsMu.Lock()
	caps := c.caps
	c.capsMu.Unlock()
	speedMax := uint32(100)
	manualMin, manualMax := uint32(1), uint32(100)
	if caps != nil {
		speedMax = caps.SpeedMax
		manualMin, manualMax = caps.SpeedMin, caps.SpeedMax
	}

	s := &StateResponse{
		BootID:        ps.U32(f[0], "boot_id"),
		Mode:          ps.mode(f[1]),
		Power:         ps.Bool(f[2], "power"),
		Speed:         ps.RangeU32(f[3], 0, speedMax, "speed"),
		ManualSpeed:   ps.RangeU32(f[4], manualMin, manualMax, "manual_speed"),
		RPM:           ps.U32(f[5], "rpm"),
		MirrorValid:   ps.Bool(f[6], "mirror_valid"),
		MirrorC:       ps.temperature(f[7]),
		SensorPresent: ps.Bool(f[8], "sensor_present"),
		ResetReason:   ps.resetReason(f[9]),
		ConfigRev:     ps.U32(f[10], "config_rev"),
		UptimeMs:      ps.U64(f[11], "uptime_ms"),
	}

	// Semantic invariants from FAN spec §6.2/§6.2.1. The running-RPM bound is
	// capability-derived (FAN03); the rest are explicit wire-domain constraints.
	if ps.Err() == nil {
		off := s.Mode == "off"
		if s.Power == off {
			ps.Fail("mode/relay consistency: mode=%q power=%v", s.Mode, s.Power)
		}
		switch s.Mode {
		case "off":
			if s.Speed != 0 {
				ps.Fail("OFF speed %d != 0", s.Speed)
			}
			if s.RPM != 0 {
				ps.Fail("OFF rpm %d != 0", s.RPM)
			}
		case "auto":
			if s.Speed != 100 && s.Speed != 1 {
				ps.Fail("AUTO speed %d not in {1,100}", s.Speed)
			}
			if caps != nil && (s.RPM < caps.RpmMin || s.RPM > caps.RpmMax) {
				ps.Fail("running rpm %d outside [%d,%d]", s.RPM, caps.RpmMin, caps.RpmMax)
			}
		case "manual":
			if s.Speed != s.ManualSpeed {
				ps.Fail("MANUAL speed %d != manual_speed %d", s.Speed, s.ManualSpeed)
			}
			if caps != nil && (s.RPM < caps.RpmMin || s.RPM > caps.RpmMax) {
				ps.Fail("running rpm %d outside [%d,%d]", s.RPM, caps.RpmMin, caps.RpmMax)
			}
		}
		if s.MirrorValid {
			if !s.SensorPresent {
				ps.Fail("mirror_valid without sensor_present")
			}
		} else if s.MirrorC != 0 {
			ps.Fail("mirror_valid=0 with mirror_c %v (want 0.00 padding)", s.MirrorC)
		}
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return s, nil
}
