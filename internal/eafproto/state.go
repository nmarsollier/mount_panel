package eafproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// StateResponse is a snapshot of the focuser (EAF spec §5.2). The fields are
// read under separate firmware locks, so no cross-field invariants are enforced:
// only each field's own grammar, range and enum membership are validated. The
// temperature is its own coherent snapshot (ds18b20_get_state): temp_valid is
// authoritative over temp_c (the placeholder 0.00 is emitted when temp_valid=0,
// so the value is never a measurement without the validity flag).
type StateResponse struct {
	BootID       uint32
	State        string  // ready / busy / disabled / error
	CounterSteps int64   // absolute STEP counter (exact)
	CounterValid bool    // position reference valid
	Enabled      bool    // enable intent (EN pin state)
	Power        bool    // external 12 V present
	DriverOK     bool    // TMC2209 initialised
	Fault        uint8   // FaultNone / FaultRecoverable / FaultLatched
	OpStatus     string  // idle / running / completed / cancelled / failed
	TempValid    bool    // a valid (CRC-checked) temperature is cached
	TempC        float64 // temperature in °C; 0.00 placeholder when TempValid=false
	SensorFault  bool    // sensor repeatedly failed (persistent fault)
}

// State asks the focuser for a snapshot.
func (c *Client) State() (*StateResponse, error) {
	_, out, err := c.request(context.Background(), CmdState, nil, c.parseState)
	if err != nil {
		return nil, err
	}
	return out.(*StateResponse), nil
}

// parseState parses the STATE success fields into the typed response, rejecting
// malformed fields and unknown enum values. No cross-field semantic checks are
// applied (the firmware documents that the fields are not acquired under one
// lock, so an apparently inconsistent combination may be a legitimate
// transitional snapshot).
func (c *Client) parseState(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState

	s := &StateResponse{
		BootID:       ps.U32(f[0], "boot_id"),
		State:        ps.state(f[1]),
		CounterSteps: ps.I64(f[2], "counter_steps"),
		CounterValid: ps.Bool(f[3], "counter_valid"),
		Enabled:      ps.Bool(f[4], "enabled"),
		Power:        ps.Bool(f[5], "power"),
		DriverOK:     ps.Bool(f[6], "driver_ok"),
		Fault:        ps.fault(f[7]),
		OpStatus:     ps.opStatus(f[8]),
		TempValid:    ps.Bool(f[9], "temp_valid"),
		TempC:        ps.tempC(f[10]),
		SensorFault:  ps.Bool(f[11], "sensor_fault"),
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return s, nil
}
