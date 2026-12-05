package ambproto

import "context"

// Reset reboots the amb (deferred ~200 ms). Never auto-retry after an ambiguous
// outcome (AMB spec §5.6).
func (c *Client) Reset() error {
	_, _, err := c.request(context.Background(), CmdReset, nil, nil)
	return err
}

// Bootloader reboots the amb into ROM download mode for button-less flashing
// (deferred). Never auto-retry after an ambiguous outcome (AMB spec §5.7).
func (c *Client) Bootloader() error {
	_, _, err := c.request(context.Background(), CmdBootloader, nil, nil)
	return err
}
