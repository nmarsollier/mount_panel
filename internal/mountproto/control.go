package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/events"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// TrackingStart establishes a maintained tracking session with the given signed
// base velocities and the dimensioning max_expected_velocity_dps. The firmware
// validates the complete candidate before any side effect.
func (c *Client) TrackingStart(raVelocityDps, decVelocityDps, maxExpectedDps float64) error {
	fields, err := f64s(raVelocityDps, decVelocityDps, maxExpectedDps)
	if err != nil {
		return err
	}
	payload := &events.MountCommand{
		RaVelocityDps:  &raVelocityDps,
		DecVelocityDps: &decVelocityDps,
		MaxExpectedDps: &maxExpectedDps,
	}
	_, _, err = c.request(context.Background(), CmdTrackingStart, fields, payload, nil)
	return err
}

// TrackingUpdate hot-updates the base velocities of the active tracking session.
// Refused by the firmware unless TRACKING (INVALID_STATE).
func (c *Client) TrackingUpdate(raVelocityDps, decVelocityDps float64) error {
	fields, err := f64s(raVelocityDps, decVelocityDps)
	if err != nil {
		return err
	}
	payload := &events.MountCommand{RaVelocityDps: &raVelocityDps, DecVelocityDps: &decVelocityDps}
	_, _, err = c.request(context.Background(), CmdTrackingUpdate, fields, payload, nil)
	return err
}

// TrackingStop closes the active tracking session. Refused by the firmware unless
// TRACKING (INVALID_STATE).
func (c *Client) TrackingStop() error {
	_, _, err := c.request(context.Background(), CmdTrackingStop, nil, nil, nil)
	return err
}

// MoveAxis moves one axis continuously at the given signed velocity (deg/s). A
// nonzero velocity creates/replaces the manual correction and its renewable
// authorization; zero cancels and invalidates it. The returned id is the
// originating transaction id, which the firmware reuses as the authorization id
// (D30): pass it to MoveAxisRenew to renew the authorization.
func (c *Client) MoveAxis(axis uint8, velocityDps float64) (authID uint32, err error) {
	if axis > 1 {
		return 0, invalidRequest("invalid axis %d", axis)
	}
	axS, err := u8s(axis)
	if err != nil {
		return 0, err
	}
	vS, err := f64(velocityDps)
	if err != nil {
		return 0, err
	}
	payload := &events.MountCommand{Axis: uint32Ptr(uint32(axis)), VelocityDps: &velocityDps}
	resp, _, err := c.request(context.Background(), CmdMoveAxis, []string{axS, vS}, payload, nil)
	if err != nil {
		return 0, err
	}
	return resp.ID, nil
}

// MoveAxisRenew renews both per-axis MoveAxis authorizations in one wire request.
// Each outcome is 0 (renewed, or id 0 = no renewal) or 13 (INVALID_AUTHORIZATION).
// A command-level error (e.g. INTERNAL) is returned as err; the per-axis outcomes
// are only meaningful when err is nil. An expired/cancelled/superseded
// authorization is never recreated here — only a fresh MoveAxis establishes one.
func (c *Client) MoveAxisRenew(raAuthID, decAuthID uint32) (raOutcome, decOutcome uint8, err error) {
	raS, err := u32s(raAuthID)
	if err != nil {
		return 0, 0, err
	}
	decS, err := u32s(decAuthID)
	if err != nil {
		return 0, 0, err
	}
	payload := &events.MountCommand{RaAuthID: uint32Ptr(raAuthID), DecAuthID: uint32Ptr(decAuthID)}
	_, out, err := c.request(context.Background(), CmdMoveAxisRenew, []string{raS, decS}, payload, func(resp *proto.CSVResponse) (any, error) {
		var ps parseState
		ra := ps.U8(resp.Fields[0], "ra_outcome")
		dec := ps.U8(resp.Fields[1], "dec_outcome")
		if ps.Err() == nil {
			if ra != 0 && ra != ResultInvalidAuthorization {
				ps.Fail("ra_outcome %d not 0 or 13", ra)
			}
			if dec != 0 && dec != ResultInvalidAuthorization {
				ps.Fail("dec_outcome %d not 0 or 13", dec)
			}
		}
		if ps.Err() != nil {
			return nil, ps.Err()
		}
		return [2]uint8{ra, dec}, nil
	})
	if err != nil {
		return 0, 0, err
	}
	oc := out.([2]uint8)
	return oc[0], oc[1], nil
}
