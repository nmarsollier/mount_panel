package fanproto

import "context"

// Reset reboots the fan (deferred ~200 ms). Never auto-retry after an ambiguous
// outcome (FAN spec §6.8).
func (c *Client) Reset() error {
	_, _, err := c.request(context.Background(), CmdReset, nil, nil)
	return err
}

// Bootloader reboots the fan into ROM download mode for button-less flashing
// (deferred). Never auto-retry after an ambiguous outcome (FAN spec §6.7).
func (c *Client) Bootloader() error {
	_, _, err := c.request(context.Background(), CmdBootloader, nil, nil)
	return err
}
