package mountproto

import (
	"context"
	"strconv"

	"github.com/nmarsollier/mount_panel/internal/events"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// TrackingStart establishes a maintained tracking session with the given signed
// base velocities and the dimensioning max_expected_velocity_dps. The firmware
// validates the complete candidate before any side effect.
func (c *Client) TrackingStart(raVelocityDps, decVelocityDps, maxExpectedDps float64, hooks ...RequestHooks) error {
	fields, err := f64s(raVelocityDps, decVelocityDps, maxExpectedDps)
	if err != nil {
		return err
	}
	payload := &events.MountCommand{
		RaVelocityDps:  &raVelocityDps,
		DecVelocityDps: &decVelocityDps,
		MaxExpectedDps: &maxExpectedDps,
	}
	_, _, err = c.request(context.Background(), CmdTrackingStart, fields, payload, nil, hooks...)
	return err
}

// TrackingUpdate hot-updates the base velocities of the active tracking session.
// Refused by the firmware unless TRACKING (INVALID_STATE).
func (c *Client) TrackingUpdate(raVelocityDps, decVelocityDps float64, hooks ...RequestHooks) error {
	fields, err := f64s(raVelocityDps, decVelocityDps)
	if err != nil {
		return err
	}
	payload := &events.MountCommand{RaVelocityDps: &raVelocityDps, DecVelocityDps: &decVelocityDps}
	_, _, err = c.request(context.Background(), CmdTrackingUpdate, fields, payload, nil, hooks...)
	return err
}

// TrackingStop closes the active tracking session. Refused by the firmware unless
// TRACKING (INVALID_STATE).
func (c *Client) TrackingStop(hooks ...RequestHooks) error {
	_, _, err := c.request(context.Background(), CmdTrackingStop, nil, nil, nil, hooks...)
	return err
}

// MoveAxis moves one axis continuously at the given signed velocity (deg/s). A
// nonzero velocity creates/replaces the manual correction and its renewable
// authorization; zero cancels and invalidates it. The returned id is the
// originating transaction id, which the firmware reuses as the authorization id
// (D30): pass it to MoveAxisRenew to renew the authorization.
func (c *Client) MoveAxis(axis uint8, velocityDps float64, hooks ...RequestHooks) (authID uint32, err error) {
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
	resp, _, err := c.request(context.Background(), CmdMoveAxis, []string{axS, vS}, payload, nil, hooks...)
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
// RenewOutcomes parses and validates the two per-axis MOVE_AXIS_RENEW outcome
// fields, accepting only 0 (renewed) and 13 (INVALID_AUTHORIZATION). It is the
// single authoritative validation of these fields: both the command's typed
// interpretation (MoveAxisRenew) and the gateway's authorization publication use
// it, so no parallel parser exists.
func RenewOutcomes(fields []string) (raOut, decOut uint8, ok bool) {
	if len(fields) != 2 {
		return 0, 0, false
	}
	ra, ok := renewOutcomeValue(fields[0])
	if !ok {
		return 0, 0, false
	}
	dec, ok := renewOutcomeValue(fields[1])
	if !ok {
		return 0, 0, false
	}
	return ra, dec, true
}

func renewOutcomeValue(s string) (uint8, bool) {
	v, err := strconv.ParseUint(s, 10, 8)
	if err != nil {
		return 0, false
	}
	o := uint8(v)
	if o != 0 && o != ResultInvalidAuthorization {
		return 0, false
	}
	return o, true
}

func (c *Client) MoveAxisRenew(raAuthID, decAuthID uint32, hooks ...RequestHooks) (raOutcome, decOutcome uint8, err error) {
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
		ra, dec, ok := RenewOutcomes(resp.Fields)
		if !ok {
			return nil, &ProtocolError{Msg: "invalid renewal outcome fields"}
		}
		return [2]uint8{ra, dec}, nil
	}, hooks...)
	if err != nil {
		return 0, 0, err
	}
	oc := out.([2]uint8)
	return oc[0], oc[1], nil
}
