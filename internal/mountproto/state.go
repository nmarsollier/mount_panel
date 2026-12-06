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
		State:             ps.enum(f[0], stateNames, "state"),
		Tracking:          ps.enum(f[1], trackingNames, "tracking"),
		BootID:            ps.u32(f[2]),
		RaSteps:           ps.i64(f[3]),
		DecSteps:          ps.i64(f[4]),
		RaAxisDeg:         ps.f(f[5]),
		DecAxisDeg:        ps.f(f[6]),
		Ra:                ps.rangeHalfOpen(f[7], 0, 24, "ra"),
		Dec:               ps.rangeF(f[8], -90, 90, "dec"),
		Lst:               ps.rangeHalfOpen(f[9], 0, 24, "lst"),
		PierSide:          ps.enum(f[10], pierNames, "pier_side"),
		RaSpeedDps:        ps.f(f[11]),
		DecSpeedDps:       ps.f(f[12]),
		Microsteps:        ps.microsteps(f[13]),
		Guiding:           ps.b(f[14]),
		GuideTruncated:    ps.b(f[15]),
		AtHome:            ps.b(f[16]),
		AtPark:            ps.b(f[17]),
		PositionUncertain: ps.b(f[18]),
		Power:             ps.b(f[19]),
		TimeValid:         ps.b(f[20]),
		Limits: LimitsDeg{
			RaMin:  ps.f(f[21]),
			RaMax:  ps.f(f[22]),
			DecMin: ps.f(f[23]),
			DecMax: ps.f(f[24]),
		},
		ConfigRev: ps.u32(f[25]),
		UptimeMs:  ps.u64(f[26]),
	}
	if ps.err != nil {
		return nil, ps.err
	}
	return s, nil
}
