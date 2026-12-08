package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/events"
)

// SlewTo starts an absolute finite slew to the mechanical axis destination
// (ra_axis_deg, dec_axis_deg). No speed parameter: the firmware uses max_slew_dps.
// Requires REST and a valid reference (POSITION_UNCERTAIN otherwise).
func (c *Client) SlewTo(raDeg, decDeg float64, hooks ...RequestHooks) error {
	fields, err := f64s(raDeg, decDeg)
	if err != nil {
		return err
	}
	payload := &events.MountCommand{RaDeg: &raDeg, DecDeg: &decDeg}
	_, _, err = c.request(context.Background(), CmdSlewTo, fields, payload, nil, hooks...)
	return err
}

// SlewAndTrack performs an absolute finite slew to the mechanical destination
// followed by maintained tracking at the given signed base velocities and
// dimensioning max_expected_velocity_dps.
func (c *Client) SlewAndTrack(raDeg, decDeg, raVelocityDps, decVelocityDps, maxExpectedDps float64, hooks ...RequestHooks) error {
	fields, err := f64s(raDeg, decDeg, raVelocityDps, decVelocityDps, maxExpectedDps)
	if err != nil {
		return err
	}
	payload := &events.MountCommand{
		RaDeg:          &raDeg,
		DecDeg:         &decDeg,
		RaVelocityDps:  &raVelocityDps,
		DecVelocityDps: &decVelocityDps,
		MaxExpectedDps: &maxExpectedDps,
	}
	_, _, err = c.request(context.Background(), CmdSlewAndTrack, fields, payload, nil, hooks...)
	return err
}

// PulseGuide executes a timed correction on one axis at a signed velocity (deg/s)
// for the given duration (ms). Requires TRACKING; duration outside 1..30000 is
// rejected by the firmware (OUT_OF_RANGE).
func (c *Client) PulseGuide(axis uint8, velocityDps float64, durationMs uint32, hooks ...RequestHooks) error {
	if axis > 1 {
		return invalidRequest("invalid axis %d", axis)
	}
	axS, err := u8s(axis)
	if err != nil {
		return err
	}
	vS, err := f64(velocityDps)
	if err != nil {
		return err
	}
	dS, err := u32s(durationMs)
	if err != nil {
		return err
	}
	payload := &events.MountCommand{Axis: uint32Ptr(uint32(axis)), VelocityDps: &velocityDps, DurationMs: &durationMs}
	_, _, err = c.request(context.Background(), CmdPulseGuide, []string{axS, vS, dS}, payload, nil, hooks...)
	return err
}

// Stop halts all motion. Available even during ERROR; it does not clear a latched
// fault.
func (c *Client) Stop(hooks ...RequestHooks) error {
	_, _, err := c.request(context.Background(), CmdStop, nil, nil, nil, hooks...)
	return err
}

// SetHome establishes the mechanical reference from the current position. Requires
// confirmed rest, no active fault and explicit user authorization (§C.6).
func (c *Client) SetHome() error {
	_, _, err := c.request(context.Background(), CmdSetHome, nil, nil, nil)
	return err
}

// Park moves the mount to the park position and marks it parked.
func (c *Client) Park(hooks ...RequestHooks) error {
	_, _, err := c.request(context.Background(), CmdPark, nil, nil, nil, hooks...)
	return err
}

// Unpark takes the mount out of the parked state (PARKED only).
func (c *Client) Unpark() error {
	_, _, err := c.request(context.Background(), CmdUnpark, nil, nil, nil)
	return err
}

// Reset reboots the firmware (~200 ms later).
func (c *Client) Reset() error {
	_, _, err := c.request(context.Background(), CmdReset, nil, nil, nil)
	return err
}
