package fanproto

import (
	"context"
	"strconv"
)

// SetMode sets the fan mode: "off", "auto" or "manual" (FAN spec §6.4).
func (c *Client) SetMode(mode string) error {
	code, ok := modeCodes[mode]
	if !ok {
		return invalidRequest("invalid fan mode %q", mode)
	}
	_, _, err := c.request(context.Background(), CmdMode, []string{strconv.FormatUint(uint64(code), 10)}, nil)
	return err
}

// SetSpeed sets the manual fan speed (1..100), applied immediately in MANUAL and
// remembered otherwise (FAN spec §6.5). A value that cannot be represented by the
// wire u32 field is rejected locally as INVALID_REQUEST; the firmware rejects a
// well-formed out-of-range value with OUT_OF_RANGE (FAN07).
func (c *Client) SetSpeed(speed int) error {
	if speed < 0 || uint64(speed) > 0xFFFFFFFF {
		return invalidRequest("invalid fan speed %d", speed)
	}
	_, _, err := c.request(context.Background(), CmdSpeed, []string{strconv.Itoa(speed)}, nil)
	return err
}
