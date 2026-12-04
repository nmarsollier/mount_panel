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

// invalidValue reports a local validation rejection: the requested value is out
// of the documented range. It maps to the Alpaca invalid-value error rather than
// not-connected (E212).
func invalidValue(msg string) error {
	return &mountproto.Error{Code: mountproto.ResultInvalidRequest, Name: msg}
}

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
	bootID               uint32 // firmware boot identity, for restart detection
	bootIDSet            bool   // bootID is valid (boot_id may legitimately be zero)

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
	// German equatorial mounts flip at the meridian; forks do not.
	m.meridianFlip = caps.Capabilities.Caps.MeridianFlip
	m.bootID = caps.BootID
	m.bootIDSet = true
	m.mu.Unlock()

	logx.Info(mountCtx(), "connected on "+c.PortName())

	if err := m.provideTime(); err != nil {
		m.disconnect(c)
		return nil, err
	}
	return c, nil
}

// disconnect closes the client. When the client is still the current session, it
// also clears the connection, the logical Alpaca link and the session-owned
// transient state (E201). An obsolete client (a previous session that is no
// longer current) is only closed and must not modify the current session's state.
func (m *Mount) disconnect(c *mountproto.Client) {
	c.Close()
	m.mu.Lock()
	if m.conn == c {
		m.conn = nil
		m.connected = false
		m.targetRa, m.targetDec = 0, 0
		m.manualUTC = nil
		m.movement = nil
	}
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
	err = c.Action(req)
	m.onSessionError(c, err)
	return err
}

// control sends a control request on the current connection.
func (m *Mount) control(req mountproto.ControlRequest) error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	err = c.Control(req)
	m.onSessionError(c, err)
	return err
}

// onSessionError invalidates the session when err means the firmware no longer
// authorises it (HANDSHAKE_REQUIRED), so the next connect re-handshakes (E201).
// It is a no-op for every other error, including plain transport errors, which
// the reader already tears down.
func (m *Mount) onSessionError(c *mountproto.Client, err error) {
	if isHandshakeRequired(err) {
		m.disconnect(c)
	}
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

// fetchState returns a fresh state snapshot, and detects a firmware restart
// (a changed boot_id): it invalidates the protocol session (and, with it, the
// session-owned transient state) so the next operation re-handshakes (E201).
func (m *Mount) fetchState() (*mountproto.StateResponse, error) {
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	s, err := c.State()
	if err != nil {
		m.onSessionError(c, err)
		return nil, err
	}
	// The STATE round trip may have overlapped a teardown and a fresh reconnect:
	// if c is no longer the current client, its snapshot is stale and must not
	// touch the newer session's boot identity (E201).
	m.mu.Lock()
	if m.conn != c {
		m.mu.Unlock()
		return nil, errNotConnected
	}
	restarted := m.bootIDSet && s.BootID != m.bootID
	if restarted {
		m.bootID = s.BootID
	}
	m.bootIDSet = true
	m.mu.Unlock()

	if restarted {
		// A changed boot_id means the firmware reset mid-session: invalidate the
		// session and report the loss to the current consumer rather than a
		// stale-successful snapshot (E201).
		m.disconnect(c)
		return nil, errNotConnected
	}
	return s, nil
}

// isHandshakeRequired reports whether err is the firmware's HANDSHAKE_REQUIRED
// result (the session is no longer authorised).
func isHandshakeRequired(err error) bool {
	var pe *mountproto.Error
	return errors.As(err, &pe) && pe.Code == mountproto.ResultHandshakeRequired
}

// fetchConfig returns the current configuration.
func (m *Mount) fetchConfig() (*mountproto.ConfigResponse, error) {
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	cfg, err := c.ConfigGet()
	m.onSessionError(c, err)
	return cfg, err
}

// fetchCaps returns the mount capabilities.
func (m *Mount) fetchCaps() (*mountproto.CapabilitiesResponse, error) {
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	caps, err := c.Capabilities()
	m.onSessionError(c, err)
	return caps, err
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
	m.onSessionError(c, err)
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
