package mountproto

import "context"

// ActionRequest is an operation with a beginning and an end. The response is
// accepted/rejected immediately; the outcome is later read from state.
type ActionRequest struct {
	Action     string
	Scope      string
	Ra         *float64
	Dec        *float64
	Speed      *int
	Direction  string
	DurationMs *uint32
	Axis       string
	Degrees    *float64
	Param      string
}

// Action sends an operation and returns an error if the mount rejects it or the
// request is not well formed. Mandatory arguments are required; only documented
// defaults are applied (E204).
func (c *Client) Action(req ActionRequest) error {
	switch req.Action {
	case "stop":
		scope := req.Scope
		if scope == "" {
			return &Error{Code: ResultInvalidRequest, Name: "stop requires scope"}
		}
		code, ok := scopeCodes[scope]
		if !ok {
			return &Error{Code: ResultInvalidRequest, Name: "invalid stop scope " + scope}
		}
		s, err := u8s(code)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdStop, []string{s}, req, nil)
		return err

	case "goto":
		if req.Ra == nil || req.Dec == nil {
			return &Error{Code: ResultInvalidRequest, Name: "goto requires ra and dec"}
		}
		if req.Speed == nil {
			return &Error{Code: ResultInvalidRequest, Name: "goto requires speed"}
		}
		ra, err := f64(*req.Ra)
		if err != nil {
			return err
		}
		dec, err := f64(*req.Dec)
		if err != nil {
			return err
		}
		sp, err := i32s(*req.Speed)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdGoto, []string{ra, dec, sp, "0"}, req, nil) // side auto
		return err

	case "guide":
		direction, ok := directionCodes[req.Direction]
		if !ok {
			return &Error{Code: ResultInvalidRequest, Name: "invalid guide direction " + req.Direction}
		}
		if req.DurationMs == nil {
			return &Error{Code: ResultInvalidRequest, Name: "guide requires duration_ms"}
		}
		dir, err := u8s(direction)
		if err != nil {
			return err
		}
		dur, err := u32s(*req.DurationMs)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdGuide, []string{dir, dur}, req, nil)
		return err

	case "home":
		_, _, err := c.request(context.Background(), CmdHome, nil, req, nil)
		return err

	case "park":
		_, _, err := c.request(context.Background(), CmdPark, nil, req, nil)
		return err

	case "unpark":
		_, _, err := c.request(context.Background(), CmdUnpark, nil, req, nil)
		return err

	case "sync":
		if req.Ra == nil || req.Dec == nil {
			return &Error{Code: ResultInvalidRequest, Name: "sync requires ra and dec"}
		}
		ra, err := f64(*req.Ra)
		if err != nil {
			return err
		}
		dec, err := f64(*req.Dec)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdSync, []string{ra, dec}, req, nil)
		return err

	case "reset":
		_, _, err := c.request(context.Background(), CmdReset, nil, req, nil)
		return err

	case "move":
		axis, ok := axisCodes[req.Axis]
		if !ok {
			return &Error{Code: ResultInvalidRequest, Name: "invalid axis " + req.Axis}
		}
		if req.Degrees == nil {
			return &Error{Code: ResultInvalidRequest, Name: "move requires degrees"}
		}
		if req.Speed == nil {
			return &Error{Code: ResultInvalidRequest, Name: "move requires speed"}
		}
		ax, err := u8s(axis)
		if err != nil {
			return err
		}
		deg, err := f64(*req.Degrees)
		if err != nil {
			return err
		}
		sp, err := i32s(*req.Speed)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdMove, []string{ax, deg, sp}, req, nil)
		return err

	case "limits":
		param, ok := limitParamCodes[req.Param]
		if !ok {
			return &Error{Code: ResultInvalidRequest, Name: "invalid limits param " + req.Param}
		}
		p, err := u8s(param)
		if err != nil {
			return err
		}
		_, _, err = c.request(context.Background(), CmdLimits, []string{p}, req, nil)
		return err

	default:
		return &Error{Code: ResultInvalidRequest, Name: "unknown action " + req.Action}
	}
}
