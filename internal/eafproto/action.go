package eafproto

import (
	"context"
	"strconv"
)

// Stop stops all motion and settles the focuser to READY (or stays DISABLED).
// A stop on an idle axis is a no-op success. Never auto-retry after an ambiguous
// outcome (EAF spec §5.4, §10).
func (c *Client) Stop() error {
	_, _, err := c.request(context.Background(), CmdStop, nil, nil)
	return err
}

// Reset reboots the focuser (deferred ~200 ms). Never auto-retry after an
// ambiguous outcome (EAF spec §5.6).
func (c *Client) Reset() error {
	_, _, err := c.request(context.Background(), CmdReset, nil, nil)
	return err
}

// Move sends a relative move of deltaSteps, guarded by expectedCounter: the
// firmware rejects the move with COUNTER_CHANGED if the counter no longer
// matches (a local button moved the motor meanwhile). Both arguments are exact
// int64; the firmware enforces |delta| ≤ 4294967295. The success response
// carries no position — it acknowledges admission only.
func (c *Client) Move(deltaSteps, expectedCounter int64) error {
	_, _, err := c.request(context.Background(), CmdMove,
		[]string{strconv.FormatInt(deltaSteps, 10), strconv.FormatInt(expectedCounter, 10)}, nil)
	return err
}

// Enable enables or disables the focuser driver (TMC2209 EN pin). Disabling
// releases torque (no hold) and rejects motion until re-enabled. A result of 0
// means the intent was accepted, not that the driver is physically enabled.
func (c *Client) Enable(enabled bool) error {
	arg := "0"
	if enabled {
		arg = "1"
	}
	_, _, err := c.request(context.Background(), CmdEnable, []string{arg}, nil)
	return err
}

// Bootloader reboots the focuser into ROM download mode for button-less flashing
// (deferred). Never auto-retry after an ambiguous outcome (EAF spec §5.7).
func (c *Client) Bootloader() error {
	_, _, err := c.request(context.Background(), CmdBootloader, nil, nil)
	return err
}
