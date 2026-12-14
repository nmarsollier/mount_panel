package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/database"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// ConfigResponse is the operational limits with the config revision (MOUNT v6).
// Site, UTC and guide-rate configuration are gateway-owned and absent from the wire.
type ConfigResponse struct {
	ConfigRev uint32
	RaMin     float64
	RaMax     float64
	DecMin    float64
	DecMax    float64
}

// ConfigGet reads the operational limits.
func (c *Client) ConfigGet() (*ConfigResponse, error) {
	_, out, err := c.request(context.Background(), CmdConfigGet, nil, nil, c.parseConfig)
	if err != nil {
		return nil, err
	}
	return out.(*ConfigResponse), nil
}

func (c *Client) parseConfig(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields
	var ps parseState
	out := &ConfigResponse{
		ConfigRev: ps.U32(f[0], "config_rev"),
		RaMin:     ps.Float(f[1], "ra_min"),
		RaMax:     ps.Float(f[2], "ra_max"),
		DecMin:    ps.Float(f[3], "dec_min"),
		DecMax:    ps.Float(f[4], "dec_max"),
	}
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return out, nil
}

// ConfigLimits writes the complete four-limit candidate atomically and returns the
// bumped config revision. The firmware validates the candidate (finite, min < max,
// within hard bounds) and refuses unless REST; the client only validates grammar and
// non-finite here, never duplicating the firmware's dynamic admission.
func (c *Client) ConfigLimits(raMin, raMax, decMin, decMax float64) (uint32, error) {
	fields, err := f64s(raMin, raMax, decMin, decMax)
	if err != nil {
		return 0, err
	}
	payload := &database.MountCommand{RaMin: &raMin, RaMax: &raMax, DecMin: &decMin, DecMax: &decMax}
	_, out, err := c.request(context.Background(), CmdConfigLimits, fields, payload, func(resp *proto.CSVResponse) (any, error) {
		var ps parseState
		rev := ps.U32(resp.Fields[0], "config_rev")
		if ps.Err() != nil {
			return nil, ps.Err()
		}
		return rev, nil
	})
	if err != nil {
		return 0, err
	}
	return out.(uint32), nil
}

// SelectConfig sets the continuous-motion startup policy (0 Fine, 1 High). It
// changes only the selected policy; it never reconfigures an active session
// (configuration immutability is a firmware responsibility). A policy outside
// 0..1 is a local argument validation, classified INVALID_REQUEST.
func (c *Client) SelectConfig(policy uint8) error {
	if policy > 1 {
		return invalidRequest("invalid policy %d", policy)
	}
	pS, err := u8s(policy)
	if err != nil {
		return err
	}
	payload := &database.MountCommand{Policy: uint32Ptr(uint32(policy))}
	_, _, err = c.request(context.Background(), CmdSelectConfig, []string{pS}, payload, nil)
	return err
}
