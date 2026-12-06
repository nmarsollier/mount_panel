package eafproto

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

var errNoEAF = errors.New("no eaf found on any serial port")

// Detect probes the serial ports and returns a client connected to the focuser.
func Detect() (*Client, error) {
	return proto.Detect("EAFDetect", errNoEAF, func(base *proto.CSVClient) (*Client, error) {
		c := &Client{CSVClient: base}
		if err := c.handshake(); err != nil {
			return nil, err
		}
		return c, nil
	})
}
