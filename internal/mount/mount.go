package mount

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/tools/logx"
)

// errNotConnected is returned when an operation is requested but the serial
// link to the mount is down.
var errNotConnected = errors.New("mount not connected")

// Mount is the model of the telescope: it manages the serial connection and
// translates high-level operations into protocol calls. It does not cache the
// ESP state — every read fetches a fresh snapshot over the serial link.
type Mount struct {
	mu sync.RWMutex

	conn *mountproto.Client // nil = disconnected

	// App-owned transient state (reset on restart, not persisted).
	targetRa  float64
	targetDec float64

	selectedTrackingRate int // ASCOM DriveRates: 0 sidereal, 1 lunar, 2 solar
	connected            bool
	name                 string // mount identity name from the capabilities handshake
	meridianFlip         bool   // true = German equatorial (flips); false = fork
	motorsSwitch         bool   // true = firmware exposes the motors enable/disable switch

	// manualUTC is non-nil when the client set an explicit clock value. While
	// set, the periodic time sync is disabled so it is not silently overwritten.
	manualUTC *string

	serialPort string
	connecting bool

	// movement holds the rolling mount-movement window for the UI chart overlay
	// (history.go).
	movement []MovementSample
}

var (
	once sync.Once
	inst *Mount
)

// Get returns the singleton mount. It is non-nil after Init.
func Get() *Mount {
	return inst
}

// Init starts the mount model. It makes a single startup connection attempt and
// starts the time sync loop; it does not block. Further connection attempts are
// manual, from the UI, via Connect.
func Init(serialPort string) {
	once.Do(func() {
		inst = &Mount{serialPort: serialPort, selectedTrackingRate: 0, meridianFlip: true}
		go inst.timeSyncLoop()
		go inst.Connect()
	})
}

// Connect makes a single attempt to open and verify the mount. It is a no-op
// when the link is already up or a connection attempt is in flight, and returns
// the error when the attempt fails.
func (m *Mount) Connect() error {
	m.mu.Lock()
	if m.conn != nil || m.connecting {
		m.mu.Unlock()
		return nil
	}
	m.connecting = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.connecting = false
		m.mu.Unlock()
	}()

	c, err := m.tryConnect()
	if err != nil {
		logx.Warn(mountCtx(), "connect failed: "+err.Error())
		return err
	}
	go m.watch(c)
	return nil
}

// Disconnect closes the serial link to the mount. It is a no-op when the link
// is already down.
func (m *Mount) Disconnect() {
	m.mu.RLock()
	c := m.conn
	m.mu.RUnlock()
	if c == nil {
		return
	}
	m.disconnect(c)
}

// watch tears the link down when the reader notices it has dropped. The link is
// not reconnected automatically: the user re-connects from the UI.
func (m *Mount) watch(c *mountproto.Client) {
	<-c.Done()
	reason := ""
	if err := c.Err(); err != nil {
		reason = ": " + err.Error()
	}
	logx.Warn(mountCtx(), "mount disconnected"+reason)
	m.disconnect(c)
}

// tryConnect opens and verifies the mount, then provides the UTC clock.
func (m *Mount) tryConnect() (*mountproto.Client, error) {
	var (
		c   *mountproto.Client
		err error
	)
	if m.serialPort != "" {
		c, err = mountproto.Open(m.serialPort)
	} else {
		c, err = mountproto.Detect()
	}
	if err != nil {
		return nil, err
	}

	caps, err := c.Capabilities()
	if err != nil {
		c.Close()
		return nil, err
	}

	m.mu.Lock()
	m.conn = c
	// The name identifies the device in the UI header.
	m.name = caps.Name
	// Absent meridian_flip (old firmware) means German equatorial, which flips.
	m.meridianFlip = caps.Capabilities.Caps.MeridianFlip == nil || *caps.Capabilities.Caps.MeridianFlip
	// Absent motors_switch (or an explicit false) means the firmware cannot
	// idle the drivers, so the UI hides the motors enable/disable button.
	m.motorsSwitch = caps.Capabilities.Caps.MotorsSwitch
	m.mu.Unlock()

	logx.Info(mountCtx(), "connected on "+c.PortName())

	if err := m.provideTime(); err != nil {
		m.disconnect(c)
		return nil, err
	}
	return c, nil
}

// disconnect closes the client and clears the connection.
func (m *Mount) disconnect(c *mountproto.Client) {
	c.Close()
	m.mu.Lock()
	if m.conn == c {
		m.conn = nil
	}
	m.movement = nil
	m.mu.Unlock()
}

// getConn returns the current serial connection, or an error when disconnected.
func (m *Mount) getConn() (*mountproto.Client, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn == nil {
		return nil, errNotConnected
	}
	return m.conn, nil
}

// action sends an action request on the current connection.
func (m *Mount) action(req mountproto.ActionRequest) error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	return c.Action(req)
}

// control sends a control request on the current connection.
func (m *Mount) control(req mountproto.ControlRequest) error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	return c.Control(req)
}

// IsConnected reports whether the serial link to the mount is up.
func (m *Mount) IsConnected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.conn != nil
}

// MeridianFlip reports whether the mount is a German equatorial that flips at
// the meridian (true) or a fork that does not (false). It is read from the
// capabilities at connect time and defaults to GEM when the firmware does not
// report meridian_flip.
func (m *Mount) MeridianFlip() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.meridianFlip
}

// MotorsSwitch reports whether the firmware exposes the motors enable/disable
// switch (the `motors` action). It is read from the capabilities at connect
// time; when the firmware does not report motors_switch the mount cannot idle
// the drivers and the UI hides the button.
func (m *Mount) MotorsSwitch() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.motorsSwitch
}

// Name reports the mount's identity name from the capabilities handshake. It is
// empty until the first successful connection.
func (m *Mount) Name() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.name
}

// timeSyncLoop re-sends the UTC clock hourly to correct the ESP RTC drift. It
// skips the resync while a manual time is in effect.
func (m *Mount) timeSyncLoop() {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		m.mu.RLock()
		manual := m.manualUTC != nil
		m.mu.RUnlock()
		if manual {
			continue
		}
		if err := m.provideTime(); err != nil && !errors.Is(err, errNotConnected) {
			logx.Warn(mountCtx(), "time re-sync failed: "+err.Error())
		}
	}
}

// fetchState returns a fresh state snapshot.
func (m *Mount) fetchState() (*mountproto.StateResponse, error) {
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	return c.State()
}

// fetchConfig returns the current configuration.
func (m *Mount) fetchConfig() (*mountproto.ConfigResponse, error) {
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	return c.ConfigGet()
}

// fetchCaps returns the mount capabilities.
func (m *Mount) fetchCaps() (*mountproto.CapabilitiesResponse, error) {
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	return c.Capabilities()
}

// provideTime sends the current UTC clock so GOTO works now that the mount has
// no network of its own. A manual override, when set, wins over the host clock.
func (m *Mount) provideTime() error {
	c, err := m.getConn()
	if err != nil {
		return err
	}

	m.mu.RLock()
	manual := m.manualUTC
	m.mu.RUnlock()

	utc := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	if manual != nil {
		utc = *manual
	}
	_, err = c.ConfigSet(mountproto.ConfigRequest{Utc: &utc})
	return err
}

// IsError reports whether the mount is in the unrecoverable error state.
func (m *Mount) IsError() (bool, error) {
	s, err := m.fetchState()
	if err != nil {
		return false, err
	}
	return s.State == "error", nil
}

// Connected reports the logical client link (ASCOM Connected).
func (m *Mount) Connected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.connected
}

// SetConnected sets the logical client link. It never moves the mount.
func (m *Mount) SetConnected(connected bool) {
	m.mu.Lock()
	m.connected = connected
	m.mu.Unlock()
}

func mountCtx() context.Context {
	return logx.CtxWithFields(context.Background(),
		logx.NewFields().Add(logx.CONTROLLER, "Mount"))
}
