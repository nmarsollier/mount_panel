package mountproto

import (
	"context"
	"errors"
	"time"

	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/tools/logx"
)

// handshakeTimeout is how long a candidate port gets to answer the CSV
// handshake during detection. A JSON accessory does not answer a CSV handshake,
// so a timeout here cleanly excludes it.
const handshakeTimeout = 1500 * time.Millisecond

var errNoMount = errors.New("no mount found on any serial port")

// Detect probes the serial ports and returns a client connected to the mount.
// Each candidate is claimed atomically before it is probed, so a random serial
// device is never mistaken for the mount and the accessory detector is never
// blocked by this one.
func Detect() (*Client, error) {
	proto.DetectMu.Lock()
	defer proto.DetectMu.Unlock()

	ports, err := proto.CandidatePorts()
	if err != nil {
		return nil, err
	}

	for _, name := range ports {
		if !proto.ClaimPort(name) {
			logx.Info(detectCtx(), "skip "+name+" (owned by another device)")
			continue
		}

		p, err := proto.OpenPort(name)
		if err != nil {
			proto.ReleasePort(name)
			continue
		}

		base := proto.NewCSVClient(p, name, handshakeTimeout)
		c := &Client{CSVClient: base}
		if err := c.handshake(); err == nil {
			base.SetTimeout(proto.DefaultTimeout)
			return c, nil
		} else {
			logx.Info(detectCtx(), "probe "+name+": "+err.Error())
		}
		base.Close()
	}
	return nil, errNoMount
}

func detectCtx() context.Context {
	return logx.CtxWithFields(context.Background(),
		logx.NewFields().Add(logx.CONTROLLER, "MountDetect"))
}
