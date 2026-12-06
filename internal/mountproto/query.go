package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// DestinationSideOfPierResponse carries the firmware's prediction.
type DestinationSideOfPierResponse struct {
	Side string
}

// DestinationSideOfPier asks the firmware to predict, without moving, which
// pier side a goto to (RA hours, DEC degrees) would select now. The firmware is
// the single source of truth; no astronomy is computed here.
func (c *Client) DestinationSideOfPier(ra, dec float64) (*DestinationSideOfPierResponse, error) {
	raS, err := f64(ra)
	if err != nil {
		return nil, err
	}
	decS, err := f64(dec)
	if err != nil {
		return nil, err
	}
	_, out, err := c.request(context.Background(), CmdQuerySide, []string{raS, decS}, nil, func(resp *proto.CSVResponse) (any, error) {
		var ps parseState
		// QUERY_SIDE success only ever reports east or west, never "unknown"
		// (E199).
		side := ps.Enum(resp.Fields[0], querySideNames, "pier_side")
		if ps.Err() != nil {
			return nil, ps.Err()
		}
		return &DestinationSideOfPierResponse{Side: side}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(*DestinationSideOfPierResponse), nil
}
