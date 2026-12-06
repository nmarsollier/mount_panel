package mount

import "github.com/nmarsollier/mount_panel/internal/mountproto"

// SetLimits fixes home or an axis limit from the current physical position, or
// clears the limits. The param is one of the wire limit-action parameters
// (set_home, set_ra_left, set_ra_right, set_dec_left, set_dec_right,
// clear_limits), validated by the mount protocol's limit parameter catalog.
func (m *Mount) SetLimits(param string) error {
	return m.action(mountproto.ActionRequest{Action: "limits", Param: param})
}
