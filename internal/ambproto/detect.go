package ambproto

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

var errNoAmb = errors.New("no amb found on any serial port")

// Detect probes the serial ports and returns a client connected to the amb.
func Detect() (*Client, error) {
	return proto.Detect("AmbDetect", errNoAmb, func(base *proto.CSVClient) (*Client, error) {
		c := &Client{CSVClient: base}
		if err := c.handshake(); err != nil {
			return nil, err
		}
		return c, nil
	})
}
