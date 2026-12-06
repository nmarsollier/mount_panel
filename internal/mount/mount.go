package mount

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
	"github.com/nmarsollier/mount_panel/internal/tools/logx"
)

// errNotConnected is returned when an operation is requested but the serial
// link to the mount is down.
var errNotConnected = errors.New("mount not connected")

// Snapshot freshnesses (PERF01). STATE serves the UI at 800 ms, the Alpaca
// operational properties at 100 ms and IsPulseGuiding at 50 ms; CONFIG_GET serves
// informational consumers at 1000 ms and UTCDate fresh (0).
const (
	uiFreshness     = 800 * time.Millisecond
	alpacaFreshness = 100 * time.Millisecond
	pulseFreshness  = 50 * time.Millisecond
	configFreshness = 1000 * time.Millisecond
)

// invalidValue reports a local validation rejection: the requested value is out
// of the documented range. It maps to the Alpaca invalid-value error rather than
// not-connected (E212).
func invalidValue(msg string) error {
	return &mountproto.Error{Code: mountproto.ResultInvalidRequest, Name: msg}
}

// ErrSnapshotInvalidated is returned when a cached STATE or CONFIG_GET snapshot is
// invalidated by an ordinary mutation (MOVE/STOP/GOTO/…) while the session stays
// valid. It is a narrow internal model sentinel, distinct from a genuine firmware
// *mountproto.Error{ResultInvalidRequest}, so the Alpaca layer maps it to 1025
// while preserving the historical 1027 for firmware domain errors (E288).
var ErrSnapshotInvalidated = errors.New("mount snapshot invalidated")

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

	// Shared STATE and CONFIG_GET snapshot caches, session-owned (PERF01). Both are
	// invalidated on every session loss; STATE is invalidated by motion/tracking
	// commands, both by configuration writes.
	stateCache  *statecache.Cache[*mountproto.StateResponse]
	configCache *statecache.Cache[*mountproto.ConfigResponse]

	// caps is the complete capabilities response, cached for the session lifetime
	// (PERF01). It is set at connect and discarded on disconnect.
	caps *mountproto.CapabilitiesResponse
}

var (
	once sync.Once
	inst *Mount
)

// Get returns the singleton mount. It is non-nil after Init.
func Get() *Mount {
	return inst
}

// SetInstance replaces the singleton with m. It is the minimum test seam for
// cross-package integration tests that inject a simulated session; production
// code uses Init. It cannot introduce invalid state beyond what a test explicitly
// provides.
func SetInstance(m *Mount) {
	inst = m
}

// Init starts the mount model. It makes a single startup connection attempt and
// starts the time sync loop; it does not block. Further connection attempts are
// manual, from the UI, via Connect.
func Init(serialPort string) {
	once.Do(func() {
		inst = &Mount{
			serialPort:          serialPort,
			selectedTrackingRate: 0,
			meridianFlip:        true,
			stateCache:          statecache.New[*mountproto.StateResponse](),
			configCache:         statecache.New[*mountproto.ConfigResponse](),
		}
		go inst.timeSyncLoop()
		go inst.Connect()
	})
}

// NewForTest builds a Mount over the given client with the given boot identity,
// meridian flip and session capabilities, for integration tests. All values are
// provided explicitly, so it cannot introduce invalid production state. The STATE
// and CONFIG_GET caches start empty; a connected read populates them lazily.
func NewForTest(conn *mountproto.Client, bootID uint32, meridianFlip bool, caps *mountproto.CapabilitiesResponse) *Mount {
	return &Mount{
		conn:         conn,
		bootID:       bootID,
		bootIDSet:    true,
		meridianFlip: meridianFlip,
		caps:         caps,
		stateCache:   statecache.New[*mountproto.StateResponse](),
		configCache:  statecache.New[*mountproto.ConfigResponse](),
	}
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
	m.caps = caps // session-lifetime capabilities (PERF01)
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
		m.caps = nil
		m.resetCaches()
	}
	m.mu.Unlock()
}

// resetCaches invalidates the previous STATE and CONFIG_GET caches (so any
// pending acquisition in them is discarded) and replaces them with fresh empty
// instances for the next session (PERF01). The caller must hold m.mu.
func (m *Mount) resetCaches() {
	m.stateCache.Invalidate()
	m.configCache.Invalidate()
	m.stateCache = statecache.New[*mountproto.StateResponse]()
	m.configCache = statecache.New[*mountproto.ConfigResponse]()
}

// current reports whether c is still the model's current session.
func (m *Mount) current(c *mountproto.Client) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.conn == c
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

// action sends an action request on the current connection and invalidates the
// affected snapshots (PERF01): motion/guiding actions invalidate STATE, RESET
// invalidates the whole session.
func (m *Mount) action(req mountproto.ActionRequest) error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	err = c.Action(req)
	m.invalidateAction(req.Action, c)
	m.onSessionError(c, err)
	return err
}

// control sends a control request on the current connection and invalidates the
// STATE snapshot (tracking and manual rates change the operational state).
func (m *Mount) control(req mountproto.ControlRequest) error {
	c, err := m.getConn()
	if err != nil {
		return err
	}
	err = c.Control(req)
	m.invalidateState(c)
	m.onSessionError(c, err)
	return err
}

// invalidateAction invalidates the snapshots affected by an action command,
// bound to the client that executed it (an obsolete command never invalidates a
// replacement session's caches). RESET reboots the firmware and invalidates the
// whole session.
func (m *Mount) invalidateAction(action string, c *mountproto.Client) {
	if action == "reset" {
		m.disconnect(c)
		return
	}
	m.invalidateState(c)
}

// invalidateState invalidates the STATE cache after a state-mutating command on
// client c, only when c is still the current session (PERF01).
func (m *Mount) invalidateState(c *mountproto.Client) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn == c {
		m.stateCache.Invalidate()
	}
}

// invalidateStateAndConfig invalidates both caches after a configuration write
// on client c (STATE carries config_rev and config-dependent fields), only when
// c is still the current session (PERF01).
func (m *Mount) invalidateStateAndConfig(c *mountproto.Client) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn == c {
		m.stateCache.Invalidate()
		m.configCache.Invalidate()
	}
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

// fetchState returns a fresh state snapshot (bypassing the cache), for critical
// prerequisites such as AbortSlew's tracking pre-read.
func (m *Mount) fetchState() (*mountproto.StateResponse, error) {
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	return m.loadState(c)
}

// loadState performs a fresh STATE acquisition on the bound client, with restart
// detection. It is the STATE cache loader (PERF01): the client captured before
// Cache.Get must still be current, and a changed boot_id invalidates the session.
func (m *Mount) loadState(c *mountproto.Client) (*mountproto.StateResponse, error) {
	if !m.current(c) {
		return nil, errNotConnected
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

// sessionDead reports whether the client's transport has terminally closed: the
// reader exited and Done is closed (a read error, timeout, short write, or an
// explicit close). It distinguishes terminal closure from a recoverable command
// failure or protocol error, which leave Done open (E281).
func sessionDead(c *mountproto.Client) bool {
	select {
	case <-c.Done():
		return true
	default:
		return false
	}
}

// sessionCapture is a coherent snapshot of the current session: the client, both
// cache instances, and the session metadata a consumer needs to interpret the
// snapshots. It is captured under one m.mu read so a composite operation binds
// every acquisition and the metadata to the same session (E280, E287).
type sessionCapture struct {
	c            *mountproto.Client
	stateCache   *statecache.Cache[*mountproto.StateResponse]
	configCache  *statecache.Cache[*mountproto.ConfigResponse]
	meridianFlip bool
	name         string
}

// captureSession returns the current session's client, cache instances and
// metadata together under one m.mu read.
func (m *Mount) captureSession() sessionCapture {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return sessionCapture{
		c:            m.conn,
		stateCache:   m.stateCache,
		configCache:  m.configCache,
		meridianFlip: m.meridianFlip,
		name:         m.name,
	}
}

// readState reads the STATE cache bound to client c (already captured, non-nil).
// A terminally closed transport is not operational and reads as not-connected,
// even on a cache hit (E281).
func (m *Mount) readState(c *mountproto.Client, cache *statecache.Cache[*mountproto.StateResponse], maxAge time.Duration) (*mountproto.StateResponse, error) {
	if sessionDead(c) {
		return nil, errNotConnected
	}
	snap, err := cache.Get(context.Background(), maxAge, func(_ context.Context) (*mountproto.StateResponse, error) {
		return m.loadState(c)
	})
	if err != nil {
		if errors.Is(err, statecache.ErrInvalidated) {
			// Distinguish a normal mutation (a command invalidating the snapshot
			// while the session stays valid and the transport alive) from an actual
			// session loss (E274/E286).
			if m.current(c) && !sessionDead(c) {
				return nil, ErrSnapshotInvalidated
			}
			return nil, errNotConnected
		}
		return nil, err
	}
	if !m.current(c) || sessionDead(c) {
		return nil, errNotConnected
	}
	return snap.Value, nil
}

// state returns a STATE snapshot through the shared cache, bound to the current
// session, at the given freshness.
func (m *Mount) state(maxAge time.Duration) (*mountproto.StateResponse, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return nil, errNotConnected
	}
	return m.readState(cap.c, cap.stateCache, maxAge)
}

// stateConfig reads STATE and CONFIG_GET bound to the same captured session, so
// the aggregate cannot mix snapshots from two sessions (E280). It also returns the
// session's meridian flip, captured with the snapshots (E287). It is strict: a
// failure of either acquisition fails the aggregate.
func (m *Mount) stateConfig(maxStateAge, maxConfigAge time.Duration) (*mountproto.StateResponse, *mountproto.ConfigResponse, bool, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return nil, nil, false, errNotConnected
	}
	s, err := m.readState(cap.c, cap.stateCache, maxStateAge)
	if err != nil {
		return nil, nil, false, err
	}
	cfg, err := m.readConfig(cap.c, cap.configCache, maxConfigAge)
	if err != nil {
		return nil, nil, false, err
	}
	return s, cfg, cap.meridianFlip, nil
}

// isHandshakeRequired reports whether err is the firmware's HANDSHAKE_REQUIRED
// result (the session is no longer authorised).
func isHandshakeRequired(err error) bool {
	var pe *mountproto.Error
	return errors.As(err, &pe) && pe.Code == mountproto.ResultHandshakeRequired
}

// loadConfig performs a fresh CONFIG_GET acquisition on the bound client. It is
// the CONFIG_GET cache loader (PERF01).
func (m *Mount) loadConfig(c *mountproto.Client) (*mountproto.ConfigResponse, error) {
	if !m.current(c) {
		return nil, errNotConnected
	}
	cfg, err := c.ConfigGet()
	if err != nil {
		m.onSessionError(c, err)
		return nil, err
	}
	if !m.current(c) {
		return nil, errNotConnected
	}
	return cfg, nil
}

// readConfig reads the CONFIG_GET cache bound to client c (already captured,
// non-nil). A terminally closed transport is not operational, even on a cache hit.
func (m *Mount) readConfig(c *mountproto.Client, cache *statecache.Cache[*mountproto.ConfigResponse], maxAge time.Duration) (*mountproto.ConfigResponse, error) {
	if sessionDead(c) {
		return nil, errNotConnected
	}
	snap, err := cache.Get(context.Background(), maxAge, func(_ context.Context) (*mountproto.ConfigResponse, error) {
		return m.loadConfig(c)
	})
	if err != nil {
		if errors.Is(err, statecache.ErrInvalidated) {
			if m.current(c) && !sessionDead(c) {
				return nil, ErrSnapshotInvalidated
			}
			return nil, errNotConnected
		}
		return nil, err
	}
	if !m.current(c) || sessionDead(c) {
		return nil, errNotConnected
	}
	return snap.Value, nil
}

// config returns a CONFIG_GET snapshot through the shared cache, bound to the
// current session, at the given freshness (1000 ms informational; 0 fresh).
func (m *Mount) config(maxAge time.Duration) (*mountproto.ConfigResponse, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return nil, errNotConnected
	}
	return m.readConfig(cap.c, cap.configCache, maxAge)
}

// capsForRead returns the session-lifetime capabilities, or an error when
// disconnected or the transport has terminally closed (PERF01: capabilities are
// not re-requested during a session; a dead transport is not operational, E281).
func (m *Mount) capsForRead() (*mountproto.CapabilitiesResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.caps == nil {
		return nil, errNotConnected
	}
	if m.conn == nil || sessionDead(m.conn) {
		return nil, errNotConnected
	}
	return m.caps, nil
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
	m.invalidateStateAndConfig(c) // a UTC write changes config_rev and STATE
	m.onSessionError(c, err)
	return err
}

// IsError reports whether the mount is in the unrecoverable error state.
func (m *Mount) IsError() (bool, error) {
	s, err := m.state(alpacaFreshness)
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
