package mountproto

import "context"

// ControlRequest sets the desired continuous motion. An omitted field keeps its
// current value; a manual rate of zero stops that axis.
type ControlRequest struct {
	Tracking     string
	ManualRaDps  *float64
	ManualDecDps *float64
}

// Control sends a continuous-motion request. Tracking and the manual rates are
// separate commands: MOVE_AXIS_BOTH is the single atomic both-axis update.
func (c *Client) Control(req ControlRequest) error {
	if req.Tracking != "" {
		mode, ok := trackingCodes[req.Tracking]
		if !ok {
			return &Error{Code: ResultInvalidRequest, Name: "invalid tracking mode " + req.Tracking}
		}
		m, err := u8s(mode)
		if err != nil {
			return err
		}
		if _, _, err := c.request(context.Background(), CmdTracking, []string{m}, req, nil); err != nil {
			return err
		}
	}

	hasRa := req.ManualRaDps != nil
	hasDec := req.ManualDecDps != nil
	switch {
	case hasRa && hasDec:
		ra, err := f64(*req.ManualRaDps)
		if err != nil {
			return err
		}
		dec, err := f64(*req.ManualDecDps)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdMoveAxisBoth, []string{ra, dec}, req, nil)
		return err
	case hasRa:
		ra, err := f64(*req.ManualRaDps)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdMoveAxis, []string{"0", ra}, req, nil)
		return err
	case hasDec:
		dec, err := f64(*req.ManualDecDps)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdMoveAxis, []string{"1", dec}, req, nil)
		return err
	}
	return nil
}
