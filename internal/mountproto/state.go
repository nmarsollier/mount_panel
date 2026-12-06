package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// StateResponse is a coherent snapshot of the whole mount, as reported by the
// firmware in a single read.
type StateResponse struct {
	State             string
	Tracking          string
	BootID            uint32
	RaSteps           int64
	DecSteps          int64
	RaAxisDeg         float64
	DecAxisDeg        float64
	Ra                float64
	Dec               float64
	Lst               float64
	PierSide          string
	RaSpeedDps        float64
	DecSpeedDps       float64
	Microsteps        uint32
	Guiding           bool
	GuideTruncated    bool
	AtHome            bool
	AtPark            bool
	PositionUncertain bool
	Power             bool
	TimeValid         bool
	Limits            LimitsDeg
	ConfigRev         uint32
	UptimeMs          uint64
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
		State:             ps.Enum(f[0], stateNames, "state"),
		Tracking:          ps.Enum(f[1], trackingNames, "tracking"),
		BootID:            ps.U32(f[2], "boot_id"),
		RaSteps:           ps.I64(f[3], "ra_steps"),
		DecSteps:          ps.I64(f[4], "dec_steps"),
		RaAxisDeg:         ps.Float(f[5], "ra_axis_deg"),
		DecAxisDeg:        ps.Float(f[6], "dec_axis_deg"),
		Ra:                ps.rangeHalfOpen(f[7], 0, 24, "ra"),
		Dec:               ps.rangeF(f[8], -90, 90, "dec"),
		Lst:               ps.rangeHalfOpen(f[9], 0, 24, "lst"),
		PierSide:          ps.Enum(f[10], pierNames, "pier_side"),
		RaSpeedDps:        ps.Float(f[11], "ra_speed_dps"),
		DecSpeedDps:       ps.Float(f[12], "dec_speed_dps"),
		Microsteps:        ps.microsteps(f[13]),
		Guiding:           ps.Bool(f[14], "guiding"),
		GuideTruncated:    ps.Bool(f[15], "guide_truncated"),
		AtHome:            ps.Bool(f[16], "at_home"),
		AtPark:            ps.Bool(f[17], "at_park"),
		PositionUncertain: ps.Bool(f[18], "position_uncertain"),
		Power:             ps.Bool(f[19], "power"),
		TimeValid:         ps.Bool(f[20], "time_valid"),
		Limits: LimitsDeg{
			RaMin:  ps.Float(f[21], "ra_min"),
			RaMax:  ps.Float(f[22], "ra_max"),
			DecMin: ps.Float(f[23], "dec_min"),
			DecMax: ps.Float(f[24], "dec_max"),
		},
		ConfigRev: ps.U32(f[25], "config_rev"),
		UptimeMs:  ps.U64(f[26], "uptime_ms"),
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return s, nil
}
