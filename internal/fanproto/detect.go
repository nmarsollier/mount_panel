package fanproto

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

var errNoFan = errors.New("no fan found on any serial port")

// Detect probes the serial ports and returns a client connected to the fan.
// preferred, when non-empty, is tried first as the remembered port.
func Detect(preferred string) (*Client, error) {
	return proto.Detect("FAN", errNoFan, preferred, func(base *proto.CSVClient) (*Client, error) {
		c := &Client{CSVClient: base}
		if err := c.handshake(); err != nil {
			return nil, err
		}
		return c, nil
	})
}
