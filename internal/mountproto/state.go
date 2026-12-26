package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// StateResponse is a coherent 26-field snapshot of the whole mount (MOUNT v7). It
// is a single firmware observation: executed mechanical positions, the component
// indicators, the lifecycle tuple, the commanded/limited/executed velocities, the
// Fine/High selected policy and active configuration, and the RA PEC active flag
// and admitted PEC velocity. No astronomical coordinates, canonical steps or MRES
// are exposed.
type StateResponse struct {
	State                string
	RaDeg                float64
	DecDeg               float64
	TrackingMaintained   bool
	MoveAxisRaActive     bool
	MoveAxisDecActive    bool
	PulseGuideRaActive   bool
	PulseGuideDecActive  bool
	AtHome               bool
	PositionUncertain    bool
	Power                bool
	OperationID          uint32
	PositioningCompleted bool
	TerminationReason    string
	ConfigRev            uint32
	BootID               uint32
	RaVelocityDps        float64
	DecVelocityDps       float64
	SelectedPolicy       string
	ActiveConfig         string
	RaLimitedDps         float64
	DecLimitedDps        float64
	RaExecDps            float64
	DecExecDps           float64
	PecActive            bool
	PecVelocityDps       float64
}

// State asks the mount for a coherent snapshot.
func (c *Client) State() (*StateResponse, error) {
	_, out, err := c.request(context.Background(), CmdState, nil, nil, c.parseState)
	if err != nil {
		return nil, err
	}
	return out.(*StateResponse), nil
}

// parseState parses the STATE success fields into the typed response, rejecting
// malformed fields instead of substituting zeros.
func (c *Client) parseState(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	s := &StateResponse{
		State:                ps.Enum(f[0], stateNames, "state"),
		RaDeg:                ps.Float(f[1], "ra_deg"),
		DecDeg:               ps.Float(f[2], "dec_deg"),
		TrackingMaintained:   ps.Bool(f[3], "tracking_maintained"),
		MoveAxisRaActive:     ps.Bool(f[4], "move_axis_ra_active"),
		MoveAxisDecActive:    ps.Bool(f[5], "move_axis_dec_active"),
		PulseGuideRaActive:   ps.Bool(f[6], "pulse_guide_ra_active"),
		PulseGuideDecActive:  ps.Bool(f[7], "pulse_guide_dec_active"),
		AtHome:               ps.Bool(f[8], "at_home"),
		PositionUncertain:    ps.Bool(f[9], "position_uncertain"),
		Power:                ps.Bool(f[10], "power"),
		OperationID:          ps.U32(f[11], "operation_id"),
		PositioningCompleted: ps.Bool(f[12], "positioning_completed"),
		TerminationReason:    ps.Enum(f[13], terminationNames, "termination_reason"),
		ConfigRev:            ps.U32(f[14], "config_rev"),
		BootID:               ps.U32(f[15], "boot_id"),
		RaVelocityDps:        ps.Float(f[16], "ra_velocity_dps"),
		DecVelocityDps:       ps.Float(f[17], "dec_velocity_dps"),
		SelectedPolicy:       ps.Enum(f[18], policyNames, "selected_policy"),
		ActiveConfig:         ps.Enum(f[19], activeConfigNames, "active_config"),
		RaLimitedDps:         ps.Float(f[20], "ra_limited_dps"),
		DecLimitedDps:        ps.Float(f[21], "dec_limited_dps"),
		RaExecDps:            ps.Float(f[22], "ra_exec_dps"),
		DecExecDps:           ps.Float(f[23], "dec_exec_dps"),
		PecActive:            ps.Bool(f[24], "pec_active"),
		PecVelocityDps:       ps.Float(f[25], "pec_velocity_dps"),
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return s, nil
}
