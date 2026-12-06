package mountproto

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

var errNoMount = errors.New("no mount found on any serial port")

// Detect probes the serial ports and returns a client connected to the mount.
func Detect() (*Client, error) {
	return proto.Detect("MountDetect", errNoMount, func(base *proto.CSVClient) (*Client, error) {
		c := &Client{CSVClient: base}
		if err := c.handshake(); err != nil {
			return nil, err
		}
		return c, nil
	})
}
