package fanproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// ConfigGet reads the persisted config_rev. The fan has no persistent
// configuration today, so this is reserved for change detection when config/set
// lands (FAN spec §6.3).
func (c *Client) ConfigGet() (uint32, error) {
	_, out, err := c.request(context.Background(), CmdConfigGet, nil, func(resp *proto.CSVResponse) (any, error) {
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
